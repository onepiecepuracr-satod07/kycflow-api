package messaging

import (
	"context"
	"fmt"
	"log/slog"

	amqp "github.com/rabbitmq/amqp091-go"
)

type EventPublisher interface {
	Publish(ctx context.Context, eventType string, payload []byte) error
	Close() error
}

type amqpPublisher struct {
	conn     *amqp.Connection
	exchange string
}

func NewAMQPPublisher(conn *amqp.Connection, exchange string) EventPublisher {
	return &amqpPublisher{conn: conn, exchange: exchange}
}

func (p *amqpPublisher) Publish(ctx context.Context, eventType string, payload []byte) error {
	ch, err := p.conn.Channel()
	if err != nil {
		return fmt.Errorf("amqpPublisher.Publish: open channel: %w", err)
	}
	defer func() {
		if cerr := ch.Close(); cerr != nil {
			slog.WarnContext(ctx, "failed to close amqp channel", "error", cerr)
		}
	}()

	headers := amqp.Table{"event_type": eventType}
	InjectTraceContext(ctx, headers)

	if err := ch.PublishWithContext(ctx, p.exchange, eventType, false, false, amqp.Publishing{
		ContentType: "application/json",
		Body:        payload,
		Headers:     headers,
	}); err != nil {
		return fmt.Errorf("amqpPublisher.Publish: %w", err)
	}
	return nil
}

func (p *amqpPublisher) Close() error {
	return p.conn.Close()
}
