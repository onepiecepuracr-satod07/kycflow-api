package kyc

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/cache"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/middleware"
)

type Servicer interface {
	CreateSubmission(context.Context, CreateSubmissionRequest) (*Submission, error)
	GetSubmission(ctx context.Context, submissionID, callerUserID string) (*SubmissionDetail, error)
	FinalizeSubmission(ctx context.Context, submissionID, userID string) error
	ListPendingReviews(ctx context.Context, page, pageSize int) ([]*Submission, int, error)
	ReviewSubmission(ctx context.Context, submissionID, decision, reviewerNote string) error
}

type DocumentRepositoryWriter interface {
	GetByID(ctx context.Context, id string) (*Submission, error)
	SaveDocument(ctx context.Context, doc *Document) error
}

type Handler struct {
	svc     Servicer
	docRepo DocumentRepositoryWriter
	storage DocumentStorage
}

func NewHandler(svc Servicer, docRepo DocumentRepositoryWriter, storage DocumentStorage) *Handler {
	return &Handler{svc: svc, docRepo: docRepo, storage: storage}
}

type createSubmissionInput struct {
	FirstName   string `json:"first_name"   binding:"required"`
	LastName    string `json:"last_name"    binding:"required"`
	DateOfBirth string `json:"date_of_birth" binding:"required"`
	Nationality string `json:"nationality"  binding:"required"`
}

type submissionResponse struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	DateOfBirth string `json:"date_of_birth"`
	Nationality string `json:"nationality"`
	Status      string `json:"status"`
	SubmittedAt string `json:"submitted_at"`
}

func (h *Handler) CreateSubmission(c *gin.Context) {
	var input createSubmissionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	userID := c.GetString("user_id")
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user_id"})
		return
	}

	req := CreateSubmissionRequest{
		UserID:      userID,
		FirstName:   input.FirstName,
		LastName:    input.LastName,
		DateOfBirth: input.DateOfBirth,
		Nationality: input.Nationality,
	}

	sub, err := h.svc.CreateSubmission(c.Request.Context(), req)
	if err != nil {
		switch {
		case errors.Is(err, ErrSubmissionAlreadyExists):
			c.JSON(http.StatusConflict, gin.H{"error": "submission already exists"})
		case errors.Is(err, ErrInvalidDateOfBirth):
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}

	c.JSON(http.StatusCreated, submissionResponse{
		ID:          sub.ID,
		UserID:      sub.UserID,
		FirstName:   sub.FirstName,
		LastName:    sub.LastName,
		DateOfBirth: sub.DateOfBirth,
		Nationality: sub.Nationality,
		Status:      string(sub.Status),
		SubmittedAt: sub.SubmittedAt.Format(time.RFC3339),
	})
}

type uploadDocumentResponse struct {
	ID           string `json:"id"`
	SubmissionID string `json:"submission_id"`
	DocumentType string `json:"document_type"`
	StorageURL   string `json:"storage_url"`
	UploadedAt   string `json:"uploaded_at"`
}

func (h *Handler) UploadDocument(c *gin.Context) {
	submissionID := c.Param("id")

	if _, err := h.docRepo.GetByID(c.Request.Context(), submissionID); err != nil {
		switch {
		case errors.Is(err, ErrSubmissionNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}

	docTypeRaw := c.PostForm("document_type")
	docType, err := ParseDocumentType(docTypeRaw)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "file is required"})
		return
	}

	f, err := fileHeader.Open()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}
	defer f.Close()

	objectPath, err := h.storage.Upload(
		c.Request.Context(),
		submissionID,
		string(docType),
		f,
		fileHeader.Filename,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	now := time.Now().UTC()
	doc := &Document{
		ID:           uuid.New().String(),
		SubmissionID: submissionID,
		DocumentType: docType,
		StorageURL:   objectPath,
		UploadedAt:   now,
	}

	if err := h.docRepo.SaveDocument(c.Request.Context(), doc); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	c.JSON(http.StatusCreated, uploadDocumentResponse{
		ID:           doc.ID,
		SubmissionID: doc.SubmissionID,
		DocumentType: string(doc.DocumentType),
		StorageURL:   doc.StorageURL,
		UploadedAt:   doc.UploadedAt.Format(time.RFC3339),
	})
}

type documentResponse struct {
	DocumentID   string `json:"document_id"`
	DocumentType string `json:"document_type"`
	StorageURL   string `json:"storage_url"`
	UploadedAt   string `json:"uploaded_at"`
}

type getSubmissionResponse struct {
	SubmissionID string             `json:"submission_id"`
	UserID       string             `json:"user_id"`
	Status       string             `json:"status"`
	FirstName    string             `json:"first_name"`
	LastName     string             `json:"last_name"`
	DateOfBirth  string             `json:"date_of_birth"`
	Nationality  string             `json:"nationality"`
	SubmittedAt  string             `json:"submitted_at"`
	Documents    []documentResponse `json:"documents"`
}

