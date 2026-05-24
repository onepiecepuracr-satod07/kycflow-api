package kyc

import (
	"context"
	"errors"
	"time"
)

var (
	ErrSubmissionAlreadyExists  = errors.New("kyc submission already exists for this user")
	ErrInvalidTransition        = errors.New("invalid kyc status transition")
	ErrSubmissionNotFound       = errors.New("kyc submission not found")
	ErrInvalidDateOfBirth       = errors.New("invalid date_of_birth")
	ErrInvalidDocumentType      = errors.New("invalid document_type: must be id_card or selfie")
	ErrForbidden                = errors.New("access forbidden")
	ErrMissingRequiredDocuments = errors.New("missing required documents: id_card and selfie are both required")
)

type URLSigner interface {
	SignedURL(ctx context.Context, objectPath string) (string, error)
}

type EventPublisher interface {
	Publish(ctx context.Context, eventType string, payload []byte) error
	Close() error
}

type Cache interface {
	GetSubmissionStatus(ctx context.Context, submissionID string) (SubmissionStatus, error)
	SetSubmissionStatus(ctx context.Context, submissionID string, status SubmissionStatus) error
	InvalidateSubmissionStatus(ctx context.Context, submissionID string) error
}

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
	EventKYCSubmitted      = "kyc_submitted"
	EventReviewStarted     = "review_started"
	EventKYCApproved       = "kyc_approved"
	EventKYCRejected       = "kyc_rejected"
)

const (
	RoutingKeyKYCSubmitted = EventKYCSubmitted
	RoutingKeyKYCApproved  = EventKYCApproved
	RoutingKeyKYCRejected  = EventKYCRejected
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

type DocumentType string

const (
	DocumentTypeIDCard DocumentType = "id_card"
	DocumentTypeSelfie DocumentType = "selfie"
)

func ParseDocumentType(s string) (DocumentType, error) {
	switch DocumentType(s) {
	case DocumentTypeIDCard, DocumentTypeSelfie:
		return DocumentType(s), nil
	default:
		return "", ErrInvalidDocumentType
	}
}

type Document struct {
	ID           string
	SubmissionID string
	DocumentType DocumentType
	StorageURL   string
	UploadedAt   time.Time
}

type DocumentDetail struct {
	ID           string
	DocumentType string
	SignedURL    string
	UploadedAt   time.Time
}

type SubmissionDetail struct {
	Submission *Submission
	Documents  []*DocumentDetail
}

type CreateSubmissionRequest struct {
	UserID      string
	FirstName   string
	LastName    string
	DateOfBirth string
	Nationality string
}
