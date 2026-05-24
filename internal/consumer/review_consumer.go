package consumer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

// Delivery is the minimal interface for an AMQP message delivery.
// Defined here so callers can inject fakes without importing amqp091-go.
type Delivery interface {
	Body() []byte
	Ack() error
	Nack(requeue bool) error
}

// ReviewConsumer processes KYCSubmitted events and transitions submissions to under_review.
type ReviewConsumer struct {
	repo kyc.Repository
}

// NewReviewConsumer constructs a ReviewConsumer.
func NewReviewConsumer(repo kyc.Repository) *ReviewConsumer {
	return &ReviewConsumer{repo: repo}
}

type kycSubmittedPayload struct {
	SubmissionID string `json:"submission_id"`
}

// Handle processes a single delivery. It is safe to call concurrently.
func (rc *ReviewConsumer) Handle(ctx context.Context, d Delivery) {
	var p kycSubmittedPayload
	if err := json.Unmarshal(d.Body(), &p); err != nil {
		slog.ErrorContext(ctx, "ReviewConsumer: unmarshal failed", "error", err, "body", string(d.Body()))
		if nackErr := d.Nack(false); nackErr != nil {
			slog.ErrorContext(ctx, "ReviewConsumer: nack failed", "error", nackErr)
		}
		return
	}

	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: p.SubmissionID,
		EventType:    kyc.EventReviewStarted,
		Payload:      map[string]string{"submission_id": p.SubmissionID},
		CreatedAt:    time.Now().UTC(),
	}

	err := rc.repo.TransitionWithEvent(ctx, p.SubmissionID, kyc.StatusUnderReview, event)
	if err == nil {
		if ackErr := d.Ack(); ackErr != nil {
			slog.ErrorContext(ctx, "ReviewConsumer: ack failed", "error", ackErr, "submission_id", p.SubmissionID)
		}
		return
	}

	if errors.Is(err, kyc.ErrInvalidTransition) {
		slog.InfoContext(ctx, "ReviewConsumer: submission already transitioned, acking idempotent",
			"submission_id", p.SubmissionID)
		if ackErr := d.Ack(); ackErr != nil {
			slog.ErrorContext(ctx, "ReviewConsumer: ack failed", "error", ackErr, "submission_id", p.SubmissionID)
		}
		return
	}

	slog.ErrorContext(ctx, "ReviewConsumer: transition failed, nacking",
		"error", fmt.Errorf("ReviewConsumer.Handle: %w", err),
		"submission_id", p.SubmissionID)
	if nackErr := d.Nack(true); nackErr != nil {
		slog.ErrorContext(ctx, "ReviewConsumer: nack failed", "error", nackErr)
	}
}

// Run consumes deliveries from the channel until ctx is cancelled.
// It drains in-flight messages before returning.
func (rc *ReviewConsumer) Run(ctx context.Context, deliveries <-chan Delivery) {
	for {
		select {
		case d, ok := <-deliveries:
			if !ok {
				return
			}
			rc.Handle(ctx, d)
		case <-ctx.Done():
			drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			drainDeliveries(drainCtx, deliveries, rc.Handle)
			cancel()
			return
		}
	}
}

func drainDeliveries(ctx context.Context, deliveries <-chan Delivery, handle func(context.Context, Delivery)) {
	for {
		select {
		case d, ok := <-deliveries:
			if !ok {
				return
			}
			handle(ctx, d)
		case <-ctx.Done():
			return
		default:
			return
		}
	}
}