func (h *Handler) GetSubmission(c *gin.Context) {
	submissionID := c.Param("id")
	callerUserID := c.GetString("user_id")
	if callerUserID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user_id"})
		return
	}

	detail, err := h.svc.GetSubmission(c.Request.Context(), submissionID, callerUserID)
	if err != nil {
		switch {
		case errors.Is(err, ErrSubmissionNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}

	sub := detail.Submission
	docs := make([]documentResponse, 0, len(detail.Documents))
	for _, d := range detail.Documents {
		docs = append(docs, documentResponse{
			DocumentID:   d.ID,
			DocumentType: d.DocumentType,
			StorageURL:   d.SignedURL,
			UploadedAt:   d.UploadedAt.Format(time.RFC3339),
		})
	}

	c.JSON(http.StatusOK, getSubmissionResponse{
		SubmissionID: sub.ID,
		UserID:       sub.UserID,
		Status:       string(sub.Status),
		FirstName:    sub.FirstName,
		LastName:     sub.LastName,
		DateOfBirth:  sub.DateOfBirth,
		Nationality:  sub.Nationality,
		SubmittedAt:  sub.SubmittedAt.Format(time.RFC3339),
		Documents:    docs,
	})
}

func (h *Handler) FinalizeSubmission(c *gin.Context) {
	submissionID := c.Param("id")
	userID := c.GetString("user_id")
	if userID == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "missing user_id"})
		return
	}
	if err := h.svc.FinalizeSubmission(c.Request.Context(), submissionID, userID); err != nil {
		switch {
		case errors.Is(err, ErrSubmissionNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		case errors.Is(err, ErrForbidden):
			c.JSON(http.StatusForbidden, gin.H{"error": "forbidden"})
		case errors.Is(err, ErrMissingRequiredDocuments):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
		case errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusConflict, gin.H{"error": "submission is not in pending status"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "under_review"})
}

func RegisterRoutes(rg *gin.RouterGroup, h *Handler, limiter cache.RateLimiter) {
	rg.POST("/submissions", h.CreateSubmission)
	rg.POST("/submissions/:id/documents", h.UploadDocument)
	rg.GET("/submissions/:id", h.GetSubmission)
	rg.POST("/submissions/:id/submit", cache.RateLimitMiddleware(limiter), h.FinalizeSubmission)
}

type listPendingReviewsResponse struct {
	Submissions []submissionListItem `json:"submissions"`
	Total       int                  `json:"total"`
	Page        int                  `json:"page"`
	PageSize    int                  `json:"page_size"`
}

type submissionListItem struct {
	ID          string `json:"id"`
	UserID      string `json:"user_id"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	DateOfBirth string `json:"date_of_birth"`
	Nationality string `json:"nationality"`
	Status      string `json:"status"`
	SubmittedAt string `json:"submitted_at"`
}

func (h *Handler) ListPendingReviews(c *gin.Context) {
	page := 1
	pageSize := 20

	if p := c.Query("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil && v > 0 {
			page = v
		}
	}
	if ps := c.Query("page_size"); ps != "" {
		if v, err := strconv.Atoi(ps); err == nil && v > 0 {
			pageSize = v
		}
	}
	if pageSize > 100 {
		pageSize = 100
	}

	subs, total, err := h.svc.ListPendingReviews(c.Request.Context(), page, pageSize)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		return
	}

	items := make([]submissionListItem, 0, len(subs))
	for _, s := range subs {
		items = append(items, submissionListItem{
			ID:          s.ID,
			UserID:      s.UserID,
			FirstName:   s.FirstName,
			LastName:    s.LastName,
			DateOfBirth: s.DateOfBirth,
			Nationality: s.Nationality,
			Status:      string(s.Status),
			SubmittedAt: s.SubmittedAt.Format(time.RFC3339),
		})
	}

	c.JSON(http.StatusOK, listPendingReviewsResponse{
		Submissions: items,
		Total:       total,
		Page:        page,
		PageSize:    pageSize,
	})
}

type reviewSubmissionInput struct {
	Decision     string `json:"decision"      binding:"required"`
	ReviewerNote string `json:"reviewer_note"`
}

func (h *Handler) ReviewSubmission(c *gin.Context) {
	submissionID := c.Param("id")

	var input reviewSubmissionInput
	if err := c.ShouldBindJSON(&input); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if err := h.svc.ReviewSubmission(c.Request.Context(), submissionID, input.Decision, input.ReviewerNote); err != nil {
		switch {
		case errors.Is(err, ErrSubmissionNotFound):
			c.JSON(http.StatusNotFound, gin.H{"error": "submission not found"})
		case errors.Is(err, ErrInvalidTransition):
			c.JSON(http.StatusConflict, gin.H{"error": "submission is not under review"})
		default:
			c.JSON(http.StatusInternalServerError, gin.H{"error": "internal error"})
		}
		return
	}

	c.JSON(http.StatusOK, gin.H{"status": input.Decision})
}

func RegisterAdminRoutes(rg *gin.RouterGroup, h *Handler) {
	rg.Use(middleware.RequireRole("reviewer"))
	rg.GET("/submissions", h.ListPendingReviews)
	rg.PATCH("/submissions/:id/review", h.ReviewSubmission)
}
