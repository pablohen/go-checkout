package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/shopspring/decimal"

	"go-checkout/internal/db"
)

const workerComponent = "worker"

func RunConsumer(ctx context.Context, amqpURL, databaseURL string, log *slog.Logger) error {
	log = log.With(slog.String("component", workerComponent))

	log.Info("connecting database")
	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Error("database connect failed", "err", err)
		return err
	}
	defer pool.Close()
	log.Info("database connected")

	log.Info("connecting rabbitmq")
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		log.Error("rabbitmq dial failed", "err", err)
		return fmt.Errorf("amqp dial: %w", err)
	}
	defer conn.Close()
	log.Info("rabbitmq connected")

	ch, err := conn.Channel()
	if err != nil {
		log.Error("rabbitmq channel open failed", "err", err)
		return err
	}
	defer ch.Close()

	if err := DeclareTopology(ch); err != nil {
		log.Error("declare queue topology failed", "queue", QueueName, "err", err)
		return err
	}
	log.Info("queue ready", "queue", QueueName)

	const prefetch = 10
	if err := ch.Qos(prefetch, 0, false); err != nil {
		log.Error("qos failed", "prefetch", prefetch, "err", err)
		return err
	}
	log.Info("consumer qos set", "prefetch", prefetch)

	const consumerTag = "worker"
	msgs, err := ch.Consume(QueueName, consumerTag, false, false, false, false, nil)
	if err != nil {
		log.Error("consume failed", "queue", QueueName, "err", err)
		return err
	}
	log.Info("subscribed to queue", "queue", QueueName, "consumer_tag", consumerTag)

	q := db.New(pool)

	for {
		select {
		case <-ctx.Done():
			log.Info("shutdown signal received", "err", ctx.Err())
			return ctx.Err()
		case d, ok := <-msgs:
			if !ok {
				log.Warn("delivery channel closed; stopping consumer loop")
				return nil
			}
			start := time.Now()
			err := handleDelivery(ctx, q, d, log)
			if err != nil {
				log.Error("delivery failed",
					"err", err,
					"delivery_tag", d.DeliveryTag,
					"redelivered", d.Redelivered,
					"duration_ms", time.Since(start).Milliseconds(),
				)
				if nackErr := d.Nack(false, true); nackErr != nil {
					log.Error("nack failed", "err", nackErr, "delivery_tag", d.DeliveryTag)
				} else {
					log.Warn("message nacked; will requeue", "delivery_tag", d.DeliveryTag)
				}
				continue
			}
			if err := d.Ack(false); err != nil {
				log.Error("ack failed", "err", err, "delivery_tag", d.DeliveryTag)
				continue
			}
			log.Debug("message acked", "delivery_tag", d.DeliveryTag, "duration_ms", time.Since(start).Milliseconds())
		}
	}
}

func handleDelivery(ctx context.Context, q *db.Queries, d amqp.Delivery, log *slog.Logger) error {
	log = log.With(
		slog.Uint64("delivery_tag", d.DeliveryTag),
		slog.Bool("redelivered", d.Redelivered),
		slog.String("exchange", d.Exchange),
		slog.String("routing_key", d.RoutingKey),
	)

	if d.MessageId != "" {
		log = log.With(slog.String("amqp_message_id", d.MessageId))
	}

	start := time.Now()
	log.Info("message received", "body_len", len(d.Body))

	var msg CreateMessage
	if err := json.Unmarshal(d.Body, &msg); err != nil {
		log.Error("invalid json payload", "err", err, "body_len", len(d.Body))
		return fmt.Errorf("unmarshal: %w", err)
	}

	log = log.With(slog.String("transaction_id", msg.ID))

	id, err := uuid.Parse(msg.ID)
	if err != nil {
		log.Error("invalid transaction id", "err", err)
		return fmt.Errorf("invalid id: %w", err)
	}

	txDate, err := time.Parse("2006-01-02", msg.TransactionDate)
	if err != nil {
		log.Error("invalid transaction_date", "err", err, "value", msg.TransactionDate)
		return fmt.Errorf("transaction_date: %w", err)
	}

	amount, err := decimal.NewFromString(msg.AmountUSD)
	if err != nil {
		log.Error("invalid amount_usd", "err", err, "value", msg.AmountUSD)
		return fmt.Errorf("amount_usd: %w", err)
	}
	if !amount.IsPositive() {
		log.Error("amount must be positive", "amount_usd", msg.AmountUSD)
		return fmt.Errorf("amount must be positive")
	}

	var idem pgtype.Text
	if msg.IdempotencyKey != "" {
		idem = pgtype.Text{String: msg.IdempotencyKey, Valid: true}
	}

	pgID := pgtype.UUID{Bytes: id, Valid: true}
	pgDate := pgtype.Date{Time: txDate, Valid: true}
	numeric, err := decimalToNumeric(amount)
	if err != nil {
		log.Error("decimal to numeric failed", "err", err)
		return err
	}

	log.Info("inserting transaction",
		"transaction_date", msg.TransactionDate,
		"amount_usd", msg.AmountUSD,
		"description_len", len([]rune(msg.Description)),
		"idempotency_key_set", msg.IdempotencyKey != "",
	)

	err = q.CreateTransaction(ctx, db.CreateTransactionParams{
		ID:              pgID,
		Description:     msg.Description,
		TransactionDate: pgDate,
		AmountUsd:       numeric,
		Status:          "completed",
		IdempotencyKey:  idem,
	})
	if err != nil {
		log.Error("insert failed", "err", err, "duration_ms", time.Since(start).Milliseconds())
		return fmt.Errorf("insert: %w", err)
	}

	log.Info("transaction inserted",
		"status", "completed",
		"duration_ms", time.Since(start).Milliseconds(),
	)
	return nil
}

func decimalToNumeric(d decimal.Decimal) (pgtype.Numeric, error) {
	var n pgtype.Numeric
	if err := n.Scan(d.String()); err != nil {
		return n, err
	}
	return n, nil
}
