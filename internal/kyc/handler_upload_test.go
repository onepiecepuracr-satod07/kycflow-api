package kyc_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

type fakeStorage struct {
	uploadErr  error
	objectPath string
}

func (f *fakeStorage) Close() error { return nil }

func (f *fakeStorage) Upload(_ context.Context, submissionID, documentType string, _ io.Reader, filename string) (string, error) {
	if f.uploadErr != nil {
		return "", f.uploadErr
	}
	if f.objectPath != "" {
		return f.objectPath, nil
	}
	return "submissions/" + submissionID + "/" + documentType + "/" + filename, nil
}

type fakeDocRepo struct {
	getByIDSubmission *kyc.Submission
	getByIDErr        error
	saveDocErr        error
	savedDoc          *kyc.Document
}

func (f *fakeDocRepo) GetByID(_ context.Context, _ string) (*kyc.Submission, error) {
	if f.getByIDErr != nil {
		return nil, f.getByIDErr
	}
	return f.getByIDSubmission, nil
}

func (f *fakeDocRepo) SaveDocument(_ context.Context, doc *kyc.Document) error {
	if f.saveDocErr != nil {
		return f.saveDocErr
	}
	f.savedDoc = doc
	return nil
}

func buildMultipartRequest(t *testing.T, submissionID, documentType, filename, content string) *http.Request {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)

	_ = w.WriteField("document_type", documentType)

	fw, err := w.CreateFormFile("file", filename)
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := io.Copy(fw, strings.NewReader(content)); err != nil {
		t.Fatalf("copy file content: %v", err)
	}
	w.Close()

	req := httptest.NewRequest(http.MethodPost,
		"/api/v1/kyc/submissions/"+submissionID+"/documents",
		&buf,
	)
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req
}

func newUploadRouter(h *kyc.Handler) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/v1/kyc/submissions/:id/documents", func(c *gin.Context) {
		c.Set("user_id", "user-test")
		c.Set("role", "user")
		h.UploadDocument(c)
	})
	return r
}

type fakeSvc struct{}

func (f *fakeSvc) CreateSubmission(_ context.Context, _ kyc.CreateSubmissionRequest) (*kyc.Submission, error) {
	return nil, nil
}

func (f *fakeSvc) GetSubmission(_ context.Context, _, _ string) (*kyc.SubmissionDetail, error) {
	return nil, nil
}

func (f *fakeSvc) FinalizeSubmission(_ context.Context, _, _ string) error {
	return nil
}

func (f *fakeSvc) ListPendingReviews(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	return nil, 0, nil
}

func (f *fakeSvc) ReviewSubmission(_ context.Context, _, _, _ string) error {
	return nil
}

func newUploadHandler(docRepo kyc.DocumentRepositoryWriter, storage kyc.DocumentStorage) *kyc.Handler {
	return kyc.NewHandler(&fakeSvc{}, docRepo, storage)
}

func TestHandler_UploadDocument_Success(t *testing.T) {
	submission := &kyc.Submission{
		ID:     "sub-123",
		UserID: "user-test",
		Status: kyc.StatusPending,
	}
	repo := &fakeDocRepo{getByIDSubmission: submission}
	storage := &fakeStorage{}
	h := newUploadHandler(repo, storage)

	req := buildMultipartRequest(t, "sub-123", "id_card", "front.jpg", "fake-image-bytes")
	rec := httptest.NewRecorder()
	newUploadRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if repo.savedDoc == nil {
		t.Fatal("expected SaveDocument to be called")
	}
	if repo.savedDoc.SubmissionID != "sub-123" {
		t.Fatalf("expected submission_id sub-123, got %s", repo.savedDoc.SubmissionID)
	}
	if repo.savedDoc.DocumentType != kyc.DocumentTypeIDCard {
		t.Fatalf("expected document_type id_card, got %s", repo.savedDoc.DocumentType)
	}
	if !strings.Contains(repo.savedDoc.StorageURL, "sub-123") {
		t.Fatalf("expected storage_url to contain submission id, got %s", repo.savedDoc.StorageURL)
	}
}

func TestHandler_UploadDocument_InvalidDocumentType(t *testing.T) {
	submission := &kyc.Submission{ID: "sub-123", UserID: "user-test", Status: kyc.StatusPending}
	repo := &fakeDocRepo{getByIDSubmission: submission}
	h := newUploadHandler(repo, &fakeStorage{})

	req := buildMultipartRequest(t, "sub-123", "passport", "doc.jpg", "bytes")
	rec := httptest.NewRecorder()
	newUploadRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_UploadDocument_SubmissionNotFound(t *testing.T) {
	repo := &fakeDocRepo{getByIDErr: kyc.ErrSubmissionNotFound}
	h := newUploadHandler(repo, &fakeStorage{})

	req := buildMultipartRequest(t, "nonexistent", "selfie", "face.jpg", "bytes")
	rec := httptest.NewRecorder()
	newUploadRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_UploadDocument_Selfie(t *testing.T) {
	submission := &kyc.Submission{ID: "sub-456", UserID: "user-test", Status: kyc.StatusPending}
	repo := &fakeDocRepo{getByIDSubmission: submission}
	h := newUploadHandler(repo, &fakeStorage{})

	req := buildMultipartRequest(t, "sub-456", "selfie", "face.jpg", "bytes")
	rec := httptest.NewRecorder()
	newUploadRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if repo.savedDoc.DocumentType != kyc.DocumentTypeSelfie {
		t.Fatalf("expected selfie, got %s", repo.savedDoc.DocumentType)
	}
}

func TestHandler_UploadDocument_StorageError(t *testing.T) {
	submission := &kyc.Submission{ID: "sub-789", UserID: "user-test", Status: kyc.StatusPending}
	repo := &fakeDocRepo{getByIDSubmission: submission}
	storage := &fakeStorage{uploadErr: errors.New("gcs unavailable")}
	h := newUploadHandler(repo, storage)

	req := buildMultipartRequest(t, "sub-789", "id_card", "front.jpg", "bytes")
	rec := httptest.NewRecorder()
	newUploadRouter(h).ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d: %s", rec.Code, rec.Body.String())
	}
}
