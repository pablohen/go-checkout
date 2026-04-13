//go:build integration

package httpapi_test

import (
	"context"
	"fmt"
	"go-checkout/internal/db"
	"go-checkout/internal/httpapi"
	"go-checkout/internal/queue"
	"go-checkout/internal/treasury"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/alicebob/miniredis/v2"

	appmigrate "go-checkout/internal/migrate"
)

type noopPub struct{}

func (noopPub) PublishCreate(context.Context, queue.CreateMessage) error { return nil }

func projectRoot(t *testing.T) string {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	require.True(t, ok)
	// integration_test.go lives in internal/httpapi/
	return filepath.Join(filepath.Dir(file), "../..")
}

func waitForPostgres(ctx context.Context, connStr string) error {
	var last error
	for range 60 {
		pool, err := pgxpool.New(ctx, connStr)
		if err == nil {
			err = pool.Ping(ctx)
			pool.Close()
			if err == nil {
				return nil
			}
			last = err
		} else {
			last = err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	return fmt.Errorf("postgres not ready: %w", last)
}

func TestIntegration_GetTransaction_Converts(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	ctx := context.Background()

	pgContainer, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("checkout"),
		postgres.WithUsername("checkout"),
		postgres.WithPassword("checkout"),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = pgContainer.Terminate(ctx)
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, waitForPostgres(ctx, connStr))

	root := projectRoot(t)
	require.NoError(t, appmigrate.Up(connStr, filepath.Join(root, "db/migrations")))

	pool, err := pgxpool.New(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	id := uuid.MustParse("00000000-0000-4000-8000-000000000001")
	txDate := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	amount, err := decimal.NewFromString("100.00")
	require.NoError(t, err)
	var num pgtype.Numeric
	require.NoError(t, num.Scan(amount.String()))

	q := db.New(pool)
	err = q.CreateTransaction(ctx, db.CreateTransactionParams{
		ID:              pgtype.UUID{Bytes: id, Valid: true},
		Description:     "test",
		TransactionDate: pgtype.Date{Time: txDate, Valid: true},
		AmountUsd:       num,
		Status:          "completed",
		IdempotencyKey:  pgtype.Text{},
	})
	require.NoError(t, err)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"country_currency_desc":"Test-Dollar","exchange_rate":"2.5","record_date":"2024-03-01"}]}`))
	}))
	t.Cleanup(ts.Close)

	mr := miniredis.RunT(t)
	t.Cleanup(func() { mr.Close() })
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	gin.SetMode(gin.TestMode)
	srv := &httpapi.Server{
		Queries:   db.New(pool),
		Redis:     rdb,
		Publisher: noopPub{},
		Treasury: &treasury.Client{
			BaseURL:    ts.URL,
			HTTPClient: ts.Client(),
		},
	}
	r := gin.New()
	srv.Register(r)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/transactions/"+id.String()+"?currency=Test-Dollar", nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusOK, w.Code)
	require.Contains(t, w.Body.String(), `"converted_amount":"250.00"`)
}

func TestIntegration_GetTransaction_NoRate(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	ctx := context.Background()

	pgContainer, err := postgres.Run(ctx, "postgres:16-alpine",
		postgres.WithDatabase("checkout"),
		postgres.WithUsername("checkout"),
		postgres.WithPassword("checkout"),
	)
	require.NoError(t, err)
	t.Cleanup(func() {
		_ = pgContainer.Terminate(ctx)
	})

	connStr, err := pgContainer.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)
	require.NoError(t, waitForPostgres(ctx, connStr))

	root := projectRoot(t)
	require.NoError(t, appmigrate.Up(connStr, filepath.Join(root, "db/migrations")))

	pool, err := pgxpool.New(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	id := uuid.MustParse("00000000-0000-4000-8000-000000000002")
	txDate := time.Date(2024, 3, 15, 0, 0, 0, 0, time.UTC)
	amount, err := decimal.NewFromString("10.00")
	require.NoError(t, err)
	var num pgtype.Numeric
	require.NoError(t, num.Scan(amount.String()))

	q := db.New(pool)
	err = q.CreateTransaction(ctx, db.CreateTransactionParams{
		ID:              pgtype.UUID{Bytes: id, Valid: true},
		Description:     "x",
		TransactionDate: pgtype.Date{Time: txDate, Valid: true},
		AmountUsd:       num,
		Status:          "completed",
		IdempotencyKey:  pgtype.Text{},
	})
	require.NoError(t, err)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(ts.Close)

	mr := miniredis.RunT(t)
	t.Cleanup(func() { mr.Close() })
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	gin.SetMode(gin.TestMode)
	srv := &httpapi.Server{
		Queries:   db.New(pool),
		Redis:     rdb,
		Publisher: noopPub{},
		Treasury: &treasury.Client{
			BaseURL:    ts.URL,
			HTTPClient: ts.Client(),
		},
	}
	r := gin.New()
	srv.Register(r)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/transactions/"+id.String()+"?currency=Test-Dollar", nil)
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusUnprocessableEntity, w.Code)
}
