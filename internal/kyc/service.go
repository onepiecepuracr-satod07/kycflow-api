package kyc

import (
	"context"
	"fmt"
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
	repo Repository
}

func NewService(repo Repository) *Service {
	return &Service{repo: repo}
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
