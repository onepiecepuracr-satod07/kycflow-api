package cache

import (
	"context"
	"errors"
)

var ErrRateLimited = errors.New("rate limit exceeded")

type RateLimiter interface {
	Allow(ctx context.Context, key string) (bool, error)
}

type Cache interface {
	GetSubmissionStatus(ctx context.Context, submissionID string) (string, bool, error)
	SetSubmissionStatus(ctx context.Context, submissionID string, status string) error
	InvalidateSubmissionStatus(ctx context.Context, submissionID string) error
}
