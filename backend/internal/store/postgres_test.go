package store_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"compliance-calendar/internal/store"
	"compliance-calendar/migrations"
)

func TestValidateEmbeddedMigrations(t *testing.T) {
	t.Parallel()

	count, err := store.ValidateEmbeddedMigrations()
	require.NoError(t, err)
	assert.Equal(t, 2, count, "expected 000001_init_compliance_schema and 000002_seed_study_alpha migrations")

	schemaSQL, err := fs.ReadFile(migrations.FS, "000001_init_compliance_schema.up.sql")
	require.NoError(t, err)
	assert.Contains(t, string(schemaSQL), "CREATE OR REPLACE FUNCTION compliance.uuid_generate_v7()")
	assert.Contains(t, string(schemaSQL), "UUID PRIMARY KEY DEFAULT compliance.uuid_generate_v7()")

	upSQL, err := fs.ReadFile(migrations.FS, "000002_seed_study_alpha.up.sql")
	require.NoError(t, err)
	assert.Contains(t, string(upSQL), "'01a05a43-fc00-77f1-b990-79fd6c2c1c88', 'alpha', 'Study Alpha'")
	assert.Contains(t, string(upSQL), "'watch-x8.QX7M42RJ2KR', 'watch-x8'")
	assert.Contains(t, string(upSQL), "'A1001', '2026-09-20'")

	downSQL, err := fs.ReadFile(migrations.FS, "000002_seed_study_alpha.down.sql")
	require.NoError(t, err)
	assert.Contains(t, string(downSQL), "DELETE FROM compliance.devices")
	assert.Contains(t, string(downSQL), "DELETE FROM compliance.sites")
	assert.Contains(t, string(downSQL), "DELETE FROM compliance.studies")
}

func TestNewPostgresStore_RejectsEmptyOrInvalidURL(t *testing.T) {
	t.Parallel()

	_, err := store.NewPostgresStore(context.Background(), "", nil)
	require.Error(t, err)

	_, err = store.NewPostgresStore(context.Background(), "://not-a-url", nil)
	require.Error(t, err)
}

func TestPostgresStore_IntegrationWithSeedData(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run live PostgreSQL compliance schema integration test")
	}

	ps, err := store.NewPostgresStore(context.Background(), dbURL, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ps.Shutdown() })

	all := ps.ListParticipants("alpha")
	assert.Len(t, all, 14)
	assert.Empty(t, ps.ListParticipants("beta"))

	p, ok := ps.GetParticipant("alpha", "A1001")
	require.True(t, ok)
	assert.Equal(t, "Site 1", p.Site)

	_, ok = ps.GetParticipant("beta", "A1001")
	assert.False(t, ok)

	records := ps.GetDailyRecords("alpha", "A1001")
	assert.NotEmpty(t, records)
	assert.Equal(t, 18.0, records["2026-09-28"].WearHours)
}

func TestSeedStore_StudyScoping(t *testing.T) {
	t.Parallel()

	ss, err := store.NewSeedStore(filepath.Join("..", "..", "..", "seed"))
	require.NoError(t, err)

	assert.NotEmpty(t, ss.ListParticipants("alpha"))
	assert.Empty(t, ss.ListParticipants("beta"))

	p, ok := ss.GetParticipant("alpha", "A1001")
	require.True(t, ok)
	assert.Equal(t, "Site 1", p.Site)

	_, ok = ss.GetParticipant("beta", "A1001")
	assert.False(t, ok)

	assert.NotEmpty(t, ss.GetDailyRecords("alpha", "A1001"))
	assert.Empty(t, ss.GetDailyRecords("beta", "A1001"))
}
