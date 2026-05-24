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
	exchangeName = "kyc_events"

	queueSubmitted = "kyc.submitted"
	queueApproved  = "kyc.approved"
	queueRejected  = "kyc.rejected"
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
	nc := consumer.NewNotificationConsumer(logger)

	reviewDeliveries, reviewCh, err := subscribeQueue(amqpConn, queueSubmitted, kyc.RoutingKeyKYCSubmitted, "review-consumer")
	if err != nil {
		logger.ErrorContext(ctx, "subscribe failed", "queue", queueSubmitted, "error", err)
		os.Exit(1)
	}
	defer reviewCh.Close()

	approvedDeliveries, approvedCh, err := subscribeQueue(amqpConn, queueApproved, kyc.RoutingKeyKYCApproved, "notification-approved-consumer")
	if err != nil {
		logger.ErrorContext(ctx, "subscribe failed", "queue", queueApproved, "error", err)
		os.Exit(1)
	}
	defer approvedCh.Close()

	rejectedDeliveries, rejectedCh, err := subscribeQueue(amqpConn, queueRejected, kyc.RoutingKeyKYCRejected, "notification-rejected-consumer")
	if err != nil {
		logger.ErrorContext(ctx, "subscribe failed", "queue", queueRejected, "error", err)
		os.Exit(1)
	}
	defer rejectedCh.Close()

	logger.InfoContext(ctx, "consumers started",
		"queues", []string{queueSubmitted, queueApproved, queueRejected},
	)

	done := make(chan struct{}, 3)
	go func() { rc.Run(ctx, reviewDeliveries); done <- struct{}{} }()
	go func() { nc.RunApproved(ctx, approvedDeliveries); done <- struct{}{} }()
	go func() { nc.RunRejected(ctx, rejectedDeliveries); done <- struct{}{} }()

	<-done
	<-done
	<-done

	logger.InfoContext(ctx, "all consumers stopped")
}

func subscribeQueue(conn *amqp.Connection, queue, routingKey, tag string) (<-chan consumer.Delivery, *amqp.Channel, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, nil, fmt.Errorf("subscribeQueue(%s): open channel: %w", queue, err)
	}

	if err := ch.ExchangeDeclare(exchangeName, "topic", true, false, false, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribeQueue(%s): declare exchange: %w", queue, err)
	}

	if _, err := ch.QueueDeclare(queue, true, false, false, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribeQueue(%s): declare queue: %w", queue, err)
	}

	if err := ch.QueueBind(queue, routingKey, exchangeName, false, nil); err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribeQueue(%s): bind queue: %w", queue, err)
	}

	msgs, err := ch.Consume(queue, tag, false, false, false, false, nil)
	if err != nil {
		ch.Close()
		return nil, nil, fmt.Errorf("subscribeQueue(%s): consume: %w", queue, err)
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
