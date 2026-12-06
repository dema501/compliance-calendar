package store_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"compliance-calendar/internal/store"
)

func TestValidateEmbeddedMigrations(t *testing.T) {
	t.Parallel()

	require.NoError(t, store.ValidateEmbeddedMigrations())
}

func TestNewPostgresStore_RejectsEmptyOrInvalidURL(t *testing.T) {
	t.Parallel()

	_, err := store.NewPostgresStore(context.Background(), "", "", nil)
	require.Error(t, err)

	_, err = store.NewPostgresStore(context.Background(), "://not-a-url", "", nil)
	require.Error(t, err)
}

func TestPostgresStore_IntegrationWithSeedData(t *testing.T) {
	dbURL := os.Getenv("TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("set TEST_DATABASE_URL to run live PostgreSQL compliance schema integration test")
	}

	ps, err := store.NewPostgresStore(context.Background(), dbURL, "../../../seed", nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = ps.Shutdown() })

	all := ps.ListParticipants()
	assert.Len(t, all, 14)

	p, ok := ps.GetParticipant("A1001")
	require.True(t, ok)
	assert.Equal(t, "Site 1", p.Site)

	records := ps.GetDailyRecords("A1001")
	assert.NotEmpty(t, records)
	assert.Equal(t, 18.0, records["2026-09-28"].WearHours)
}
