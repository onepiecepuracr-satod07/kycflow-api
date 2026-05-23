package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/middleware"
)

const testSecret = "test-secret"

func init() {
	gin.SetMode(gin.TestMode)
}

func buildTestRouter(role string) http.Handler {
	r := gin.New()
	protected := r.Group("/")
	protected.Use(middleware.AuthMiddleware(testSecret))
	protected.Use(middleware.RequireRole(role))
	protected.GET("/protected", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{
			"user_id": c.GetString("user_id"),
			"role":    c.GetString("role"),
		})
	})
	return r
}

func makeToken(t *testing.T, userID, role, secret string) string {
	t.Helper()
	claims := jwt.MapClaims{
		"user_id": userID,
		"role":    role,
		"exp":     time.Now().Add(time.Hour).Unix(),
	}
	tok, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
	if err != nil {
		t.Fatalf("makeToken: %v", err)
	}
	return tok
}

func TestAuthMiddleware(t *testing.T) {
	tests := []struct {
		name       string
		authHeader string
		routeRole  string
		tokenRole  string
		wantStatus int
		wantUserID string
		wantRole   string
	}{
		{
			name:       "missing authorization header returns 401",
			authHeader: "",
			routeRole:  "user",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "malformed bearer token returns 401",
			authHeader: "Bearer not.a.valid.token",
			routeRole:  "user",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name: "token signed with wrong secret returns 401",
			authHeader: "Bearer " + func() string {
				claims := jwt.MapClaims{"user_id": "u1", "role": "user", "exp": time.Now().Add(time.Hour).Unix()}
				tok, _ := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("wrong-secret"))
				return tok
			}(),
			routeRole:  "user",
			wantStatus: http.StatusUnauthorized,
		},
		{
			name:       "valid user token on user route passes",
			routeRole:  "user",
			tokenRole:  "user",
			wantStatus: http.StatusOK,
			wantUserID: "user-001",
			wantRole:   "user",
		},
		{
			name:       "reviewer token on user route returns 403",
			routeRole:  "user",
			tokenRole:  "reviewer",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "user token on reviewer route returns 403",
			routeRole:  "reviewer",
			tokenRole:  "user",
			wantStatus: http.StatusForbidden,
		},
		{
			name:       "valid reviewer token on reviewer route passes",
			routeRole:  "reviewer",
			tokenRole:  "reviewer",
			wantStatus: http.StatusOK,
			wantUserID: "reviewer-001",
			wantRole:   "reviewer",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			router := buildTestRouter(tt.routeRole)
			req := httptest.NewRequest(http.MethodGet, "/protected", nil)

			switch {
			case tt.authHeader != "":
				req.Header.Set("Authorization", tt.authHeader)
			case tt.wantUserID != "":
				req.Header.Set("Authorization", "Bearer "+makeToken(t, tt.wantUserID, tt.wantRole, testSecret))
			case tt.tokenRole != "":
				req.Header.Set("Authorization", "Bearer "+makeToken(t, "some-id", tt.tokenRole, testSecret))
			default:
				// no auth header — expects 401
			}

			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
		})
	}
}
