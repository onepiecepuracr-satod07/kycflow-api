package consumer_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/consumer"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

// fakeRepo is a test double for kyc.Repository.
type fakeRepo struct {
	transitionErr   error
	transitioned    bool
	transitionedTo  kyc.SubmissionStatus
	transitionEvent *kyc.Event
}

func (f *fakeRepo) Create(_ context.Context, _ *kyc.Submission) error { return nil }
func (f *fakeRepo) GetByUserID(_ context.Context, _ string) (*kyc.Submission, error) {
	return nil, nil
}
func (f *fakeRepo) GetByID(_ context.Context, _ string) (*kyc.Submission, error) { return nil, nil }
func (f *fakeRepo) GetDocuments(_ context.Context, _ string) ([]*kyc.Document, error) {
	return nil, nil
}
func (f *fakeRepo) SaveDocument(_ context.Context, _ *kyc.Document) error { return nil }
func (f *fakeRepo) CreateEvent(_ context.Context, _ *kyc.Event) error     { return nil }
func (f *fakeRepo) CreateWithEvent(_ context.Context, _ *kyc.Submission, _ *kyc.Event) error {
	return nil
}
func (f *fakeRepo) TransitionWithEvent(_ context.Context, _ string, to kyc.SubmissionStatus, e *kyc.Event) error {
	if f.transitionErr != nil {
		return f.transitionErr
	}
	f.transitioned = true
	f.transitionedTo = to
	f.transitionEvent = e
	return nil
}
func (f *fakeRepo) ListUnderReview(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	return nil, 0, nil
}
func (f *fakeRepo) ReviewTransitionWithEvent(_ context.Context, _ string, _ kyc.SubmissionStatus, _ time.Time, _ *string, _ *kyc.Event) error {
	return nil
}

// fakeDelivery captures ack/nack calls.
type fakeDelivery struct {
	body     []byte
	acked    bool
	nacked   bool
	requeued bool
}

func (d *fakeDelivery) Ack() error {
	d.acked = true
	return nil
}

func (d *fakeDelivery) Nack(requeue bool) error {
	d.nacked = true
	d.requeued = requeue
	return nil
}

func (d *fakeDelivery) Body() []byte { return d.body }

func submittedPayload(submissionID string) []byte {
	b, _ := json.Marshal(map[string]string{"submission_id": submissionID})
	return b
}

func TestReviewConsumer_SuccessfulTransition_Acks(t *testing.T) {
	repo := &fakeRepo{}
	c := consumer.NewReviewConsumer(repo)
	delivery := &fakeDelivery{body: submittedPayload("sub-1")}

	c.Handle(context.Background(), delivery)

	if !repo.transitioned {
		t.Fatal("expected TransitionWithEvent to be called")
	}
	if repo.transitionedTo != kyc.StatusUnderReview {
		t.Fatalf("expected under_review, got %s", repo.transitionedTo)
	}
	if repo.transitionEvent == nil || repo.transitionEvent.EventType != kyc.EventReviewStarted {
		t.Fatalf("expected review_started event, got %v", repo.transitionEvent)
	}
	if !delivery.acked {
		t.Fatal("expected message to be acked")
	}
	if delivery.nacked {
		t.Fatal("expected message NOT to be nacked")
	}
}

func TestReviewConsumer_DBError_NacksWithRequeue(t *testing.T) {
	repo := &fakeRepo{transitionErr: errors.New("db connection lost")}
	c := consumer.NewReviewConsumer(repo)
	delivery := &fakeDelivery{body: submittedPayload("sub-1")}

	c.Handle(context.Background(), delivery)

	if delivery.acked {
		t.Fatal("expected message NOT to be acked on DB error")
	}
	if !delivery.nacked {
		t.Fatal("expected message to be nacked on DB error")
	}
	if !delivery.requeued {
		t.Fatal("expected requeue=true on DB error")
	}
}

func TestReviewConsumer_AlreadyUnderReview_AcksIdempotent(t *testing.T) {
	repo := &fakeRepo{transitionErr: kyc.ErrInvalidTransition}
	c := consumer.NewReviewConsumer(repo)
	delivery := &fakeDelivery{body: submittedPayload("sub-1")}

	c.Handle(context.Background(), delivery)

	if !delivery.acked {
		t.Fatal("expected ack for already-transitioned submission (idempotent)")
	}
	if delivery.nacked {
		t.Fatal("expected message NOT to be nacked for ErrInvalidTransition")
	}
}

func TestReviewConsumer_InvalidJSON_NacksNoRequeue(t *testing.T) {
	repo := &fakeRepo{}
	c := consumer.NewReviewConsumer(repo)
	delivery := &fakeDelivery{body: []byte("not json at all")}

	c.Handle(context.Background(), delivery)

	if delivery.acked {
		t.Fatal("expected message NOT to be acked on invalid JSON")
	}
	if !delivery.nacked {
		t.Fatal("expected message to be nacked on invalid JSON")
	}
	if delivery.requeued {
		t.Fatal("expected requeue=false on invalid JSON: permanent failure must not loop")
	}
}

func TestReviewConsumer_GracefulShutdown_DrainInFlight(t *testing.T) {
	repo := &fakeRepo{}
	c := consumer.NewReviewConsumer(repo)

	ctx, cancel := context.WithCancel(context.Background())

	started := make(chan struct{})
	done := make(chan struct{})

	go func() {
		close(started)
		c.Run(ctx, make(<-chan consumer.Delivery))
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
