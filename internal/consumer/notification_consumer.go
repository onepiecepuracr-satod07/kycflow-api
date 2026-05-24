package consumer

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"
)

type NotificationConsumer struct {
	logger *slog.Logger
}

func NewNotificationConsumer(logger *slog.Logger) *NotificationConsumer {
	return &NotificationConsumer{logger: logger}
}

type notificationPayload struct {
	SubmissionID string `json:"submission_id"`
	UserID       string `json:"user_id"`
	ReviewerNote string `json:"reviewer_note,omitempty"`
}

func (nc *NotificationConsumer) HandleApproved(ctx context.Context, d Delivery) {
	var p notificationPayload
	if err := json.Unmarshal(d.Body(), &p); err != nil {
		nc.logger.ErrorContext(ctx, "NotificationConsumer: unmarshal failed", "error", err, "body", string(d.Body()))
		if nackErr := d.Nack(false); nackErr != nil {
			nc.logger.ErrorContext(ctx, "NotificationConsumer: nack failed", "error", nackErr)
		}
		return
	}

	nc.logger.InfoContext(ctx, "kyc notification",
		"user_id", p.UserID,
		"submission_id", p.SubmissionID,
		"status", "approved",
	)

	if ackErr := d.Ack(); ackErr != nil {
		nc.logger.ErrorContext(ctx, "NotificationConsumer: ack failed", "error", ackErr, "submission_id", p.SubmissionID)
	}
}

func (nc *NotificationConsumer) HandleRejected(ctx context.Context, d Delivery) {
	var p notificationPayload
	if err := json.Unmarshal(d.Body(), &p); err != nil {
		nc.logger.ErrorContext(ctx, "NotificationConsumer: unmarshal failed", "error", err, "body", string(d.Body()))
		if nackErr := d.Nack(false); nackErr != nil {
			nc.logger.ErrorContext(ctx, "NotificationConsumer: nack failed", "error", nackErr)
		}
		return
	}

	nc.logger.InfoContext(ctx, "kyc notification",
		"user_id", p.UserID,
		"submission_id", p.SubmissionID,
		"status", "rejected",
		"reviewer_note", p.ReviewerNote,
	)

	if ackErr := d.Ack(); ackErr != nil {
		nc.logger.ErrorContext(ctx, "NotificationConsumer: ack failed", "error", ackErr, "submission_id", p.SubmissionID)
	}
}

func (nc *NotificationConsumer) RunApproved(ctx context.Context, deliveries <-chan Delivery) {
	nc.run(ctx, deliveries, nc.HandleApproved)
}

func (nc *NotificationConsumer) RunRejected(ctx context.Context, deliveries <-chan Delivery) {
	nc.run(ctx, deliveries, nc.HandleRejected)
}

func (nc *NotificationConsumer) run(ctx context.Context, deliveries <-chan Delivery, handle func(context.Context, Delivery)) {
	for {
		select {
		case d, ok := <-deliveries:
			if !ok {
				return
			}
			handle(ctx, d)
		case <-ctx.Done():
			drainCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			drainDeliveries(drainCtx, deliveries, handle)
			cancel()
			return
		}
	}
}
