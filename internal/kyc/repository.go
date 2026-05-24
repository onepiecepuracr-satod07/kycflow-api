package kyc

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

const pgUniqueViolation = "23505"

type Repository interface {
	Create(ctx context.Context, s *Submission) error
	GetByUserID(ctx context.Context, userID string) (*Submission, error)
	GetByID(ctx context.Context, submissionID string) (*Submission, error)
	GetDocuments(ctx context.Context, submissionID string) ([]*Document, error)
	SaveDocument(ctx context.Context, doc *Document) error
	CreateEvent(ctx context.Context, e *Event) error
	CreateWithEvent(ctx context.Context, sub *Submission, event *Event) error
	TransitionWithEvent(ctx context.Context, submissionID string, to SubmissionStatus, event *Event) error
	ListUnderReview(ctx context.Context, page, pageSize int) ([]*Submission, int, error)
	ReviewTransitionWithEvent(ctx context.Context, submissionID string, to SubmissionStatus, reviewedAt time.Time, reviewerNote *string, event *Event) error
}

type pgRepository struct {
	pool *pgxpool.Pool
}

func NewRepository(pool *pgxpool.Pool) Repository {
	return &pgRepository{pool: pool}
}

func (r *pgRepository) Create(ctx context.Context, s *Submission) error {
	const q = `
		INSERT INTO kyc_submissions
			(id, user_id, first_name, last_name, date_of_birth, nationality, status, submitted_at)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7, $8)`

	_, err := r.pool.Exec(ctx, q,
		s.ID, s.UserID, s.FirstName, s.LastName,
		s.DateOfBirth, s.Nationality, string(s.Status), s.SubmittedAt,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return ErrSubmissionAlreadyExists
		}
		return fmt.Errorf("pgRepository.Create: %w", err)
	}
	return nil
}

func (r *pgRepository) GetByUserID(ctx context.Context, userID string) (*Submission, error) {
	const q = `
		SELECT id, user_id, first_name, last_name, date_of_birth::text, nationality,
		       status, submitted_at, reviewed_at, reviewer_note
		FROM kyc_submissions
		WHERE user_id = $1
		LIMIT 1`

	row := r.pool.QueryRow(ctx, q, userID)
	s := &Submission{}
	var reviewedAt *time.Time
	var reviewerNote *string

	err := row.Scan(
		&s.ID, &s.UserID, &s.FirstName, &s.LastName,
		&s.DateOfBirth, &s.Nationality, &s.Status,
		&s.SubmittedAt, &reviewedAt, &reviewerNote,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSubmissionNotFound
		}
		return nil, fmt.Errorf("pgRepository.GetByUserID: %w", err)
	}
	s.ReviewedAt = reviewedAt
	s.ReviewerNote = reviewerNote
	return s, nil
}

func (r *pgRepository) GetByID(ctx context.Context, submissionID string) (*Submission, error) {
	const q = `
		SELECT id, user_id, first_name, last_name, date_of_birth::text, nationality,
		       status, submitted_at, reviewed_at, reviewer_note
		FROM kyc_submissions
		WHERE id = $1
		LIMIT 1`

	row := r.pool.QueryRow(ctx, q, submissionID)
	s := &Submission{}
	var reviewedAt *time.Time
	var reviewerNote *string

	err := row.Scan(
		&s.ID, &s.UserID, &s.FirstName, &s.LastName,
		&s.DateOfBirth, &s.Nationality, &s.Status,
		&s.SubmittedAt, &reviewedAt, &reviewerNote,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSubmissionNotFound
		}
		return nil, fmt.Errorf("pgRepository.GetByID: %w", err)
	}
	s.ReviewedAt = reviewedAt
	s.ReviewerNote = reviewerNote
	return s, nil
}

