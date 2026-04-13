package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"

	"go-checkout/internal/queue"
)

type stubPublisher struct {
	calls int
	err   error
}

func (s *stubPublisher) PublishCreate(_ context.Context, _ queue.CreateMessage) error {
	s.calls++
	return s.err
}

func TestCreateTransaction_RequiresIdempotencyKey(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	t.Cleanup(func() { mr.Close() })
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	srv := &Server{
		Redis:     rdb,
		Publisher: &stubPublisher{},
	}
	r := gin.New()
	srv.Register(r)

	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/transactions", bytes.NewBufferString(`{"description":"a","transaction_date":"2024-01-15","amount_usd":"10.00"}`))
	req.Header.Set("Content-Type", "application/json")
	r.ServeHTTP(w, req)
	require.Equal(t, http.StatusBadRequest, w.Code)
}

func TestCreateTransaction_IdempotentReplay(t *testing.T) {
	gin.SetMode(gin.TestMode)
	mr := miniredis.RunT(t)
	t.Cleanup(func() { mr.Close() })
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})

	pub := &stubPublisher{}
	srv := &Server{
		Redis:     rdb,
		Publisher: pub,
	}
	r := gin.New()
	srv.Register(r)

	body := `{"description":"a","transaction_date":"2024-01-15","amount_usd":"10.00"}`
	do := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/transactions", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "key-1")
		r.ServeHTTP(w, req)
		return w
	}

	w1 := do()
	require.Equal(t, http.StatusAccepted, w1.Code)
	require.Equal(t, 1, pub.calls)

	var first struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(w1.Body.Bytes(), &first))
	require.NotEmpty(t, first.ID)

	w2 := do()
	require.Equal(t, http.StatusAccepted, w2.Code)
	require.Equal(t, 1, pub.calls, "second request must not publish again")

	var second struct {
		ID string `json:"id"`
	}
	require.NoError(t, json.Unmarshal(w2.Body.Bytes(), &second))
	require.Equal(t, first.ID, second.ID)
}
