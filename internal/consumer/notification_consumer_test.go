package consumer_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/consumer"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func approvedPayload(submissionID, userID string) []byte {
	b, _ := json.Marshal(map[string]string{
		"submission_id": submissionID,
		"user_id":       userID,
	})
	return b
}

func rejectedPayload(submissionID, userID, reviewerNote string) []byte {
	b, _ := json.Marshal(map[string]string{
		"submission_id": submissionID,
		"user_id":       userID,
		"reviewer_note": reviewerNote,
	})
	return b
}

func TestNotificationConsumer_HandleApproved_HappyPath_Acks(t *testing.T) {
	nc := consumer.NewNotificationConsumer(discardLogger())
	d := &fakeDelivery{body: approvedPayload("sub-1", "user-1")}

	nc.HandleApproved(context.Background(), d)

	if !d.acked {
		t.Fatal("expected message to be acked")
	}
	if d.nacked {
		t.Fatal("expected message NOT to be nacked")
	}
}

func TestNotificationConsumer_HandleApproved_InvalidJSON_NacksNoRequeue(t *testing.T) {
	nc := consumer.NewNotificationConsumer(discardLogger())
	d := &fakeDelivery{body: []byte("not json")}

	nc.HandleApproved(context.Background(), d)

	if d.acked {
		t.Fatal("expected message NOT to be acked on invalid JSON")
	}
	if !d.nacked {
		t.Fatal("expected message to be nacked on invalid JSON")
	}
	if d.requeued {
		t.Fatal("expected requeue=false on invalid JSON: permanent failure must not loop")
	}
}

func TestNotificationConsumer_HandleRejected_HappyPath_Acks(t *testing.T) {
	nc := consumer.NewNotificationConsumer(discardLogger())
	d := &fakeDelivery{body: rejectedPayload("sub-2", "user-2", "documents unclear")}

	nc.HandleRejected(context.Background(), d)

	if !d.acked {
		t.Fatal("expected message to be acked")
	}
	if d.nacked {
		t.Fatal("expected message NOT to be nacked")
	}
}

func TestNotificationConsumer_HandleRejected_InvalidJSON_NacksNoRequeue(t *testing.T) {
	nc := consumer.NewNotificationConsumer(discardLogger())
	d := &fakeDelivery{body: []byte("{bad json")}

	nc.HandleRejected(context.Background(), d)

	if d.acked {
		t.Fatal("expected message NOT to be acked on invalid JSON")
	}
	if !d.nacked {
		t.Fatal("expected message to be nacked on invalid JSON")
	}
	if d.requeued {
		t.Fatal("expected requeue=false on invalid JSON: permanent failure must not loop")
	}
}

func TestNotificationConsumer_GracefulShutdown_DrainInFlight(t *testing.T) {
	nc := consumer.NewNotificationConsumer(discardLogger())

	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{})
	done := make(chan struct{})

	go func() {
		close(started)
		nc.RunApproved(ctx, make(<-chan consumer.Delivery))
		close(done)
	}()

	<-started
	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("consumer did not stop within 2s after context cancellation")
	}
}
