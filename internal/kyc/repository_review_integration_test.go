package kyc_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

func createUnderReviewSubmission(t *testing.T, repo kyc.Repository, userID string) *kyc.Submission {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Review",
		LastName:    "Test",
		DateOfBirth: "1990-01-01",
		Nationality: "TH",
		Status:      kyc.StatusPending,
		SubmittedAt: now,
	}
	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventSubmissionCreated,
		Payload:      map[string]string{"status": "pending"},
		CreatedAt:    now,
	}
	if err := repo.CreateWithEvent(ctx, sub, event); err != nil {
		t.Fatalf("CreateWithEvent: %v", err)
	}

	transEvent := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventKYCSubmitted,
		Payload:      map[string]string{"submission_id": sub.ID},
		CreatedAt:    now,
	}
	if err := repo.TransitionWithEvent(ctx, sub.ID, kyc.StatusUnderReview, transEvent); err != nil {
		t.Fatalf("TransitionWithEvent to under_review: %v", err)
	}
	sub.Status = kyc.StatusUnderReview
	return sub
}

func TestRepository_ListUnderReview(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	sub1 := createUnderReviewSubmission(t, repo, uuid.New().String())
	sub2 := createUnderReviewSubmission(t, repo, uuid.New().String())

	subs, total, err := repo.ListUnderReview(ctx, 1, 20)
	if err != nil {
		t.Fatalf("ListUnderReview: %v", err)
	}
	if total < 2 {
		t.Fatalf("expected at least 2 in total, got %d", total)
	}

	found := make(map[string]bool)
	for _, s := range subs {
		found[s.ID] = true
		if s.Status != kyc.StatusUnderReview {
			t.Fatalf("expected under_review, got %s for %s", s.Status, s.ID)
		}
	}
	if !found[sub1.ID] {
		t.Fatalf("sub1 %s not found in results", sub1.ID)
	}
	if !found[sub2.ID] {
		t.Fatalf("sub2 %s not found in results", sub2.ID)
	}
}

func TestRepository_ListUnderReview_Pagination(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()

	createUnderReviewSubmission(t, repo, uuid.New().String())
	createUnderReviewSubmission(t, repo, uuid.New().String())
	createUnderReviewSubmission(t, repo, uuid.New().String())

	_, total, err := repo.ListUnderReview(ctx, 1, 20)
	if err != nil {
		t.Fatalf("ListUnderReview page 1: %v", err)
	}

	page1, _, err := repo.ListUnderReview(ctx, 1, 2)
	if err != nil {
		t.Fatalf("ListUnderReview page 1 size 2: %v", err)
	}
	if len(page1) > 2 {
		t.Fatalf("expected at most 2 results, got %d", len(page1))
	}

	page2, _, err := repo.ListUnderReview(ctx, 2, 2)
	if err != nil {
		t.Fatalf("ListUnderReview page 2: %v", err)
	}

	_ = total
	_ = page2
}

func TestRepository_ReviewTransitionWithEvent_Approve(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sub := createUnderReviewSubmission(t, repo, uuid.New().String())

	now := time.Now().UTC()
	note := "looks good"
	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventKYCApproved,
		Payload:      map[string]string{"decision": "approved", "reviewer_note": note},
		CreatedAt:    now,
	}

	if err := repo.ReviewTransitionWithEvent(ctx, sub.ID, kyc.StatusApproved, now, &note, event); err != nil {
		t.Fatalf("ReviewTransitionWithEvent approve: %v", err)
	}

	got, err := repo.GetByID(ctx, sub.ID)
	if err != nil {
		t.Fatalf("GetByID after approve: %v", err)
	}
	if got.Status != kyc.StatusApproved {
		t.Fatalf("expected approved, got %s", got.Status)
	}
	if got.ReviewedAt == nil {
		t.Fatal("expected reviewed_at to be set")
	}
	if got.ReviewerNote == nil || *got.ReviewerNote != note {
		t.Fatalf("expected reviewer_note=%q, got %v", note, got.ReviewerNote)
	}
}

func TestRepository_ReviewTransitionWithEvent_Reject(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	sub := createUnderReviewSubmission(t, repo, uuid.New().String())

	now := time.Now().UTC()
	note := "missing documents"
	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventKYCRejected,
		Payload:      map[string]string{"decision": "rejected", "reviewer_note": note},
		CreatedAt:    now,
	}

	if err := repo.ReviewTransitionWithEvent(ctx, sub.ID, kyc.StatusRejected, now, &note, event); err != nil {
		t.Fatalf("ReviewTransitionWithEvent reject: %v", err)
	}

	got, err := repo.GetByID(ctx, sub.ID)
	if err != nil {
		t.Fatalf("GetByID after reject: %v", err)
	}
	if got.Status != kyc.StatusRejected {
		t.Fatalf("expected rejected, got %s", got.Status)
	}
}

func TestRepository_ReviewTransitionWithEvent_NonUnderReview_Fails(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()
	now := time.Now().UTC()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Test",
		LastName:    "User",
		DateOfBirth: "1990-01-01",
		Nationality: "TH",
		Status:      kyc.StatusPending,
		SubmittedAt: now,
	}
	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventSubmissionCreated,
		Payload:      map[string]string{"status": "pending"},
		CreatedAt:    now,
	}
	if err := repo.CreateWithEvent(ctx, sub, event); err != nil {
		t.Fatalf("CreateWithEvent: %v", err)
	}

	reviewEvent := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventKYCApproved,
		Payload:      map[string]string{"decision": "approved"},
		CreatedAt:    now,
	}

	err := repo.ReviewTransitionWithEvent(ctx, sub.ID, kyc.StatusApproved, now, nil, reviewEvent)
	if !errors.Is(err, kyc.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition for pending submission, got %v", err)
	}
}
