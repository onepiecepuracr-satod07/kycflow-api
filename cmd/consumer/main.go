package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	amqp "github.com/rabbitmq/amqp091-go"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/consumer"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/db"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/messaging"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/observability"
)

const (
	queueName    = "kyc.submitted"
	exchangeName = "kyc_events"
	consumerTag  = "review-consumer"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	logger := observability.NewLogger()

	pgDSN := mustEnv("DATABASE_URL")
	pool, err := db.ConnectPostgres(ctx, pgDSN)
	if err != nil {
		logger.ErrorContext(ctx, "postgres connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	amqpURL := mustEnv("RABBITMQ_URL")
	amqpConn, err := messaging.ConnectRabbitMQ(amqpURL)
	if err != nil {
		logger.ErrorContext(ctx, "rabbitmq connection failed", "error", err)
		os.Exit(1)
	}
	defer amqpConn.Close()

	repo := kyc.NewRepository(pool)
	rc := consumer.NewReviewConsumer(repo)

	deliveries, ch, err := subscribe(amqpConn)
	if err != nil {
		logger.ErrorContext(ctx, "subscribe failed", "error", err)
		os.Exit(1)
	}
	defer ch.Close()

	logger.InfoContext(ctx, "review consumer started", "queue", queueName)

	rc.Run(ctx, deliveries)

	logger.InfoContext(ctx, "review consumer stopped")
}

func subscribe(conn *amqp.Connection) (<-chan consumer.Delivery, *amqp.Channel, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, nil, fmt.Errorf("subscribe: open channel: %w", err)
	}

	if err := ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribe: declare exchange: %w", err)
	}

	if _, err := ch.QueueDeclare(queueName, true, false, false, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribe: declare queue: %w", err)
	}

	if err := ch.QueueBind(queueName, kyc.RoutingKeyKYCSubmitted, exchangeName, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribe: bind queue: %w", err)
	}

	msgs, err := ch.Consume(queueName, consumerTag, false, false, false, false, nil)
	if err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribe: consume: %w", err)
	}

	out := make(chan consumer.Delivery)
	go func() {
		defer close(out)
		for d := range msgs {
			d := d
			out <- &amqpDelivery{d: d}
		}
	}()

	return out, ch, nil
}

// amqpDelivery wraps amqp.Delivery to satisfy consumer.Delivery.
type amqpDelivery struct {
	d amqp.Delivery
}

func (a *amqpDelivery) Body() []byte            { return a.d.Body }
func (a *amqpDelivery) Ack() error              { return a.d.Ack(false) }
func (a *amqpDelivery) Nack(requeue bool) error { return a.d.Nack(false, requeue) }

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		fmt.Fprintf(os.Stderr, "required env var %s is not set\n", key)
		os.Exit(1)
	}
	return v
}
