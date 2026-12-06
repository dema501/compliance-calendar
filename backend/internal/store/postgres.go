package store

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"compliance-calendar/internal/compliance"
)

const (
	defaultDBMaxConns        = 20
	defaultDBMinConns        = 2
	defaultDBConnMaxLifetime = 30 * time.Minute
	defaultDBConnMaxIdleTime = 5 * time.Minute
	defaultDBStartupTimeout  = 10 * time.Second
	defaultDBQueryTimeout    = 3 * time.Second
)

const complianceSchemaDDL = `
CREATE SCHEMA IF NOT EXISTS compliance;

CREATE TABLE IF NOT EXISTS compliance.participants (
    participant_id TEXT PRIMARY KEY,
    device_id      TEXT,
    site           TEXT NOT NULL,
    enrolled_on    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS compliance.daily_records (
    participant_id TEXT NOT NULL REFERENCES compliance.participants (participant_id) ON DELETE CASCADE,
    record_date    TEXT NOT NULL,
    wear_hours     DOUBLE PRECISION NOT NULL CHECK (wear_hours >= 0 AND wear_hours <= 24),
    sync_count     INTEGER NOT NULL CHECK (sync_count >= 0),
    PRIMARY KEY (participant_id, record_date)
);
`

// PostgresStore persists and reads participant compliance data in the isolated
// PostgreSQL "compliance" schema using a bounded pgxpool connection pool.
type PostgresStore struct {
	pool         *pgxpool.Pool
	queryTimeout time.Duration
	logger       *slog.Logger
}

// Compile-time check that *PostgresStore implements Store.
var _ Store = (*PostgresStore)(nil)

// NewPostgresStore connects to PostgreSQL, ensures the isolated "compliance" schema and tables exist,
// and idempotently seeds initial data from seedDir (when non-empty).
func NewPostgresStore(ctx context.Context, databaseURL, seedDir string, logger *slog.Logger) (*PostgresStore, error) {
	if strings.TrimSpace(databaseURL) == "" {
		return nil, errors.New("database URL is required")
	}
	if logger == nil {
		logger = slog.Default()
	}

	poolCfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database URL: %w", err)
	}
	poolCfg.MaxConns = defaultDBMaxConns
	poolCfg.MinConns = defaultDBMinConns
	poolCfg.MaxConnLifetime = defaultDBConnMaxLifetime
	poolCfg.MaxConnIdleTime = defaultDBConnMaxIdleTime

	initCtx, cancel := context.WithTimeout(ctx, defaultDBStartupTimeout)
	defer cancel()

	pool, err := pgxpool.NewWithConfig(initCtx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("connect to postgres: %w", err)
	}
	if err := pool.Ping(initCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	ps := &PostgresStore{
		pool:         pool,
		queryTimeout: defaultDBQueryTimeout,
		logger:       logger,
	}

	if err := ps.ensureSchema(initCtx); err != nil {
		pool.Close()
		return nil, err
	}

	if strings.TrimSpace(seedDir) != "" {
		if err := ps.seedFromDir(initCtx, seedDir); err != nil {
			pool.Close()
			return nil, err
		}
	}

	logger.Info("[INFO] postgres compliance store initialized", slog.String("schema", "compliance"))
	return ps, nil
}

// Shutdown closes the underlying pgxpool connection pool.
// Implements samber/do's Shutdowner interface for graceful lifecycle cleanup.
func (s *PostgresStore) Shutdown() error {
	if s != nil && s.pool != nil {
		s.pool.Close()
	}
	return nil
}

func (s *PostgresStore) ensureSchema(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, complianceSchemaDDL); err != nil {
		return fmt.Errorf("ensure compliance schema: %w", err)
	}
	return nil
}

