package cache_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/cache"
)

func init() {
	gin.SetMode(gin.TestMode)
}

// fakeRedis is an in-memory stand-in for Redis used by both implementations.
type fakeRedis struct {
	mu      sync.Mutex
	entries map[string]fakeEntry
	err     error // when non-nil, all ops return this error
}

type fakeEntry struct {
	value   string
	setOnce bool
	exp     time.Time
}

func newFakeRedis() *fakeRedis {
	return &fakeRedis{entries: make(map[string]fakeEntry)}
}

func newErrorRedis(err error) *fakeRedis {
	return &fakeRedis{entries: make(map[string]fakeEntry), err: err}
}

func (f *fakeRedis) SetNX(_ context.Context, key string, ttl time.Duration) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return false, f.err
	}
	if e, ok := f.entries[key]; ok && time.Now().Before(e.exp) {
		return false, nil
	}
	f.entries[key] = fakeEntry{value: "1", setOnce: true, exp: time.Now().Add(ttl)}
	return true, nil
}

func (f *fakeRedis) Get(_ context.Context, key string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return "", false, f.err
	}
	e, ok := f.entries[key]
	if !ok || time.Now().After(e.exp) {
		return "", false, nil
	}
	return e.value, true, nil
}

func (f *fakeRedis) Set(_ context.Context, key, value string, ttl time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.entries[key] = fakeEntry{value: value, exp: time.Now().Add(ttl)}
	return nil
}

func (f *fakeRedis) Del(_ context.Context, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	delete(f.entries, key)
	return nil
}

// --- RateLimiter tests ---

func TestRedisRateLimiter_FirstCallAllowed(t *testing.T) {
	r := newFakeRedis()
	limiter := cache.NewRedisRateLimiter(r, 60)

	allowed, err := limiter.Allow(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !allowed {
		t.Fatal("first call must be allowed")
	}
}

func TestRedisRateLimiter_SecondCallWithinWindowDenied(t *testing.T) {
	r := newFakeRedis()
	limiter := cache.NewRedisRateLimiter(r, 60)

	if _, err := limiter.Allow(context.Background(), "user-1"); err != nil {
		t.Fatalf("unexpected error on first call: %v", err)
	}

	allowed, err := limiter.Allow(context.Background(), "user-1")
	if err != nil {
		t.Fatalf("unexpected error on second call: %v", err)
	}
	if allowed {
		t.Fatal("second call within window must be denied")
	}
}

func TestRedisRateLimiter_DifferentKeysAreIndependent(t *testing.T) {
	r := newFakeRedis()
	limiter := cache.NewRedisRateLimiter(r, 60)

	allowed1, _ := limiter.Allow(context.Background(), "user-1")
	allowed2, _ := limiter.Allow(context.Background(), "user-2")

	if !allowed1 || !allowed2 {
		t.Fatalf("different keys must be independent: user1=%v user2=%v", allowed1, allowed2)
	}
}

func TestRedisRateLimiter_StoreErrorPropagates(t *testing.T) {
	storeErr := errors.New("redis unavailable")
	r := newErrorRedis(storeErr)
	limiter := cache.NewRedisRateLimiter(r, 60)

	_, err := limiter.Allow(context.Background(), "user-1")
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected store error to propagate, got: %v", err)
	}
}

// --- StatusCache tests ---

func TestRedisStatusCache_MissOnEmpty(t *testing.T) {
	r := newFakeRedis()
	sc := cache.NewRedisStatusCache(r, 300)

	status, hit, err := sc.GetSubmissionStatus(context.Background(), "sub-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hit {
		t.Fatal("expected cache miss, got hit")
	}
	if status != "" {
		t.Fatalf("expected empty status on miss, got %q", status)
	}
}

func TestRedisStatusCache_HitAfterSet(t *testing.T) {
	r := newFakeRedis()
	sc := cache.NewRedisStatusCache(r, 300)

	if err := sc.SetSubmissionStatus(context.Background(), "sub-1", "pending"); err != nil {
		t.Fatalf("set error: %v", err)
	}

	status, hit, err := sc.GetSubmissionStatus(context.Background(), "sub-1")
	if err != nil {
		t.Fatalf("get error: %v", err)
	}
	if !hit {
		t.Fatal("expected cache hit after set")
	}
	if status != "pending" {
		t.Fatalf("expected 'pending', got %q", status)
	}
}

