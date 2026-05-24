package main

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/contrib/instrumentation/github.com/gin-gonic/gin/otelgin"

	"github.com/onepiecepuracr-satod07/kycflow-api/internal/cache"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/db"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/kyc"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/messaging"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/middleware"
	"github.com/onepiecepuracr-satod07/kycflow-api/internal/observability"
)

func buildRouter(jwtSecret string, metricsHandler http.Handler, metrics *observability.Metrics, kycHandler *kyc.Handler, submitLimiter cache.RateLimiter) http.Handler {
	r := gin.New()
	r.Use(gin.Recovery())
	r.Use(otelgin.Middleware("kycflow-api"))

	r.GET("/health", func(c *gin.Context) {
		metrics.QueueDepth.WithLabelValues("kyc_submitted").Set(0)
		c.JSON(http.StatusOK, gin.H{"status": "ok"})
	})

	r.GET("/metrics", gin.WrapH(metricsHandler))

	kycGroup := r.Group("/api/v1/kyc")
	kycGroup.Use(middleware.AuthMiddleware(jwtSecret))
	kycGroup.Use(middleware.RequireRole("user"))
	kycGroup.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "kyc ok"})
	})
	if kycHandler != nil {
		kyc.RegisterRoutes(kycGroup, kycHandler, submitLimiter)
	}

	admin := r.Group("/api/v1/admin")
	admin.Use(middleware.AuthMiddleware(jwtSecret))
	admin.Use(middleware.RequireRole("reviewer"))
	admin.GET("/ping", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "admin ok"})
	})
	adminKYC := admin.Group("/kyc")
	if kycHandler != nil {
		kyc.RegisterAdminRoutes(adminKYC, kycHandler)
	}

	return r
}

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	logger := observability.NewLogger()

	if endpoint := os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"); endpoint != "" {
		shutdown, err := observability.InitTracer(ctx, "kycflow-api", endpoint)
		if err != nil {
			logger.ErrorContext(ctx, "tracer init failed", "error", err)
			os.Exit(1)
		}
		defer func() {
			shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer shutdownCancel()
			if err := shutdown(shutdownCtx); err != nil {
				logger.ErrorContext(shutdownCtx, "tracer shutdown failed", "error", err)
			}
		}()
	}

	reg := prometheus.NewRegistry()
	metrics := observability.NewMetrics(reg)
	metricsHandler := promhttp.HandlerFor(reg, promhttp.HandlerOpts{})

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

	jwtSecret := mustEnv("JWT_SECRET")

	gcsBucket := mustEnv("GCS_BUCKET_NAME")
	gcsStorage, err := kyc.NewGCSStorage(ctx, gcsBucket)
	if err != nil {
		logger.ErrorContext(ctx, "gcs storage init failed", "error", err)
		os.Exit(1)
	}
	defer func() {
		if err := gcsStorage.Close(); err != nil {
			logger.ErrorContext(ctx, "gcs storage close failed", "error", err)
		}
	}()

	cacheTTL := 5 * time.Minute
	if v := os.Getenv("CACHE_TTL"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			logger.ErrorContext(ctx, "invalid CACHE_TTL", "value", v, "error", err)
			os.Exit(1)
		}
		cacheTTL = d
	}

	redisStore := cache.NewRedisStore(redisClient)
	submitLimiter := cache.NewRedisRateLimiter(redisStore, 60)

	publisher := messaging.NewAMQPPublisher(amqpConn, "kyc_events")

	kycRepo := kyc.NewRepository(pool)
	kycCache := kyc.NewRedisCache(redisClient, cacheTTL)
	kycSvc := kyc.NewService(kycRepo, kycCache, kyc.NoopSigner{}, publisher)
	kycHandler := kyc.NewHandler(kycSvc, kycRepo, gcsStorage)

	srv := &http.Server{
		Addr:         ":8080",
		Handler:      buildRouter(jwtSecret, metricsHandler, metrics, kycHandler, submitLimiter),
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
