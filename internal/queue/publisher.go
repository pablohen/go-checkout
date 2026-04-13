package queue

import (
	"context"
	"encoding/json"
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

const QueueName = "transactions.create"

type CreateMessage struct {
	ID              string `json:"id"`
	Description     string `json:"description"`
	TransactionDate string `json:"transaction_date"` // YYYY-MM-DD
	AmountUSD       string `json:"amount_usd"`
	IdempotencyKey  string `json:"idempotency_key"`
}

func DeclareTopology(ch *amqp.Channel) error {
	_, err := ch.QueueDeclare(
		QueueName,
		true,
		false,
		false,
		false,
		nil,
	)
	return err
}

func PublishCreate(ctx context.Context, ch *amqp.Channel, msg CreateMessage) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return ch.PublishWithContext(ctx,
		"",
		QueueName,
		false,
		false,
		amqp.Publishing{
			ContentType:  "application/json",
			DeliveryMode: amqp.Persistent,
			Body:         body,
		},
	)
}

func DialAndChannel(amqpURL string) (*amqp.Connection, *amqp.Channel, error) {
	conn, err := amqp.Dial(amqpURL)
	if err != nil {
		return nil, nil, fmt.Errorf("amqp dial: %w", err)
	}
	ch, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, err
	}
	if err := DeclareTopology(ch); err != nil {
		_ = ch.Close()
		_ = conn.Close()
		return nil, nil, err
	}
	return conn, ch, nil
}
