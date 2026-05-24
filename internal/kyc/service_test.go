package kyc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

type noopCache struct{}

func (noopCache) GetSubmissionStatus(_ context.Context, _ string) (kyc.SubmissionStatus, error) {
	return "", kyc.ErrCacheMiss
}
func (noopCache) SetSubmissionStatus(_ context.Context, _ string, _ kyc.SubmissionStatus) error {
	return nil
}
func (noopCache) InvalidateSubmissionStatus(_ context.Context, _ string) error { return nil }

type noopSigner struct{}

func (noopSigner) SignedURL(_ context.Context, p string) (string, error) { return p, nil }

type noopPublisher struct{}

func (noopPublisher) Publish(_ context.Context, _ string, _ []byte) error { return nil }
func (noopPublisher) Close() error                                        { return nil }

var _ kyc.EventPublisher = noopPublisher{}

func newSvc(repo kyc.Repository) *kyc.Service {
	return kyc.NewService(repo, noopCache{}, noopSigner{}, noopPublisher{})
}

type fakeRepo struct {
	submission       *kyc.Submission
	createErr        error
	getErr           error
	getByIDErr       error
	eventErr         error
	createWithEvtErr error
	saveDocErr       error
	events           []kyc.Event
	docs             []*kyc.Document
	transitionErr    error
	transitioned     bool
	transitionedTo   kyc.SubmissionStatus
	transitionEvent  *kyc.Event

	underReviewList  []*kyc.Submission
	underReviewTotal int
	listErr          error

	reviewTransitioned    bool
	reviewTransitionedTo  kyc.SubmissionStatus
	reviewTransitionEvent *kyc.Event
	reviewedAt            time.Time
	reviewNote            *string
	reviewTransitionErr   error
}

func (f *fakeRepo) Create(_ context.Context, s *kyc.Submission) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.submission = s
	return nil
}

func (f *fakeRepo) GetByUserID(_ context.Context, _ string) (*kyc.Submission, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	if f.submission == nil {
		return nil, kyc.ErrSubmissionNotFound
	}
	return f.submission, nil
}

func (f *fakeRepo) CreateEvent(_ context.Context, e *kyc.Event) error {
	if f.eventErr != nil {
		return f.eventErr
	}
	f.events = append(f.events, *e)
	return nil
}

func (f *fakeRepo) GetByID(_ context.Context, _ string) (*kyc.Submission, error) {
	if f.getByIDErr != nil {
		return nil, f.getByIDErr
	}
	if f.submission == nil {
		return nil, kyc.ErrSubmissionNotFound
	}
	return f.submission, nil
}

func (f *fakeRepo) GetDocuments(_ context.Context, _ string) ([]*kyc.Document, error) {
	return f.docs, nil
}

func (f *fakeRepo) TransitionWithEvent(_ context.Context, _ string, to kyc.SubmissionStatus, e *kyc.Event) error {
	if f.transitionErr != nil {
		return f.transitionErr
	}
	f.transitioned = true
	f.transitionedTo = to
	f.transitionEvent = e
	if f.submission != nil {
		f.submission.Status = to
	}
	return nil
}

func (f *fakeRepo) SaveDocument(_ context.Context, _ *kyc.Document) error {
	return f.saveDocErr
}

func (f *fakeRepo) CreateWithEvent(_ context.Context, s *kyc.Submission, e *kyc.Event) error {
	if f.createWithEvtErr != nil {
		return f.createWithEvtErr
	}
	f.submission = s
	f.events = append(f.events, *e)
	return nil
}

func (f *fakeRepo) ListUnderReview(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	if f.listErr != nil {
		return nil, 0, f.listErr
	}
	return f.underReviewList, f.underReviewTotal, nil
}

func (f *fakeRepo) ReviewTransitionWithEvent(_ context.Context, _ string, to kyc.SubmissionStatus, reviewedAt time.Time, reviewerNote *string, e *kyc.Event) error {
	if f.reviewTransitionErr != nil {
		return f.reviewTransitionErr
	}
	f.reviewTransitioned = true
	f.reviewTransitionedTo = to
	f.reviewTransitionEvent = e
	f.reviewedAt = reviewedAt
	f.reviewNote = reviewerNote
	if f.submission != nil {
		f.submission.Status = to
	}
	return nil
}

func TestService_CreateSubmission_Success(t *testing.T) {
	repo := &fakeRepo{}
	svc := newSvc(repo)

	req := kyc.CreateSubmissionRequest{
		UserID:      "user-1",
		FirstName:   "John",
		LastName:    "Doe",
		DateOfBirth: "1990-01-15",
		Nationality: "TH",
	}

	sub, err := svc.CreateSubmission(context.Background(), req)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub.Status != kyc.StatusPending {
		t.Fatalf("expected status pending, got %s", sub.Status)
	}
	if sub.UserID != req.UserID {
		t.Fatalf("expected user_id %s, got %s", req.UserID, sub.UserID)
	}
	if len(repo.events) != 1 || repo.events[0].EventType != kyc.EventSubmissionCreated {
		t.Fatalf("expected one submission_created event, got %v", repo.events)
	}
}

