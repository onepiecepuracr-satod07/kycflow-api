package kyc_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

// fakeCache implements kyc.Cache for tests.
type fakeCache struct {
	status    kyc.SubmissionStatus
	hitErr    error // nil means hit with status; ErrCacheMiss means miss; other = real error
	setCalled bool
	delCalled bool
}

func (f *fakeCache) GetSubmissionStatus(_ context.Context, _ string) (kyc.SubmissionStatus, error) {
	return f.status, f.hitErr
}

func (f *fakeCache) SetSubmissionStatus(_ context.Context, _ string, _ kyc.SubmissionStatus) error {
	f.setCalled = true
	return nil
}

func (f *fakeCache) InvalidateSubmissionStatus(_ context.Context, _ string) error {
	f.delCalled = true
	return nil
}

// fakeSigner implements kyc.URLSigner for tests.
type fakeSigner struct {
	signed map[string]string
}

func (f *fakeSigner) SignedURL(_ context.Context, path string) (string, error) {
	if u, ok := f.signed[path]; ok {
		return u, nil
	}
	return "signed://" + path, nil
}

// extendedFakeRepo extends fakeRepo with GetByID and GetDocuments.
type extendedFakeRepo struct {
	fakeRepo
	byIDSub   *kyc.Submission
	byIDErr   error
	docs      []*kyc.Document
	docsErr   error
	byIDCalls int
}

func (r *extendedFakeRepo) GetByID(_ context.Context, _ string) (*kyc.Submission, error) {
	r.byIDCalls++
	if r.byIDErr != nil {
		return nil, r.byIDErr
	}
	return r.byIDSub, nil
}

func (r *extendedFakeRepo) GetDocuments(_ context.Context, _ string) ([]*kyc.Document, error) {
	if r.docsErr != nil {
		return nil, r.docsErr
	}
	return r.docs, nil
}

// ---- Service tests ----

func TestService_GetSubmission_HappyPath(t *testing.T) {
	now := time.Now().UTC()
	sub := &kyc.Submission{
		ID:          "sub-1",
		UserID:      "user-1",
		FirstName:   "John",
		LastName:    "Doe",
		DateOfBirth: "1990-01-15",
		Nationality: "TH",
		Status:      kyc.StatusPending,
		SubmittedAt: now,
	}
	docs := []*kyc.Document{
		{ID: "doc-1", SubmissionID: "sub-1", DocumentType: "id_card", StorageURL: "gs://bucket/id.jpg", UploadedAt: now},
	}
	repo := &extendedFakeRepo{byIDSub: sub, docs: docs}
	cache := &fakeCache{hitErr: kyc.ErrCacheMiss}
	svc := kyc.NewService(repo, cache, &fakeSigner{}, noopPublisher{})

	detail, err := svc.GetSubmission(context.Background(), "sub-1", "user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.Submission.ID != "sub-1" {
		t.Fatalf("want sub-1, got %s", detail.Submission.ID)
	}
	if len(detail.Documents) != 1 {
		t.Fatalf("want 1 document, got %d", len(detail.Documents))
	}
	if detail.Documents[0].SignedURL != "signed://gs://bucket/id.jpg" {
		t.Fatalf("unexpected signed URL: %s", detail.Documents[0].SignedURL)
	}
}

func TestService_GetSubmission_NotFound(t *testing.T) {
	repo := &extendedFakeRepo{byIDErr: kyc.ErrSubmissionNotFound}
	cache := &fakeCache{hitErr: kyc.ErrCacheMiss}
	svc := kyc.NewService(repo, cache, &fakeSigner{}, noopPublisher{})

	_, err := svc.GetSubmission(context.Background(), "no-such", "user-1")
	if !errors.Is(err, kyc.ErrSubmissionNotFound) {
		t.Fatalf("want ErrSubmissionNotFound, got %v", err)
	}
}

