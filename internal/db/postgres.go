package db

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/onepiecepuracr-satod07/kycflow-api/migrations"
)

func ConnectPostgres(ctx context.Context, dsn string) (*pgxpool.Pool, error) {
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		return nil, fmt.Errorf("db.ConnectPostgres: parse config: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("db.ConnectPostgres: ping: %w", err)
	}
	return pool, nil
}

func RunMigrations(ctx context.Context, pool *pgxpool.Pool) error {
	sql, err := migrations.FS.ReadFile("001_init.sql")
	if err != nil {
		return fmt.Errorf("db.RunMigrations: read 001_init.sql: %w", err)
	}

	_, err = pool.Exec(ctx, string(sql))
	if err != nil {
		return fmt.Errorf("db.RunMigrations: exec 001_init.sql: %w", err)
	}
	return nil
}