func TestService_CreateSubmission_DuplicateRejected(t *testing.T) {
	repo := &fakeRepo{createWithEvtErr: kyc.ErrSubmissionAlreadyExists}
	svc := newSvc(repo)

	req := kyc.CreateSubmissionRequest{
		UserID:      "user-1",
		FirstName:   "John",
		LastName:    "Doe",
		DateOfBirth: "1990-01-15",
		Nationality: "TH",
	}

	_, err := svc.CreateSubmission(context.Background(), req)
	if !errors.Is(err, kyc.ErrSubmissionAlreadyExists) {
		t.Fatalf("expected ErrSubmissionAlreadyExists, got %v", err)
	}
}

func TestService_CreateSubmission_InvalidDateOfBirth(t *testing.T) {
	tests := []struct {
		name string
		dob  string
	}{
		{"empty", ""},
		{"wrong format", "15-01-1990"},
		{"non-date", "not-a-date"},
		{"partial", "1990-01"},
	}
	svc := newSvc(&fakeRepo{})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := kyc.CreateSubmissionRequest{
				UserID:      "user-1",
				FirstName:   "John",
				LastName:    "Doe",
				DateOfBirth: tt.dob,
				Nationality: "TH",
			}
			_, err := svc.CreateSubmission(context.Background(), req)
			if !errors.Is(err, kyc.ErrInvalidDateOfBirth) {
				t.Fatalf("expected ErrInvalidDateOfBirth, got %v", err)
			}
		})
	}
}

func TestService_Transition_PendingToUnderReview(t *testing.T) {
	sub := &kyc.Submission{Status: kyc.StatusPending}
	svc := newSvc(&fakeRepo{})

	if err := svc.Transition(sub, kyc.StatusUnderReview); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub.Status != kyc.StatusUnderReview {
		t.Fatalf("expected under_review, got %s", sub.Status)
	}
}

func TestService_Transition_InvalidFromPending(t *testing.T) {
	tests := []struct {
		name string
		to   kyc.SubmissionStatus
	}{
		{"pending to approved", kyc.StatusApproved},
		{"pending to rejected", kyc.StatusRejected},
	}
	svc := newSvc(&fakeRepo{})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sub := &kyc.Submission{Status: kyc.StatusPending}
			err := svc.Transition(sub, tt.to)
			if !errors.Is(err, kyc.ErrInvalidTransition) {
				t.Fatalf("expected ErrInvalidTransition, got %v", err)
			}
		})
	}
}

func TestService_Transition_UnderReviewToApproved(t *testing.T) {
	sub := &kyc.Submission{Status: kyc.StatusUnderReview}
	svc := newSvc(&fakeRepo{})

	if err := svc.Transition(sub, kyc.StatusApproved); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub.Status != kyc.StatusApproved {
		t.Fatalf("expected approved, got %s", sub.Status)
	}
}

func TestService_Transition_UnderReviewToRejected(t *testing.T) {
	sub := &kyc.Submission{Status: kyc.StatusUnderReview}
	svc := newSvc(&fakeRepo{})

	if err := svc.Transition(sub, kyc.StatusRejected); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if sub.Status != kyc.StatusRejected {
		t.Fatalf("expected rejected, got %s", sub.Status)
	}
}

func TestService_Transition_ApprovedIsTerminal(t *testing.T) {
	targets := []kyc.SubmissionStatus{kyc.StatusPending, kyc.StatusUnderReview, kyc.StatusRejected}
	svc := newSvc(&fakeRepo{})

	for _, to := range targets {
		sub := &kyc.Submission{Status: kyc.StatusApproved}
		if err := svc.Transition(sub, to); !errors.Is(err, kyc.ErrInvalidTransition) {
			t.Fatalf("approved→%s: expected ErrInvalidTransition, got %v", to, err)
		}
	}
}

func TestService_Transition_RejectedIsTerminal(t *testing.T) {
	targets := []kyc.SubmissionStatus{kyc.StatusPending, kyc.StatusUnderReview, kyc.StatusApproved}
	svc := newSvc(&fakeRepo{})

	for _, to := range targets {
		sub := &kyc.Submission{Status: kyc.StatusRejected}
		if err := svc.Transition(sub, to); !errors.Is(err, kyc.ErrInvalidTransition) {
			t.Fatalf("rejected→%s: expected ErrInvalidTransition, got %v", to, err)
		}
	}
}