func (r *pgRepository) GetDocuments(ctx context.Context, submissionID string) ([]*Document, error) {
	const q = `
		SELECT id, submission_id, document_type, storage_url, uploaded_at
		FROM kyc_documents
		WHERE submission_id = $1
		ORDER BY uploaded_at`

	rows, err := r.pool.Query(ctx, q, submissionID)
	if err != nil {
		return nil, fmt.Errorf("pgRepository.GetDocuments: %w", err)
	}
	defer rows.Close()

	var docs []*Document
	for rows.Next() {
		d := &Document{}
		var docType string
		if err := rows.Scan(&d.ID, &d.SubmissionID, &docType, &d.StorageURL, &d.UploadedAt); err != nil {
			return nil, fmt.Errorf("pgRepository.GetDocuments: scan: %w", err)
		}
		d.DocumentType = DocumentType(docType)
		docs = append(docs, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("pgRepository.GetDocuments: rows: %w", err)
	}
	return docs, nil
}

func (r *pgRepository) SaveDocument(ctx context.Context, doc *Document) error {
	const q = `
		INSERT INTO kyc_documents (id, submission_id, document_type, storage_url, uploaded_at)
		VALUES ($1, $2, $3, $4, $5)`

	_, err := r.pool.Exec(ctx, q,
		doc.ID, doc.SubmissionID, string(doc.DocumentType), doc.StorageURL, doc.UploadedAt,
	)
	if err != nil {
		return fmt.Errorf("pgRepository.SaveDocument: %w", err)
	}
	return nil
}

func (r *pgRepository) CreateEvent(ctx context.Context, e *Event) error {
	payloadJSON, err := marshalPayload(e.Payload)
	if err != nil {
		return fmt.Errorf("pgRepository.CreateEvent: %w", err)
	}

	const q = `
		INSERT INTO kyc_events (id, submission_id, event_type, payload, created_at)
		VALUES ($1, $2, $3, $4, $5)`

	_, err = r.pool.Exec(ctx, q,
		e.ID, e.SubmissionID, e.EventType, payloadJSON, e.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("pgRepository.CreateEvent: %w", err)
	}
	return nil
}

func (r *pgRepository) CreateWithEvent(ctx context.Context, sub *Submission, event *Event) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgRepository.CreateWithEvent: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const subQ = `
		INSERT INTO kyc_submissions
			(id, user_id, first_name, last_name, date_of_birth, nationality, status, submitted_at)
		VALUES ($1, $2, $3, $4, $5::date, $6, $7, $8)`

	if _, err = tx.Exec(ctx, subQ,
		sub.ID, sub.UserID, sub.FirstName, sub.LastName,
		sub.DateOfBirth, sub.Nationality, string(sub.Status), sub.SubmittedAt,
	); err != nil {
		if isUniqueViolation(err) {
			return ErrSubmissionAlreadyExists
		}
		return fmt.Errorf("pgRepository.CreateWithEvent: insert submission: %w", err)
	}

	payloadJSON, err := marshalPayload(event.Payload)
	if err != nil {
		return fmt.Errorf("pgRepository.CreateWithEvent: %w", err)
	}

	const evtQ = `
		INSERT INTO kyc_events (id, submission_id, event_type, payload, created_at)
		VALUES ($1, $2, $3, $4, $5)`

	if _, err = tx.Exec(ctx, evtQ,
		event.ID, event.SubmissionID, event.EventType, payloadJSON, event.CreatedAt,
	); err != nil {
		return fmt.Errorf("pgRepository.CreateWithEvent: insert event: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgRepository.CreateWithEvent: commit: %w", err)
	}
	return nil
}

