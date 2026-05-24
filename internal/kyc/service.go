package kyc

import (
	"context"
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
	repo   Repository
	cache  Cache
	signer URLSigner
}

func NewService(repo Repository, cache Cache, signer URLSigner) *Service {
	return &Service{repo: repo, cache: cache, signer: signer}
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
