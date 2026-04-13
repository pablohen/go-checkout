package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/redis/go-redis/v9"
	"github.com/shopspring/decimal"

	"go-checkout/internal/db"
	"go-checkout/internal/queue"
	"go-checkout/internal/treasury"
)

const idempotencyTTL = 24 * time.Hour

const (
	defaultListLimit = 100
	maxListLimit     = 1000
)

// MessagePublisher publishes validated transaction payloads to the queue.
type MessagePublisher interface {
	PublishCreate(ctx context.Context, msg queue.CreateMessage) error
}

type Server struct {
	Queries   *db.Queries
	Redis     *redis.Client
	Publisher MessagePublisher
	Treasury  *treasury.Client
}

func (s *Server) Register(r *gin.Engine) {
	r.GET("/transactions", s.listTransactions)
	r.POST("/transactions", s.createTransaction)
	r.GET("/transactions/:id", s.getTransaction)
}

// listTransactions godoc
// @Summary      List transactions
// @Description  Returns stored transactions (newest first), paginated. Does not perform FX conversion.
// @Tags         transactions
// @Produce      json
// @Param        limit query int false "Page size (default 100, max 1000)"
// @Param        offset query int false "Offset (default 0)"
// @Success      200 {object} ListTransactionsResponse
// @Failure      400 {object} ErrorResponse
// @Failure      500 {object} ErrorResponse
// @Router       /transactions [get]
func (s *Server) listTransactions(c *gin.Context) {
	limit, offset, err := parseLimitOffset(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()
	total, err := s.Queries.CountTransactions(ctx)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}

	rows, err := s.Queries.ListTransactions(ctx, db.ListTransactionsParams{
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}

	out := make([]TransactionSummary, 0, len(rows))
	for _, row := range rows {
		sum, err := transactionToSummary(row)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "stored data invalid"})
			return
		}
		out = append(out, sum)
	}

	c.JSON(http.StatusOK, ListTransactionsResponse{
		Transactions: out,
		Total:        total,
		Limit:        limit,
		Offset:       offset,
	})
}

func parseLimitOffset(c *gin.Context) (limit, offset int32, err error) {
	limit = defaultListLimit
	if v := c.Query("limit"); v != "" {
		n, e := strconv.Atoi(v)
		if e != nil || n < 1 || n > maxListLimit {
			return 0, 0, fmt.Errorf("limit must be between 1 and %d", maxListLimit)
		}
		limit = int32(n)
	}
	if v := c.Query("offset"); v != "" {
		n, e := strconv.ParseInt(v, 10, 64)
		if e != nil || n < 0 || n > math.MaxInt32 {
			return 0, 0, errors.New("offset must be a non-negative integer")
		}
		offset = int32(n)
	}
	return limit, offset, nil
}

func transactionToSummary(row db.Transaction) (TransactionSummary, error) {
	amount, err := numericToDecimal(row.AmountUsd)
	if err != nil {
		return TransactionSummary{}, err
	}
	if !row.CreatedAt.Valid {
		return TransactionSummary{}, errors.New("created_at invalid")
	}
	return TransactionSummary{
		ID:              uuid.UUID(row.ID.Bytes).String(),
		Description:     row.Description,
		TransactionDate: row.TransactionDate.Time.Format("2006-01-02"),
		AmountUSD:       amount.StringFixed(2),
		Status:          row.Status,
		CreatedAt:       row.CreatedAt.Time.UTC().Format(time.RFC3339),
	}, nil
}

