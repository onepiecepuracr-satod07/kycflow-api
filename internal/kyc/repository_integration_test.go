package kyc_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/db"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

func newTestRepo(t *testing.T) (kyc.Repository, func()) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set — skipping integration test")
	}

	ctx := context.Background()
	pool, err := db.ConnectPostgres(ctx, dsn)
	if err != nil {
		t.Fatalf("connect postgres: %v", err)
	}
	if err := db.RunMigrations(ctx, pool); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	repo := kyc.NewRepository(pool)
	cleanup := func() { pool.Close() }
	return repo, cleanup
}

func TestRepository_Create_And_GetByUserID(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Jane",
		LastName:    "Smith",
		DateOfBirth: "1985-06-20",
		Nationality: "US",
		Status:      kyc.StatusPending,
		SubmittedAt: time.Now().UTC().Truncate(time.Millisecond),
	}

	if err := repo.Create(ctx, sub); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.GetByUserID(ctx, userID)
	if err != nil {
		t.Fatalf("GetByUserID: %v", err)
	}
	if got.ID != sub.ID {
		t.Fatalf("ID: want %s, got %s", sub.ID, got.ID)
	}
	if got.Status != kyc.StatusPending {
		t.Fatalf("Status: want pending, got %s", got.Status)
	}
	if got.FirstName != sub.FirstName {
		t.Fatalf("FirstName: want %s, got %s", sub.FirstName, got.FirstName)
	}
}

func TestRepository_GetByUserID_NotFound(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	_, err := repo.GetByUserID(context.Background(), uuid.New().String())
	if !errors.Is(err, kyc.ErrSubmissionNotFound) {
		t.Fatalf("expected ErrSubmissionNotFound, got %v", err)
	}
}

func TestRepository_CreateEvent(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Bob",
		LastName:    "Builder",
		DateOfBirth: "1970-03-10",
		Nationality: "GB",
		Status:      kyc.StatusPending,
		SubmittedAt: time.Now().UTC(),
	}
	if err := repo.Create(ctx, sub); err != nil {
		t.Fatalf("Create submission: %v", err)
	}

	event := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		EventType:    kyc.EventSubmissionCreated,
		Payload:      map[string]string{"status": "pending"},
		CreatedAt:    time.Now().UTC(),
	}
	if err := repo.CreateEvent(ctx, event); err != nil {
		t.Fatalf("CreateEvent: %v", err)
	}
}

func TestRepository_CreateWithEvent_Atomic(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()
	now := time.Now().UTC()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Alice",
		LastName:    "Liddell",
		DateOfBirth: "2000-04-04",
		Nationality: "GB",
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

	got, err := repo.GetByUserID(ctx, userID)
	if err != nil {
		t.Fatalf("GetByUserID after CreateWithEvent: %v", err)
	}
	if got.ID != sub.ID {
		t.Fatalf("ID: want %s, got %s", sub.ID, got.ID)
	}
}

func TestRepository_GetByID(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()
	subID := uuid.New().String()

	sub := &kyc.Submission{
		ID:          subID,
		UserID:      userID,
		FirstName:   "Get",
		LastName:    "ByID",
		DateOfBirth: "1995-07-07",
		Nationality: "DE",
		Status:      kyc.StatusPending,
		SubmittedAt: time.Now().UTC().Truncate(time.Millisecond),
	}
	if err := repo.Create(ctx, sub); err != nil {
		t.Fatalf("Create: %v", err)
	}

	got, err := repo.GetByID(ctx, subID)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	if got.ID != subID {
		t.Fatalf("ID: want %s, got %s", subID, got.ID)
	}
	if got.UserID != userID {
		t.Fatalf("UserID: want %s, got %s", userID, got.UserID)
	}

	_, err = repo.GetByID(ctx, uuid.New().String())
	if !errors.Is(err, kyc.ErrSubmissionNotFound) {
		t.Fatalf("missing submission: want ErrSubmissionNotFound, got %v", err)
	}
}