func (r *pgRepository) TransitionWithEvent(ctx context.Context, submissionID string, to SubmissionStatus, event *Event) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgRepository.TransitionWithEvent: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const updateQ = `UPDATE kyc_submissions SET status = $1 WHERE id = $2 AND status = 'pending'`
	tag, err := tx.Exec(ctx, updateQ, string(to), submissionID)
	if err != nil {
		return fmt.Errorf("pgRepository.TransitionWithEvent: update status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidTransition
	}

	payloadJSON, err := marshalPayload(event.Payload)
	if err != nil {
		return fmt.Errorf("pgRepository.TransitionWithEvent: %w", err)
	}

	const evtQ = `INSERT INTO kyc_events (id, submission_id, event_type, payload, created_at) VALUES ($1, $2, $3, $4, $5)`
	if _, err = tx.Exec(ctx, evtQ, event.ID, event.SubmissionID, event.EventType, payloadJSON, event.CreatedAt); err != nil {
		return fmt.Errorf("pgRepository.TransitionWithEvent: insert event: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgRepository.TransitionWithEvent: commit: %w", err)
	}
	return nil
}

func (r *pgRepository) ListUnderReview(ctx context.Context, page, pageSize int) ([]*Submission, int, error) {
	offset := (page - 1) * pageSize

	const countQ = `SELECT COUNT(*) FROM kyc_submissions WHERE status = 'under_review'`
	var total int
	if err := r.pool.QueryRow(ctx, countQ).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("pgRepository.ListUnderReview: count: %w", err)
	}

	const q = `
		SELECT id, user_id, first_name, last_name, date_of_birth::text, nationality,
		       status, submitted_at, reviewed_at, reviewer_note
		FROM kyc_submissions
		WHERE status = 'under_review'
		ORDER BY submitted_at ASC
		LIMIT $1 OFFSET $2`

	rows, err := r.pool.Query(ctx, q, pageSize, offset)
	if err != nil {
		return nil, 0, fmt.Errorf("pgRepository.ListUnderReview: query: %w", err)
	}
	defer rows.Close()

	var subs []*Submission
	for rows.Next() {
		s := &Submission{}
		var reviewedAt *time.Time
		var reviewerNote *string
		if err := rows.Scan(
			&s.ID, &s.UserID, &s.FirstName, &s.LastName,
			&s.DateOfBirth, &s.Nationality, &s.Status,
			&s.SubmittedAt, &reviewedAt, &reviewerNote,
		); err != nil {
			return nil, 0, fmt.Errorf("pgRepository.ListUnderReview: scan: %w", err)
		}
		s.ReviewedAt = reviewedAt
		s.ReviewerNote = reviewerNote
		subs = append(subs, s)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("pgRepository.ListUnderReview: rows: %w", err)
	}
	return subs, total, nil
}

func (r *pgRepository) ReviewTransitionWithEvent(ctx context.Context, submissionID string, to SubmissionStatus, reviewedAt time.Time, reviewerNote *string, event *Event) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("pgRepository.ReviewTransitionWithEvent: begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const updateQ = `
		UPDATE kyc_submissions
		SET status = $1, reviewed_at = $2, reviewer_note = $3
		WHERE id = $4 AND status = 'under_review'`
	tag, err := tx.Exec(ctx, updateQ, string(to), reviewedAt, reviewerNote, submissionID)
	if err != nil {
		return fmt.Errorf("pgRepository.ReviewTransitionWithEvent: update: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrInvalidTransition
	}

	payloadJSON, err := marshalPayload(event.Payload)
	if err != nil {
		return fmt.Errorf("pgRepository.ReviewTransitionWithEvent: %w", err)
	}

	const evtQ = `INSERT INTO kyc_events (id, submission_id, event_type, payload, created_at) VALUES ($1, $2, $3, $4, $5)`
	if _, err = tx.Exec(ctx, evtQ, event.ID, event.SubmissionID, event.EventType, payloadJSON, event.CreatedAt); err != nil {
		return fmt.Errorf("pgRepository.ReviewTransitionWithEvent: insert event: %w", err)
	}

	if err = tx.Commit(ctx); err != nil {
		return fmt.Errorf("pgRepository.ReviewTransitionWithEvent: commit: %w", err)
	}
	return nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation
}

func marshalPayload(payload map[string]string) ([]byte, error) {
	if len(payload) == 0 {
		return nil, nil
	}
	b, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal payload: %w", err)
	}
	return b, nil
}