func TestService_GetSubmission_Forbidden(t *testing.T) {
	sub := &kyc.Submission{ID: "sub-1", UserID: "owner-user"}
	repo := &extendedFakeRepo{byIDSub: sub}
	cache := &fakeCache{hitErr: kyc.ErrCacheMiss}
	svc := kyc.NewService(repo, cache, &fakeSigner{}, noopPublisher{})

	_, err := svc.GetSubmission(context.Background(), "sub-1", "other-user")
	if !errors.Is(err, kyc.ErrForbidden) {
		t.Fatalf("want ErrForbidden, got %v", err)
	}
}

func TestService_GetSubmission_CacheHit(t *testing.T) {
	now := time.Now().UTC()
	sub := &kyc.Submission{
		ID:          "sub-1",
		UserID:      "user-1",
		Status:      kyc.StatusPending,
		SubmittedAt: now,
	}
	repo := &extendedFakeRepo{byIDSub: sub}
	cache := &fakeCache{status: kyc.StatusApproved, hitErr: nil}
	svc := kyc.NewService(repo, cache, &fakeSigner{}, noopPublisher{})

	detail, err := svc.GetSubmission(context.Background(), "sub-1", "user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if detail.Submission.Status != kyc.StatusApproved {
		t.Fatalf("want status from cache (approved), got %s", detail.Submission.Status)
	}
	if repo.byIDCalls != 1 {
		t.Fatalf("GetByID must still be called for ownership; got %d calls", repo.byIDCalls)
	}
	if cache.setCalled {
		t.Error("SetSubmissionStatus must not be called on cache hit")
	}
}

// ---- Handler tests ----

type fakeServicer struct {
	detail    *kyc.SubmissionDetail
	detailErr error
}

func (f *fakeServicer) CreateSubmission(_ context.Context, _ kyc.CreateSubmissionRequest) (*kyc.Submission, error) {
	return nil, nil
}

func (f *fakeServicer) GetSubmission(_ context.Context, _, _ string) (*kyc.SubmissionDetail, error) {
	return f.detail, f.detailErr
}

func (f *fakeServicer) FinalizeSubmission(_ context.Context, _, _ string) error {
	return nil
}

func (f *fakeServicer) ListPendingReviews(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	return nil, 0, nil
}

func (f *fakeServicer) ReviewSubmission(_ context.Context, _, _, _ string) error {
	return nil
}

func newTestRouter(svc kyc.Servicer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := kyc.NewHandler(svc, nil, nil)
	rg := r.Group("/api/v1/kyc")
	rg.Use(func(c *gin.Context) {
		c.Set("user_id", "user-1")
		c.Next()
	})
	kyc.RegisterRoutes(rg, h, alwaysAllowLimiter{})
	return r
}

func TestHandler_GetSubmission_200(t *testing.T) {
	now := time.Now().UTC()
	detail := &kyc.SubmissionDetail{
		Submission: &kyc.Submission{
			ID:          "sub-1",
			UserID:      "user-1",
			FirstName:   "John",
			LastName:    "Doe",
			DateOfBirth: "1990-01-15",
			Nationality: "TH",
			Status:      kyc.StatusPending,
			SubmittedAt: now,
		},
		Documents: []*kyc.DocumentDetail{
			{ID: "doc-1", DocumentType: "id_card", SignedURL: "https://signed.example/id.jpg", UploadedAt: now},
		},
	}
	svc := &fakeServicer{detail: detail}
	r := newTestRouter(svc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/kyc/submissions/sub-1", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("want 200, got %d: %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`"submission_id":"sub-1"`, `"document_type":"id_card"`, `"storage_url":"https://signed.example/id.jpg"`} {
		if !strings.Contains(body, want) {
			t.Errorf("response missing %q\nbody: %s", want, body)
		}
	}
}

func TestHandler_GetSubmission_404(t *testing.T) {
	svc := &fakeServicer{detailErr: kyc.ErrSubmissionNotFound}
	r := newTestRouter(svc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/kyc/submissions/no-such", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Fatalf("want 404, got %d", w.Code)
	}
}

func TestHandler_GetSubmission_403(t *testing.T) {
	svc := &fakeServicer{detailErr: kyc.ErrForbidden}
	r := newTestRouter(svc)

	w := httptest.NewRecorder()
	req, _ := http.NewRequest(http.MethodGet, "/api/v1/kyc/submissions/sub-1", nil)
	r.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", w.Code)
	}
}