func TestRepository_GetDocuments(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()
	subID := uuid.New().String()

	sub := &kyc.Submission{
		ID:          subID,
		UserID:      userID,
		FirstName:   "Doc",
		LastName:    "Owner",
		DateOfBirth: "1988-03-03",
		Nationality: "JP",
		Status:      kyc.StatusPending,
		SubmittedAt: time.Now().UTC(),
	}
	if err := repo.Create(ctx, sub); err != nil {
		t.Fatalf("Create: %v", err)
	}

	docs, err := repo.GetDocuments(ctx, subID)
	if err != nil {
		t.Fatalf("GetDocuments (empty): %v", err)
	}
	if len(docs) != 0 {
		t.Fatalf("want 0 docs, got %d", len(docs))
	}

	doc := &kyc.Document{
		ID:           uuid.New().String(),
		SubmissionID: subID,
		DocumentType: kyc.DocumentTypeIDCard,
		StorageURL:   "gs://bucket/id.jpg",
		UploadedAt:   time.Now().UTC().Truncate(time.Millisecond),
	}
	if err := repo.SaveDocument(ctx, doc); err != nil {
		t.Fatalf("SaveDocument: %v", err)
	}

	docs, err = repo.GetDocuments(ctx, subID)
	if err != nil {
		t.Fatalf("GetDocuments (with row): %v", err)
	}
	if len(docs) != 1 {
		t.Fatalf("want 1 doc, got %d", len(docs))
	}
	got := docs[0]
	if got.ID != doc.ID {
		t.Fatalf("doc ID: want %s, got %s", doc.ID, got.ID)
	}
	if got.DocumentType != doc.DocumentType {
		t.Fatalf("doc type: want %s, got %s", doc.DocumentType, got.DocumentType)
	}
	if got.StorageURL != doc.StorageURL {
		t.Fatalf("storage URL: want %s, got %s", doc.StorageURL, got.StorageURL)
	}
}

func TestRepository_SaveDocument(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Doc",
		LastName:    "Owner",
		DateOfBirth: "1985-05-10",
		Nationality: "SG",
		Status:      kyc.StatusPending,
		SubmittedAt: time.Now().UTC(),
	}
	if err := repo.Create(ctx, sub); err != nil {
		t.Fatalf("Create submission: %v", err)
	}

	doc := &kyc.Document{
		ID:           uuid.New().String(),
		SubmissionID: sub.ID,
		DocumentType: kyc.DocumentTypeIDCard,
		StorageURL:   "submissions/" + sub.ID + "/id_card/front.jpg",
		UploadedAt:   time.Now().UTC(),
	}
	if err := repo.SaveDocument(ctx, doc); err != nil {
		t.Fatalf("SaveDocument: %v", err)
	}
}

func TestRepository_CreateWithEvent_DuplicateReturnsError(t *testing.T) {
	repo, cleanup := newTestRepo(t)
	defer cleanup()

	ctx := context.Background()
	userID := uuid.New().String()
	now := time.Now().UTC()

	sub := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Alice",
		LastName:    "Liddell",
		DateOfBirth: "2000-04-04",
		Nationality: "GB",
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
		t.Fatalf("first CreateWithEvent: %v", err)
	}

	sub2 := &kyc.Submission{
		ID:          uuid.New().String(),
		UserID:      userID,
		FirstName:   "Alice",
		LastName:    "Liddell",
		DateOfBirth: "2000-04-04",
		Nationality: "GB",
		Status:      kyc.StatusPending,
		SubmittedAt: now,
	}
	event2 := &kyc.Event{
		ID:           uuid.New().String(),
		SubmissionID: sub2.ID,
		EventType:    kyc.EventSubmissionCreated,
		Payload:      map[string]string{"status": "pending"},
		CreatedAt:    now,
	}

	err := repo.CreateWithEvent(ctx, sub2, event2)
	if !errors.Is(err, kyc.ErrSubmissionAlreadyExists) {
		t.Fatalf("expected ErrSubmissionAlreadyExists on duplicate, got %v", err)
	}
}