func TestRedisStatusCache_MissAfterInvalidate(t *testing.T) {
	r := newFakeRedis()
	sc := cache.NewRedisStatusCache(r, 300)

	_ = sc.SetSubmissionStatus(context.Background(), "sub-1", "pending")
	if err := sc.InvalidateSubmissionStatus(context.Background(), "sub-1"); err != nil {
		t.Fatalf("invalidate error: %v", err)
	}

	_, hit, err := sc.GetSubmissionStatus(context.Background(), "sub-1")
	if err != nil {
		t.Fatalf("get after invalidate error: %v", err)
	}
	if hit {
		t.Fatal("expected cache miss after invalidate")
	}
}

func TestRedisStatusCache_OverwriteUpdatesValue(t *testing.T) {
	r := newFakeRedis()
	sc := cache.NewRedisStatusCache(r, 300)

	_ = sc.SetSubmissionStatus(context.Background(), "sub-1", "pending")
	_ = sc.SetSubmissionStatus(context.Background(), "sub-1", "approved")

	status, hit, err := sc.GetSubmissionStatus(context.Background(), "sub-1")
	if err != nil || !hit || status != "approved" {
		t.Fatalf("expected approved hit, got hit=%v status=%q err=%v", hit, status, err)
	}
}

func TestRedisStatusCache_GetErrorPropagates(t *testing.T) {
	storeErr := errors.New("redis unavailable")
	r := newErrorRedis(storeErr)
	sc := cache.NewRedisStatusCache(r, 300)

	_, _, err := sc.GetSubmissionStatus(context.Background(), "sub-1")
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected store error to propagate, got: %v", err)
	}
}

func TestRedisStatusCache_SetErrorPropagates(t *testing.T) {
	storeErr := errors.New("redis unavailable")
	r := newErrorRedis(storeErr)
	sc := cache.NewRedisStatusCache(r, 300)

	err := sc.SetSubmissionStatus(context.Background(), "sub-1", "pending")
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected store error to propagate, got: %v", err)
	}
}

func TestRedisStatusCache_DelErrorPropagates(t *testing.T) {
	storeErr := errors.New("redis unavailable")
	r := newErrorRedis(storeErr)
	sc := cache.NewRedisStatusCache(r, 300)

	err := sc.InvalidateSubmissionStatus(context.Background(), "sub-1")
	if !errors.Is(err, storeErr) {
		t.Fatalf("expected store error to propagate, got: %v", err)
	}
}

// --- Middleware tests ---

func buildMiddlewareRouter(limiter cache.RateLimiter) http.Handler {
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set("user_id", "user-1")
		c.Next()
	})
	r.POST("/submit", cache.RateLimitMiddleware(limiter), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
	return r
}

type alwaysAllow struct{}

func (alwaysAllow) Allow(_ context.Context, _ string) (bool, error) { return true, nil }

type alwaysDeny struct{}

func (alwaysDeny) Allow(_ context.Context, _ string) (bool, error) { return false, nil }

type errorLimiter struct{}

func (errorLimiter) Allow(_ context.Context, _ string) (bool, error) {
	return false, errors.New("redis down")
}

func TestRateLimitMiddleware_AllowedPassesThrough(t *testing.T) {
	router := buildMiddlewareRouter(alwaysAllow{})
	req := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
}

func TestRateLimitMiddleware_DeniedReturns429(t *testing.T) {
	router := buildMiddlewareRouter(alwaysDeny{})
	req := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d", rec.Code)
	}
}

func TestRateLimitMiddleware_LimiterErrorReturns500(t *testing.T) {
	router := buildMiddlewareRouter(errorLimiter{})
	req := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
}

func TestRateLimitMiddleware_MissingUserIDReturns401(t *testing.T) {
	r := gin.New()
	r.POST("/submit", cache.RateLimitMiddleware(alwaysAllow{}), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	req := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for missing user_id, got %d", rec.Code)
	}
}

func TestRateLimitMiddleware_UsesUserIDFromContext(t *testing.T) {
	r := newFakeRedis()
	limiter := cache.NewRedisRateLimiter(r, 60)

	router := gin.New()
	router.Use(func(c *gin.Context) {
		c.Set("user_id", "user-42")
		c.Next()
	})
	router.POST("/submit", cache.RateLimitMiddleware(limiter), func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})

	req1 := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, req1)
	if rec1.Code != http.StatusOK {
		t.Fatalf("first call: expected 200, got %d", rec1.Code)
	}

	req2 := httptest.NewRequest(http.MethodPost, "/submit", nil)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusTooManyRequests {
		t.Fatalf("second call: expected 429, got %d", rec2.Code)
	}
}