// seedFromDir idempotently loads seed/participants.json and seed/daily.json into the compliance schema.
func (s *PostgresStore) seedFromDir(ctx context.Context, seedDir string) error {
	seed, err := NewSeedStore(seedDir)
	if err != nil {
		return fmt.Errorf("load seed data for postgres: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin seed transaction: %w", err)
	}
	defer func() {
		_ = tx.Rollback(ctx)
	}()

	batch := &pgx.Batch{}
	for _, p := range seed.ListParticipants() {
		batch.Queue(
			`INSERT INTO compliance.participants (participant_id, device_id, site, enrolled_on)
			 VALUES ($1, $2, $3, $4)
			 ON CONFLICT (participant_id) DO NOTHING`,
			p.ParticipantID, p.DeviceID, p.Site, p.EnrolledOn,
		)
		for _, rec := range seed.GetDailyRecords(p.ParticipantID) {
			batch.Queue(
				`INSERT INTO compliance.daily_records (participant_id, record_date, wear_hours, sync_count)
				 VALUES ($1, $2, $3, $4)
				 ON CONFLICT (participant_id, record_date) DO NOTHING`,
				p.ParticipantID, rec.Date, rec.WearHours, rec.SyncCount,
			)
		}
	}

	br := tx.SendBatch(ctx, batch)
	if err := br.Close(); err != nil {
		return fmt.Errorf("execute seed batch: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit seed transaction: %w", err)
	}
	return nil
}

// GetParticipant returns a participant by ID from compliance.participants.
func (s *PostgresStore) GetParticipant(participantID string) (Participant, bool) {
	if s == nil || s.pool == nil || participantID == "" {
		return Participant{}, false
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.queryTimeout)
	defer cancel()

	var p Participant
	err := s.pool.QueryRow(
		ctx,
		`SELECT participant_id, device_id, site, enrolled_on
		 FROM compliance.participants
		 WHERE participant_id = $1`,
		participantID,
	).Scan(&p.ParticipantID, &p.DeviceID, &p.Site, &p.EnrolledOn)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			s.logger.Warn("postgres GetParticipant failed",
				slog.String("participantId", participantID),
				slog.String("error", err.Error()),
			)
		}
		return Participant{}, false
	}
	return p, true
}

// ListParticipants returns all participants ordered by participant_id from compliance.participants.
func (s *PostgresStore) ListParticipants() []Participant {
	if s == nil || s.pool == nil {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.queryTimeout)
	defer cancel()

	rows, err := s.pool.Query(
		ctx,
		`SELECT participant_id, device_id, site, enrolled_on
		 FROM compliance.participants
		 ORDER BY participant_id ASC`,
	)
	if err != nil {
		s.logger.Warn("postgres ListParticipants failed", slog.String("error", err.Error()))
		return nil
	}
	defer rows.Close()

	var out []Participant
	for rows.Next() {
		var p Participant
		if err := rows.Scan(&p.ParticipantID, &p.DeviceID, &p.Site, &p.EnrolledOn); err != nil {
			s.logger.Warn("postgres scan participant failed", slog.String("error", err.Error()))
			return nil
		}
		out = append(out, p)
	}
	return out
}

// GetDailyRecords returns the date-indexed daily records for participantID from compliance.daily_records.
func (s *PostgresStore) GetDailyRecords(participantID string) map[string]compliance.DailyRecord {
	if s == nil || s.pool == nil || participantID == "" {
		return nil
	}

	ctx, cancel := context.WithTimeout(context.Background(), s.queryTimeout)
	defer cancel()

	rows, err := s.pool.Query(
		ctx,
		`SELECT record_date, wear_hours, sync_count
		 FROM compliance.daily_records
		 WHERE participant_id = $1`,
		participantID,
	)
	if err != nil {
		s.logger.Warn("postgres GetDailyRecords failed",
			slog.String("participantId", participantID),
			slog.String("error", err.Error()),
		)
		return nil
	}
	defer rows.Close()

	out := make(map[string]compliance.DailyRecord)
	for rows.Next() {
		var rec compliance.DailyRecord
		if err := rows.Scan(&rec.Date, &rec.WearHours, &rec.SyncCount); err != nil {
			s.logger.Warn("postgres scan daily record failed", slog.String("error", err.Error()))
			return nil
		}
		out[rec.Date] = rec
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
