package kyc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
)

type fakeReviewSvc struct {
	listSubs             []*kyc.Submission
	listTotal            int
	listErr              error
	reviewErr            error
	capturedDecision     string
	capturedNote         string
	capturedSubmissionID string
}

func (f *fakeReviewSvc) CreateSubmission(_ context.Context, _ kyc.CreateSubmissionRequest) (*kyc.Submission, error) {
	return nil, nil
}

func (f *fakeReviewSvc) GetSubmission(_ context.Context, _, _ string) (*kyc.SubmissionDetail, error) {
	return nil, nil
}

func (f *fakeReviewSvc) FinalizeSubmission(_ context.Context, _, _ string) error {
	return nil
}

func (f *fakeReviewSvc) ListPendingReviews(_ context.Context, _, _ int) ([]*kyc.Submission, int, error) {
	return f.listSubs, f.listTotal, f.listErr
}

func (f *fakeReviewSvc) ReviewSubmission(_ context.Context, submissionID, decision, reviewerNote string) error {
	f.capturedSubmissionID = submissionID
	f.capturedDecision = decision
	f.capturedNote = reviewerNote
	return f.reviewErr
}

func newAdminRouter(svc kyc.Servicer, role string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	h := kyc.NewHandler(svc, &fakeDocRepo{}, &fakeStorage{})
	adminGroup := r.Group("/api/v1/admin/kyc")
	adminGroup.Use(func(c *gin.Context) {
		c.Set("user_id", "reviewer-1")
		c.Set("role", role)
		c.Next()
	})
	kyc.RegisterAdminRoutes(adminGroup, h)
	return r
}

func TestHandler_ListPendingReviews_HappyPath(t *testing.T) {
	subs := []*kyc.Submission{
		{ID: "sub-1", UserID: "u1", Status: kyc.StatusUnderReview},
		{ID: "sub-2", UserID: "u2", Status: kyc.StatusUnderReview},
	}
	svc := &fakeReviewSvc{listSubs: subs, listTotal: 2}
	r := newAdminRouter(svc, "reviewer")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/kyc/submissions", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	total, ok := body["total"].(float64)
	if !ok || int(total) != 2 {
		t.Fatalf("expected total=2, got %v", body["total"])
	}
	items, ok := body["submissions"].([]interface{})
	if !ok || len(items) != 2 {
		t.Fatalf("expected 2 submissions, got %v", body["submissions"])
	}
	firstItem := items[0].(map[string]interface{})
	if firstItem["status"] != "under_review" {
		t.Errorf("expected status under_review, got %v", firstItem["status"])
	}
}

func TestHandler_ListPendingReviews_UserRoleForbidden(t *testing.T) {
	r := newAdminRouter(&fakeReviewSvc{}, "user")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/kyc/submissions", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_ListPendingReviews_EmptyResult(t *testing.T) {
	svc := &fakeReviewSvc{listSubs: nil, listTotal: 0}
	r := newAdminRouter(svc, "reviewer")

	req := httptest.NewRequest(http.MethodGet, "/api/v1/admin/kyc/submissions", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var body map[string]interface{}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	items, _ := body["submissions"].([]interface{})
	if len(items) != 0 {
		t.Fatalf("expected empty submissions array, got %v", items)
	}
}

func TestHandler_ReviewSubmission_Approve(t *testing.T) {
	svc := &fakeReviewSvc{}
	r := newAdminRouter(svc, "reviewer")

	body, _ := json.Marshal(map[string]string{"decision": "approved", "reviewer_note": "all good"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/sub-1/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if svc.capturedDecision != "approved" {
		t.Fatalf("expected decision=approved, got %s", svc.capturedDecision)
	}
	if svc.capturedNote != "all good" {
		t.Fatalf("expected reviewer_note='all good', got %s", svc.capturedNote)
	}
	if svc.capturedSubmissionID != "sub-1" {
		t.Fatalf("expected submission_id=sub-1, got %s", svc.capturedSubmissionID)
	}
}

func TestHandler_ReviewSubmission_Reject(t *testing.T) {
	svc := &fakeReviewSvc{}
	r := newAdminRouter(svc, "reviewer")

	body, _ := json.Marshal(map[string]string{"decision": "rejected", "reviewer_note": "missing docs"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/sub-2/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if svc.capturedDecision != "rejected" {
		t.Fatalf("expected decision=rejected, got %s", svc.capturedDecision)
	}
}

func TestHandler_ReviewSubmission_Conflict(t *testing.T) {
	svc := &fakeReviewSvc{reviewErr: kyc.ErrInvalidTransition}
	r := newAdminRouter(svc, "reviewer")

	body, _ := json.Marshal(map[string]string{"decision": "approved"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/sub-3/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_ReviewSubmission_UserRoleForbidden(t *testing.T) {
	r := newAdminRouter(&fakeReviewSvc{}, "user")

	body, _ := json.Marshal(map[string]string{"decision": "approved"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/sub-1/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_ReviewSubmission_BadRequest_MissingDecision(t *testing.T) {
	svc := &fakeReviewSvc{}
	r := newAdminRouter(svc, "reviewer")

	body, _ := json.Marshal(map[string]string{"reviewer_note": "no decision"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/sub-1/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandler_ReviewSubmission_NotFound(t *testing.T) {
	svc := &fakeReviewSvc{reviewErr: kyc.ErrSubmissionNotFound}
	r := newAdminRouter(svc, "reviewer")

	body, _ := json.Marshal(map[string]string{"decision": "approved"})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/admin/kyc/submissions/no-such/review", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d: %s", rec.Code, rec.Body.String())
	}
}
