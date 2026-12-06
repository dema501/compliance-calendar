package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/golang-migrate/migrate/v4"
	pgx5 "github.com/golang-migrate/migrate/v4/database/pgx/v5"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"

	"compliance-calendar/migrations"
)

const complianceSchema = "compliance"

// RunMigrations applies and verifies all embedded SQL migrations from backend/migrations/
// inside the isolated "compliance" PostgreSQL schema (tracking state in compliance.schema_migrations).
// Fails fast if a migration fails or leaves the database in a dirty state.
func RunMigrations(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (uint, error) {
	if pool == nil {
		return 0, errors.New("postgres pool is required for migrations")
	}
	if logger == nil {
		logger = slog.Default()
	}

	if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+complianceSchema); err != nil {
		return 0, fmt.Errorf("create compliance schema: %w", err)
	}

	srcDriver, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return 0, fmt.Errorf("load embedded migrations: %w", err)
	}

	// stdlib.OpenDBFromPool wraps pool without closing the underlying pgxpool when sqlDB closes.
	sqlDB := stdlib.OpenDBFromPool(pool)
	dbDriver, err := pgx5.WithInstance(sqlDB, &pgx5.Config{
		SchemaName:      complianceSchema,
		MigrationsTable: "schema_migrations",
	})
	if err != nil {
		_ = srcDriver.Close()
		_ = sqlDB.Close()
		return 0, fmt.Errorf("init golang-migrate pgx/v5 driver: %w", err)
	}

	m, err := migrate.NewWithInstance("iofs", srcDriver, "pgx5", dbDriver)
	if err != nil {
		_ = srcDriver.Close()
		_ = sqlDB.Close()
		return 0, fmt.Errorf("create migrator: %w", err)
	}
	defer func() {
		_, _ = m.Close()
	}()

	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return 0, fmt.Errorf("apply compliance migrations: %w", err)
	}

	version, dirty, err := m.Version()
	if err != nil {
		return 0, fmt.Errorf("verify migration version: %w", err)
	}
	if dirty {
		return version, fmt.Errorf("compliance schema migration version %d is dirty; manual recovery required", version)
	}

	logger.Info("[INFO] database migrations verified",
		slog.String("schema", complianceSchema),
		slog.Uint64("version", uint64(version)),
	)
	return version, nil
}

// ValidateEmbeddedMigrations verifies that embedded SQL migrations load cleanly and returns the count.
func ValidateEmbeddedMigrations() (int, error) {
	src, err := iofs.New(migrations.FS, ".")
	if err != nil {
		return 0, err
	}
	defer func() { _ = src.Close() }()

	v, err := src.First()
	if err != nil {
		return 0, err
	}
	count := 1
	for {
		next, err := src.Next(v)
		if err != nil {
			break
		}
		v = next
		count++
	}
	return count, nil
}
