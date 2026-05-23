package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/db"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/messaging"
)

func buildRouter() http.Handler {
	r := gin.New()
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	return r
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	pgDSN := mustEnv("DATABASE_URL")
	pool, err := db.ConnectPostgres(ctx, pgDSN)
	if err != nil {
		logger.ErrorContext(ctx, "postgres connection failed", "error", err)
		os.Exit(1)
	}
	defer pool.Close()

	if err := db.RunMigrations(ctx, pool); err != nil {
		logger.ErrorContext(ctx, "migration failed", "error", err)
		os.Exit(1)
	}

	redisAddr := mustEnv("REDIS_ADDR")
	redisPassword := os.Getenv("REDIS_PASSWORD")
	redisClient, err := db.ConnectRedis(ctx, redisAddr, redisPassword, 0)
	if err != nil {
		logger.ErrorContext(ctx, "redis connection failed", "error", err)
		os.Exit(1)
	}
	defer redisClient.Close()

	amqpURL := mustEnv("RABBITMQ_URL")
	amqpConn, err := messaging.ConnectRabbitMQ(amqpURL)
	if err != nil {
		logger.ErrorContext(ctx, "rabbitmq connection failed", "error", err)
		os.Exit(1)
	}
	defer amqpConn.Close()

	srv := &http.Server{
		Addr:         ":8080",
		Handler:      buildRouter(),
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 10 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		logger.InfoContext(ctx, "server starting", "addr", srv.Addr)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			logger.ErrorContext(ctx, "server error", "error", err)
			cancel()
		}
	}()

	<-ctx.Done()
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer shutdownCancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.ErrorContext(shutdownCtx, "graceful shutdown failed", "error", err)
	}
	logger.InfoContext(shutdownCtx, "server stopped")
}

func mustEnv(key string) string {
	v := os.Getenv(key)
	if v == "" {
		fmt.Fprintf(os.Stderr, "required env var %s is not set\n", key)
		os.Exit(1)
	}
	return v
}
