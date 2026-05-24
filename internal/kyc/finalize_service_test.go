package kyc_test

import (
	"context"
	"errors"
	"testing"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

type fakePublisher struct {
	publishedType    string
	publishedPayload []byte
	publishErr       error
}

func (f *fakePublisher) Publish(_ context.Context, eventType string, payload []byte) error {
	if f.publishErr != nil {
		return f.publishErr
	}
	f.publishedType = eventType
	f.publishedPayload = payload
	return nil
}

func (f *fakePublisher) Close() error { return nil }

func newSvcWithPublisher(repo kyc.Repository, pub *fakePublisher) *kyc.Service {
	return kyc.NewService(repo, noopCache{}, noopSigner{}, pub)
}

func pendingSubmission(id, userID string) *kyc.Submission {
	return &kyc.Submission{ID: id, UserID: userID, Status: kyc.StatusPending}
}

func bothDocs(submissionID string) []*kyc.Document {
	return []*kyc.Document{
		{ID: "d1", SubmissionID: submissionID, DocumentType: kyc.DocumentTypeIDCard},
		{ID: "d2", SubmissionID: submissionID, DocumentType: kyc.DocumentTypeSelfie},
	}
}

func TestService_FinalizeSubmission_HappyPath(t *testing.T) {
	sub := pendingSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub, docs: bothDocs("sub-1")}
	pub := &fakePublisher{}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.FinalizeSubmission(context.Background(), "sub-1", "user-1"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !repo.transitioned {
		t.Fatal("expected TransitionWithEvent to be called")
	}
	if repo.transitionedTo != kyc.StatusUnderReview {
		t.Fatalf("expected under_review, got %s", repo.transitionedTo)
	}
	if repo.transitionEvent == nil || repo.transitionEvent.EventType != kyc.EventKYCSubmitted {
		t.Fatalf("expected kyc_submitted event, got %v", repo.transitionEvent)
	}
	if pub.publishedType != kyc.EventKYCSubmitted {
		t.Fatalf("expected KYCSubmitted published, got %s", pub.publishedType)
	}
}

func TestService_FinalizeSubmission_NotFound(t *testing.T) {
	repo := &fakeRepo{getByIDErr: kyc.ErrSubmissionNotFound}
	svc := newSvcWithPublisher(repo, &fakePublisher{})

	err := svc.FinalizeSubmission(context.Background(), "no-such", "user-1")
	if !errors.Is(err, kyc.ErrSubmissionNotFound) {
		t.Fatalf("expected ErrSubmissionNotFound, got %v", err)
	}
}

func TestService_FinalizeSubmission_Forbidden(t *testing.T) {
	sub := pendingSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub}
	svc := newSvcWithPublisher(repo, &fakePublisher{})

	err := svc.FinalizeSubmission(context.Background(), "sub-1", "other-user")
	if !errors.Is(err, kyc.ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}

func TestService_FinalizeSubmission_MissingIDCard(t *testing.T) {
	sub := pendingSubmission("sub-1", "user-1")
	repo := &fakeRepo{
		submission: sub,
		docs:       []*kyc.Document{{ID: "d1", SubmissionID: "sub-1", DocumentType: kyc.DocumentTypeSelfie}},
	}
	svc := newSvcWithPublisher(repo, &fakePublisher{})

	err := svc.FinalizeSubmission(context.Background(), "sub-1", "user-1")
	if !errors.Is(err, kyc.ErrMissingRequiredDocuments) {
		t.Fatalf("expected ErrMissingRequiredDocuments, got %v", err)
	}
}

func TestService_FinalizeSubmission_MissingSelfie(t *testing.T) {
	sub := pendingSubmission("sub-1", "user-1")
	repo := &fakeRepo{
		submission: sub,
		docs:       []*kyc.Document{{ID: "d1", SubmissionID: "sub-1", DocumentType: kyc.DocumentTypeIDCard}},
	}
	svc := newSvcWithPublisher(repo, &fakePublisher{})

	err := svc.FinalizeSubmission(context.Background(), "sub-1", "user-1")
	if !errors.Is(err, kyc.ErrMissingRequiredDocuments) {
		t.Fatalf("expected ErrMissingRequiredDocuments, got %v", err)
	}
}

func TestService_FinalizeSubmission_NonPending(t *testing.T) {
	sub := &kyc.Submission{ID: "sub-1", UserID: "user-1", Status: kyc.StatusUnderReview}
	repo := &fakeRepo{submission: sub, docs: bothDocs("sub-1")}
	svc := newSvcWithPublisher(repo, &fakePublisher{})

	err := svc.FinalizeSubmission(context.Background(), "sub-1", "user-1")
	if !errors.Is(err, kyc.ErrInvalidTransition) {
		t.Fatalf("expected ErrInvalidTransition, got %v", err)
	}
}

func TestService_FinalizeSubmission_PublishFailure_BestEffort(t *testing.T) {
	sub := pendingSubmission("sub-1", "user-1")
	repo := &fakeRepo{submission: sub, docs: bothDocs("sub-1")}
	pub := &fakePublisher{publishErr: errors.New("rabbitmq down")}
	svc := newSvcWithPublisher(repo, pub)

	if err := svc.FinalizeSubmission(context.Background(), "sub-1", "user-1"); err != nil {
		t.Fatalf("expected no error on publish failure (best-effort), got %v", err)
	}
	if !repo.transitioned {
		t.Fatal("DB should still be transitioned even when publish fails")
	}
}
