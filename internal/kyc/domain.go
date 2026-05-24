package kyc

import (
	"errors"
	"time"
)

var (
	ErrSubmissionAlreadyExists = errors.New("kyc submission already exists for this user")
	ErrInvalidTransition       = errors.New("invalid kyc status transition")
	ErrSubmissionNotFound      = errors.New("kyc submission not found")
	ErrInvalidDateOfBirth      = errors.New("invalid date_of_birth")
)

type SubmissionStatus string

const (
	StatusPending     SubmissionStatus = "pending"
	StatusUnderReview SubmissionStatus = "under_review"
	StatusApproved    SubmissionStatus = "approved"
	StatusRejected    SubmissionStatus = "rejected"
)

const (
	EventSubmissionCreated = "submission_created"
	EventStatusChanged     = "status_changed"
)

type Submission struct {
	ID           string
	UserID       string
	FirstName    string
	LastName     string
	DateOfBirth  string
	Nationality  string
	Status       SubmissionStatus
	SubmittedAt  time.Time
	ReviewedAt   *time.Time
	ReviewerNote *string
}

type Event struct {
	ID           string
	SubmissionID string
	EventType    string
	Payload      map[string]string
	CreatedAt    time.Time
}

type CreateSubmissionRequest struct {
	UserID      string
	FirstName   string
	LastName    string
	DateOfBirth string
	Nationality string
}
