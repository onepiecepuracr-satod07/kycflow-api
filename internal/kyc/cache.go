package kyc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

var ErrCacheMiss = errors.New("cache miss")

type redisCache struct {
	client *redis.Client
	ttl    time.Duration
}

func NewRedisCache(client *redis.Client, ttl time.Duration) Cache {
	return &redisCache{client: client, ttl: ttl}
}

func submissionStatusKey(submissionID string) string {
	return "submission:status:" + submissionID
}

func (c *redisCache) GetSubmissionStatus(ctx context.Context, submissionID string) (SubmissionStatus, error) {
	val, err := c.client.Get(ctx, submissionStatusKey(submissionID)).Result()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return "", ErrCacheMiss
		}
		return "", fmt.Errorf("redisCache.GetSubmissionStatus: %w", err)
	}
	return SubmissionStatus(val), nil
}

func (c *redisCache) SetSubmissionStatus(ctx context.Context, submissionID string, status SubmissionStatus) error {
	if err := c.client.Set(ctx, submissionStatusKey(submissionID), string(status), c.ttl).Err(); err != nil {
		return fmt.Errorf("redisCache.SetSubmissionStatus: %w", err)
	}
	return nil
}

func (c *redisCache) InvalidateSubmissionStatus(ctx context.Context, submissionID string) error {
	if err := c.client.Del(ctx, submissionStatusKey(submissionID)).Err(); err != nil {
		return fmt.Errorf("redisCache.InvalidateSubmissionStatus: %w", err)
	}
	return nil
}
