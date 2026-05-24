package kyc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

var validTransitions = map[SubmissionStatus][]SubmissionStatus{
	StatusPending:     {StatusUnderReview},
	StatusUnderReview: {StatusApproved, StatusRejected},
	StatusApproved:    {},
	StatusRejected:    {},
}

type Service struct {
	repo      Repository
	cache     Cache
	signer    URLSigner
	publisher EventPublisher
}

func NewService(repo Repository, cache Cache, signer URLSigner, publisher EventPublisher) *Service {
	return &Service{repo: repo, cache: cache, signer: signer, publisher: publisher}
}

func (s *Service) CreateSubmission(ctx context.Context, req CreateSubmissionRequest) (*Submission, error) {
	if _, err := time.Parse("2006-01-02", req.DateOfBirth); err != nil {
		return nil, fmt.Errorf("%w: date_of_birth must be YYYY-MM-DD", ErrInvalidDateOfBirth)
	}

	now := time.Now().UTC()
	sub := &Submission{
		ID:          uuid.New().String(),
		UserID:      req.UserID,
		FirstName:   req.FirstName,
		LastName:    req.LastName,
		DateOfBirth: req.DateOfBirth,
		Nationality: req.Nationality,
		Status:      StatusPending,
		SubmittedAt: now,
	}

	event := &Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    EventSubmissionCreated,
		Payload:      map[string]string{"status": string(StatusPending)},
		CreatedAt:    now,
	}

	if err := s.repo.CreateWithEvent(ctx, sub, event); err != nil {
		return nil, fmt.Errorf("Service.CreateSubmission: persist: %w", err)
	}

	return sub, nil
}

func (s *Service) GetSubmission(ctx context.Context, submissionID, callerUserID string) (*SubmissionDetail, error) {
	sub, err := s.repo.GetByID(ctx, submissionID)
	if err != nil {
		return nil, fmt.Errorf("Service.GetSubmission: %w", err)
	}

	if sub.UserID != callerUserID {
		return nil, ErrForbidden
	}

	cached, cacheErr := s.cache.GetSubmissionStatus(ctx, submissionID)
	if cacheErr != nil && !errors.Is(cacheErr, ErrCacheMiss) {
		slog.WarnContext(ctx, "cache.GetSubmissionStatus degraded", "submission_id", submissionID, "error", cacheErr)
	}
	if cacheErr == nil {
		sub.Status = cached
	} else if errors.Is(cacheErr, ErrCacheMiss) {
		if setErr := s.cache.SetSubmissionStatus(ctx, submissionID, sub.Status); setErr != nil {
			slog.WarnContext(ctx, "cache.SetSubmissionStatus failed", "submission_id", submissionID, "error", setErr)
		}
	}

	rawDocs, err := s.repo.GetDocuments(ctx, submissionID)
	if err != nil {
		return nil, fmt.Errorf("Service.GetSubmission: %w", err)
	}

	details := make([]*DocumentDetail, 0, len(rawDocs))
	for _, d := range rawDocs {
		signed, err := s.signer.SignedURL(ctx, d.StorageURL)
		if err != nil {
			return nil, fmt.Errorf("Service.GetSubmission: sign %s: %w", d.ID, err)
		}
		details = append(details, &DocumentDetail{
			ID:           d.ID,
			DocumentType: string(d.DocumentType),
			SignedURL:    signed,
			UploadedAt:   d.UploadedAt,
		})
	}

	return &SubmissionDetail{Submission: sub, Documents: details}, nil
}

func (s *Service) Transition(sub *Submission, to SubmissionStatus) error {
	allowed := validTransitions[sub.Status]
	for _, target := range allowed {
		if target == to {
			sub.Status = to
			return nil
		}
	}
	return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, sub.Status, to)
}

func (s *Service) ListPendingReviews(ctx context.Context, page, pageSize int) ([]*Submission, int, error) {
	subs, total, err := s.repo.ListUnderReview(ctx, page, pageSize)
	if err != nil {
		return nil, 0, fmt.Errorf("Service.ListPendingReviews: %w", err)
	}
	return subs, total, nil
}

