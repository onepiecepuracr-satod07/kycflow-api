package cache

import (
	"context"
	"fmt"
	"time"
)

type statusCacheStore interface {
	Get(ctx context.Context, key string) (string, bool, error)
	Set(ctx context.Context, key, value string, ttl time.Duration) error
	Del(ctx context.Context, key string) error
}

type RedisStatusCache struct {
	store      statusCacheStore
	ttlSeconds int
}

func NewRedisStatusCache(store statusCacheStore, ttlSeconds int) *RedisStatusCache {
	return &RedisStatusCache{store: store, ttlSeconds: ttlSeconds}
}

func (c *RedisStatusCache) GetSubmissionStatus(ctx context.Context, submissionID string) (string, bool, error) {
	val, ok, err := c.store.Get(ctx, c.key(submissionID))
	if err != nil {
		return "", false, fmt.Errorf("RedisStatusCache.GetSubmissionStatus(%s): %w", submissionID, err)
	}
	return val, ok, nil
}

func (c *RedisStatusCache) SetSubmissionStatus(ctx context.Context, submissionID string, status string) error {
	ttl := time.Duration(c.ttlSeconds) * time.Second
	if err := c.store.Set(ctx, c.key(submissionID), status, ttl); err != nil {
		return fmt.Errorf("RedisStatusCache.SetSubmissionStatus(%s): %w", submissionID, err)
	}
	return nil
}

func (c *RedisStatusCache) InvalidateSubmissionStatus(ctx context.Context, submissionID string) error {
	if err := c.store.Del(ctx, c.key(submissionID)); err != nil {
		return fmt.Errorf("RedisStatusCache.InvalidateSubmissionStatus(%s): %w", submissionID, err)
	}
	return nil
}

func (c *RedisStatusCache) key(submissionID string) string {
	return fmt.Sprintf("submission:status:%s", submissionID)
}
