package cache

import (
	"context"
	"fmt"
	"time"
)

type rateLimitStore interface {
	SetNX(ctx context.Context, key string, ttl time.Duration) (bool, error)
}

type RedisRateLimiter struct {
	store         rateLimitStore
	windowSeconds int
}

func NewRedisRateLimiter(store rateLimitStore, windowSeconds int) *RedisRateLimiter {
	return &RedisRateLimiter{store: store, windowSeconds: windowSeconds}
}

func (r *RedisRateLimiter) Allow(ctx context.Context, key string) (bool, error) {
	redisKey := fmt.Sprintf("ratelimit:submit:%s", key)
	ttl := time.Duration(r.windowSeconds) * time.Second
	allowed, err := r.store.SetNX(ctx, redisKey, ttl)
	if err != nil {
		return false, fmt.Errorf("RedisRateLimiter.Allow(%s): %w", key, err)
	}
	return allowed, nil
}