func (s *Service) ReviewSubmission(ctx context.Context, submissionID, decision, reviewerNote string) error {
	var toStatus SubmissionStatus
	var eventType string
	switch decision {
	case "approved":
		toStatus = StatusApproved
		eventType = EventKYCApproved
	case "rejected":
		toStatus = StatusRejected
		eventType = EventKYCRejected
	default:
		return fmt.Errorf("%w: decision must be approved or rejected", ErrInvalidTransition)
	}

	sub, err := s.repo.GetByID(ctx, submissionID)
	if err != nil {
		return fmt.Errorf("Service.ReviewSubmission: %w", err)
	}
	if sub.Status != StatusUnderReview {
		return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, sub.Status, toStatus)
	}

	now := time.Now().UTC()
	payload := map[string]string{
		"submission_id": submissionID,
		"decision":      decision,
	}
	var notePtr *string
	if reviewerNote != "" {
		payload["reviewer_note"] = reviewerNote
		notePtr = &reviewerNote
	}

	event := &Event{
		ID:           uuid.New().String(),
		SubmissionID: submissionID,
		EventType:    eventType,
		Payload:      payload,
		CreatedAt:    now,
	}

	if err := s.repo.ReviewTransitionWithEvent(ctx, submissionID, toStatus, now, notePtr, event); err != nil {
		return fmt.Errorf("Service.ReviewSubmission: persist: %w", err)
	}

	pubPayload, err := json.Marshal(map[string]string{"submission_id": submissionID})
	if err != nil {
		slog.ErrorContext(ctx, "failed to marshal review event payload", "error", err)
		return err
	}
	if err := s.publisher.Publish(ctx, eventType, pubPayload); err != nil {
		slog.ErrorContext(ctx, "ReviewSubmission: publish failed", "submission_id", submissionID, "event", eventType, "error", err)
	}

	if err := s.cache.InvalidateSubmissionStatus(ctx, submissionID); err != nil {
		slog.WarnContext(ctx, "ReviewSubmission: cache invalidate failed", "submission_id", submissionID, "error", err)
	}
	return nil
}

func (s *Service) FinalizeSubmission(ctx context.Context, submissionID, userID string) error {
	sub, err := s.repo.GetByID(ctx, submissionID)
	if err != nil {
		return fmt.Errorf("Service.FinalizeSubmission: %w", err)
	}
	if sub.UserID != userID {
		return ErrForbidden
	}

	docs, err := s.repo.GetDocuments(ctx, submissionID)
	if err != nil {
		return fmt.Errorf("Service.FinalizeSubmission: %w", err)
	}
	var hasIDCard, hasSelfie bool
	for _, d := range docs {
		switch d.DocumentType {
		case DocumentTypeIDCard:
			hasIDCard = true
		case DocumentTypeSelfie:
			hasSelfie = true
		}
	}
	if !hasIDCard || !hasSelfie {
		return ErrMissingRequiredDocuments
	}

	if sub.Status != StatusPending {
		return fmt.Errorf("%w: %s → %s", ErrInvalidTransition, sub.Status, StatusUnderReview)
	}

	now := time.Now().UTC()
	event := &Event{
		ID:           uuid.New().String(),
		SubmissionID: submissionID,
		EventType:    EventKYCSubmitted,
		Payload:      map[string]string{"submission_id": submissionID},
		CreatedAt:    now,
	}
	if err := s.repo.TransitionWithEvent(ctx, submissionID, StatusUnderReview, event); err != nil {
		return fmt.Errorf("Service.FinalizeSubmission: persist: %w", err)
	}

	payload, err := json.Marshal(map[string]string{"submission_id": submissionID})
	if err != nil {
		slog.ErrorContext(ctx, "failed to marshal KYCSubmitted payload", "error", err)
		return err
	}
	if err := s.publisher.Publish(ctx, EventKYCSubmitted, payload); err != nil {
		slog.ErrorContext(ctx, "FinalizeSubmission: publish KYCSubmitted failed", "submission_id", submissionID, "error", err)
	}

	if err := s.cache.InvalidateSubmissionStatus(ctx, submissionID); err != nil {
		slog.WarnContext(ctx, "FinalizeSubmission: cache invalidate failed", "submission_id", submissionID, "error", err)
	}
	return nil
}
