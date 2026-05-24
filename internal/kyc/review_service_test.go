package kyc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

func underReviewSubmission(id, userID string) *kyc.Submission {
	return &kyc.Submission{ID: id, UserID: userID, Status: kyc.StatusUnderReview}
}

func TestService_ListPendingReviews_ReturnsList(t *testing.T) {
	subs := []*kyc.Submission{
		underReviewSubmission("sub-1", "user-1"),
		underReviewSubmission("sub-2", "user-2"),
	}
	repo := &fakeRepo{underReviewList: subs, underReviewTotal: 2}
	svc := newSvc(repo)

	got, total, err := svc.ListPendingReviews(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 2 {
		t.Fatalf("expected total 2, got %d", total)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 submissions, got %d", len(got))
	}
	for _, s := range got {
		if s.Status != kyc.StatusUnderReview {
			t.Fatalf("expected under_review, got %s", s.Status)
		}
	}
}

func TestService_ListPendingReviews_EmptyPage(t *testing.T) {
	repo := &fakeRepo{underReviewList: nil, underReviewTotal: 0}
	svc := newSvc(repo)

	got, total, err := svc.ListPendingReviews(context.Background(), 1, 20)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if total != 0 {
		t.Fatalf("expected total 0, got %d", total)
	}
	if len(got) != 0 {
		t.Fatalf("expected 0 submissions, got %d", len(got))
	}
}

func TestService_ReviewSubmission_Approve(t *testing.T) {
	sub := underReviewSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	pub := &fakePublisher{}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.ReviewSubmission(context.Background(), "sub-1", "approved", "looks good"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !repo.reviewTransitioned {
		t.Fatal("expected ReviewTransitionWithEvent to be called")
	}
	if repo.reviewTransitionedTo != kyc.StatusApproved {
		t.Fatalf("expected approved, got %s", repo.reviewTransitionedTo)
	}
	if repo.reviewTransitionEvent == nil || repo.reviewTransitionEvent.EventType != kyc.EventKYCApproved {
		t.Fatalf("expected KYCApproved event, got %v", repo.reviewTransitionEvent)
	}
	if repo.reviewTransitionEvent.Payload["reviewer_note"] != "looks good" {
		t.Fatalf("expected reviewer_note in payload, got %v", repo.reviewTransitionEvent.Payload)
	}
	if repo.reviewedAt.IsZero() {
		t.Fatal("expected reviewedAt to be set")
	}
	if pub.publishedType != kyc.EventKYCApproved {
		t.Fatalf("expected KYCApproved published, got %s", pub.publishedType)
	}
}

func TestService_ReviewSubmission_Reject(t *testing.T) {
	sub := underReviewSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	pub := &fakePublisher{}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.ReviewSubmission(context.Background(), "sub-1", "rejected", "missing info"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if repo.reviewTransitionedTo != kyc.StatusRejected {
		t.Fatalf("expected rejected, got %s", repo.reviewTransitionedTo)
	}
	if repo.reviewTransitionEvent == nil || repo.reviewTransitionEvent.EventType != kyc.EventKYCRejected {
		t.Fatalf("expected KYCRejected event, got %v", repo.reviewTransitionEvent)
	}
	if repo.reviewTransitionEvent.Payload["reviewer_note"] != "missing info" {
		t.Fatalf("expected reviewer_note in payload, got %v", repo.reviewTransitionEvent.Payload)
	}
	if pub.publishedType != kyc.EventKYCRejected {
		t.Fatalf("expected KYCRejected published, got %s", pub.publishedType)
	}
}

func TestService_ReviewSubmission_NonUnderReview_Returns409(t *testing.T) {
	sub := &kyc.Submission{ID: "sub-1", UserID: "user-1", Status: kyc.StatusPending}
	repo := &fakeRepo{submission: sub}
	svc := newSvc(repo)

	err := svc.ReviewSubmission(context.Background(), "sub-1", "approved", "")
	if !errors.Is(err, kyc.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestService_ReviewSubmission_NotFound(t *testing.T) {
	repo := &fakeRepo{getByIDErr: kyc.ErrSubmissionNotFound}
	svc := newSvc(repo)

	err := svc.ReviewSubmission(context.Background(), "no-such", "approved", "")
	if !errors.Is(err, kyc.ErrSubmissionNotFound) {
		t.Fatalf("expected ErrSubmissionNotFound, got %v", err)
	}
}

func TestService_ReviewSubmission_InvalidDecision(t *testing.T) {
	sub := underReviewSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	svc := newSvc(repo)

	err := svc.ReviewSubmission(context.Background(), "sub-1", "pending", "")
	if !errors.Is(err, kyc.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for invalid decision, got %v", err)
	}
}

func TestService_ReviewSubmission_PublishFailure_BestEffort(t *testing.T) {
	sub := underReviewSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	pub := &fakePublisher{publishErr: errors.New("rabbitmq down")}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.ReviewSubmission(context.Background(), "sub-1", "approved", "ok"); err != nil {
		t.Fatalf("expected no error on publish failure (best-effort), got %v", err)
	}
	if !repo.reviewTransitioned {
		t.Fatal("DB should still be transitioned even when publish fails")
	}
}

func TestService_ReviewSubmission_ReviewerNoteEmpty(t *testing.T) {
	sub := underReviewSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	pub := &fakePublisher{}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.ReviewSubmission(context.Background(), "sub-1", "approved", ""); err != nil {
		t.Fatalf("unexpected error with empty reviewer_note: %v", err)
	}
	if repo.reviewNote != nil {
		t.Fatalf("expected nil reviewer_note for empty string, got %v", repo.reviewNote)
	}
}