// createTransaction godoc
// @Summary      Create purchase transaction
// @Description  Validates input synchronously; durable write is asynchronous via RabbitMQ. Idempotency-Key header is required.
// @Tags         transactions
// @Accept       json
// @Produce      json
// @Param        Idempotency-Key header string true "Idempotency key (RFC-style)"
// @Param        body body CreateRequest true "Purchase payload"
// @Success      202 {object} CreateResponse "Accepted — enqueue for persistence"
// @Failure      400 {object} ErrorResponse "Bad request"
// @Failure      409 {object} ErrorResponse "Idempotency key reused with different body"
// @Failure      503 {object} ErrorResponse "Queue or idempotency store unavailable"
// @Router       /transactions [post]
func (s *Server) createTransaction(c *gin.Context) {
	idemKey := c.GetHeader("Idempotency-Key")
	if idemKey == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Idempotency-Key header is required"})
		return
	}

	raw, err := io.ReadAll(c.Request.Body)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid body"})
		return
	}
	bodyHash := hashBody(raw)

	var req CreateRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid JSON"})
		return
	}

	if err := ValidateDescription(req.Description); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	txDate, err := ParseTransactionDate(req.TransactionDate)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	amount, err := ParsePositiveUSDAmount(req.AmountUSD)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	ctx := c.Request.Context()

	// Existing idempotency record
	if rec, err := GetRecord(ctx, s.Redis, idemKey); err == nil {
		if rec.BodyHash != bodyHash {
			c.JSON(http.StatusConflict, gin.H{"error": "Idempotency-Key was used with a different request body"})
			return
		}
		if rec.StatusCode != 0 && len(rec.Body) > 0 {
			c.Data(rec.StatusCode, "application/json", rec.Body)
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "duplicate request in progress; retry"})
		return
	} else if !errors.Is(err, redis.Nil) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "idempotency store unavailable"})
		return
	}

	ok, err := TryBegin(ctx, s.Redis, idemKey, bodyHash, idempotencyTTL)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "idempotency store unavailable"})
		return
	}
	if !ok {
		rec, err := GetRecord(ctx, s.Redis, idemKey)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "idempotency store unavailable"})
			return
		}
		if rec.BodyHash != bodyHash {
			c.JSON(http.StatusConflict, gin.H{"error": "Idempotency-Key was used with a different request body"})
			return
		}
		if rec.StatusCode != 0 && len(rec.Body) > 0 {
			c.Data(rec.StatusCode, "application/json", rec.Body)
			return
		}
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "duplicate request in progress; retry"})
		return
	}

	id := uuid.New()
	resp := CreateResponse{ID: id.String(), Status: "pending"}
	payload, err := json.Marshal(resp)
	if err != nil {
		_ = Delete(ctx, s.Redis, idemKey)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "encode response"})
		return
	}

	if err := SetResponse(ctx, s.Redis, idemKey, bodyHash, http.StatusAccepted, payload, idempotencyTTL); err != nil {
		_ = Delete(ctx, s.Redis, idemKey)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "idempotency store unavailable"})
		return
	}

	msg := queue.CreateMessage{
		ID:              id.String(),
		Description:     req.Description,
		TransactionDate: txDate.Format("2006-01-02"),
		AmountUSD:       amount.StringFixed(2),
		IdempotencyKey:  idemKey,
	}
	if err := s.Publisher.PublishCreate(ctx, msg); err != nil {
		_ = Delete(ctx, s.Redis, idemKey)
		c.JSON(http.StatusServiceUnavailable, gin.H{"error": "queue unavailable; please retry"})
		return
	}

	c.Data(http.StatusAccepted, "application/json", payload)
}

// getTransaction godoc
// @Summary      Get transaction with FX conversion
// @Description  Returns stored transaction with amount converted using Treasury rates for the purchase date (within 6-month window).
// @Tags         transactions
// @Produce      json
// @Param        id path string true "Transaction UUID"
// @Param        currency query string true "Treasury country_currency_desc (e.g. Canada-Dollar)"
// @Success      200 {object} GetTransactionResponse
// @Failure      400 {object} ErrorResponse
// @Failure      404 {object} ErrorResponse
// @Failure      422 {object} ErrorResponse "No Treasury rate in window"
// @Failure      502 {object} ErrorResponse "Treasury API error"
// @Router       /transactions/{id} [get]
func (s *Server) getTransaction(c *gin.Context) {
	idStr := c.Param("id")
	currency := c.Query("currency")
	if currency == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "query parameter currency is required (Treasury country_currency_desc, e.g. Canada-Dollar)"})
		return
	}

	uid, err := uuid.Parse(idStr)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid transaction id"})
		return
	}

	ctx := c.Request.Context()
	pgID := pgtype.UUID{Bytes: uid, Valid: true}
	row, err := s.Queries.GetTransactionByID(ctx, pgID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			c.JSON(http.StatusNotFound, gin.H{"error": "transaction not found"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "database error"})
		return
	}

	if row.Status != "completed" {
		c.JSON(http.StatusNotFound, gin.H{"error": "transaction not found"})
		return
	}

	txDate := row.TransactionDate.Time
	amount, err := numericToDecimal(row.AmountUsd)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "stored amount invalid"})
		return
	}

	rate, ok, err := s.Treasury.LookupRate(ctx, currency, txDate)
	if err != nil {
		c.JSON(http.StatusBadGateway, gin.H{"error": "exchange rate service unavailable"})
		return
	}
	if !ok {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "purchase cannot be converted to the requested currency within the Treasury rate window"})
		return
	}

	converted := treasury.ConvertUSDToForeign(amount, rate.ExchangeRate)
	out := GetTransactionResponse{
		ID:              uuid.UUID(row.ID.Bytes).String(),
		Description:     row.Description,
		TransactionDate: txDate.Format("2006-01-02"),
		AmountUSD:       amount.StringFixed(2),
		ExchangeRate:    rate.ExchangeRate.StringFixed(10),
		ConvertedAmount: converted.StringFixed(2),
		Currency:        rate.CountryCurrencyDesc,
		RateRecordDate:  rate.RecordDate.Format("2006-01-02"),
	}
	c.JSON(http.StatusOK, out)
}

func numericToDecimal(n pgtype.Numeric) (decimal.Decimal, error) {
	if !n.Valid {
		return decimal.Zero, errors.New("invalid numeric")
	}
	b, err := json.Marshal(n)
	if err != nil {
		return decimal.Zero, err
	}
	return decimal.NewFromString(string(b))
}
