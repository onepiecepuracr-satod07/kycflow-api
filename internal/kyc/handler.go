package kyc

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

type Servicer interface {
	CreateSubmission(context.Context, CreateSubmissionRequest) (*Submission, error)
}

type Handler struct {
	svc Servicer
}

func NewHandler(svc Servicer) *Handler {
	return &Handler{svc: svc}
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

func RegisterRoutes(rg *gin.RouterGroup, h *Handler) {
	rg.POST("/submissions", h.CreateSubmission)
}
