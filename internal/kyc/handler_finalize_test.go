package kyc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

type fakeFinalSvc struct {
	finalizeErr error
}

func (f *fakeFinalSvc) CreateSubmission(_ context.Context, _ kyc.CreateSubmissionRequest) (*kyc.Submission, error) {
	return nil, nil
}

func (f *fakeFinalSvc) GetSubmission(_ context.Context, _, _ string) (*kyc.SubmissionDetail, error) {
	return nil, nil
}

func (f *fakeFinalSvc) FinalizeSubmission(_ context.Context, _, _ string) error {
	return f.finalizeErr
}

func (f *fakeFinalSvc) ListPendingReviews(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	return nil, 0, nil
}

func (f *fakeFinalSvc) ReviewSubmission(_ context.Context, _, _, _ string) error {
	return nil
}

type alwaysAllowLimiter struct{}

func (alwaysAllowLimiter) Allow(_ context.Context, _ string) (bool, error) { return true, nil }

type denyAllLimiter struct{}

func (denyAllLimiter) Allow(_ context.Context, _ string) (bool, error) { return false, nil }

func newFinalizeRouter(svc kyc.Servicer) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := kyc.NewHandler(svc, &fakeDocRepo{}, &fakeStorage{})
	g := r.Group("/api/v1/kyc")
	g.Use(func(c *gin.Context) {
		c.Set("user_id", "user-test")
		c.Next()
	})
	kyc.RegisterRoutes(g, h, alwaysAllowLimiter{})
	return r
}

func TestHandler_FinalizeSubmission_HappyPath(t *testing.T) {
	r := newFinalizeRouter(&fakeFinalSvc{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FinalizeSubmission_NotFound(t *testing.T) {
	r := newFinalizeRouter(&fakeFinalSvc{finalizeErr: kyc.ErrSubmissionNotFound})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FinalizeSubmission_Forbidden(t *testing.T) {
	r := newFinalizeRouter(&fakeFinalSvc{finalizeErr: kyc.ErrForbidden})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FinalizeSubmission_MissingDocuments(t *testing.T) {
	r := newFinalizeRouter(&fakeFinalSvc{finalizeErr: kyc.ErrMissingRequiredDocuments})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FinalizeSubmission_AlreadySubmitted(t *testing.T) {
	r := newFinalizeRouter(&fakeFinalSvc{finalizeErr: kyc.ErrInvalidTransition})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_FinalizeSubmission_RateLimited(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := kyc.NewHandler(&fakeFinalSvc{}, &fakeDocRepo{}, &fakeStorage{})
	g := r.Group("/api/v1/kyc")
	g.Use(func(c *gin.Context) { c.Set("user_id", "user-test"); c.Next() })
	kyc.RegisterRoutes(g, h, denyAllLimiter{})

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kyc/submissions/sub-1/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d: %s", rec.Code, rec.Body.String())
	}
}
