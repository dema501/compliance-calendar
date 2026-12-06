package auth_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"

	"compliance-calendar/internal/auth"
)

func TestPrincipalContext(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	_, ok := auth.FromContext(ctx)
	assert.False(t, ok)

	want := auth.Principal{Subject: "user:alice", Role: "coordinator"}
	ctx = auth.WithPrincipal(ctx, want)

	got, ok := auth.FromContext(ctx)
	assert.True(t, ok)
	assert.Equal(t, want, got)
}

func TestAllowAllAndDenyAll(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	p := auth.Principal{Subject: "user:alice", Role: "coordinator"}
	res := auth.ParticipantResource{StudyID: "alpha", ParticipantID: "A1001", Site: "Site 1"}

	assert.True(t, auth.AllowAll{}.CanViewStudy(ctx, p, "alpha"))
	assert.True(t, auth.AllowAll{}.CanViewParticipant(ctx, p, res))

	assert.False(t, auth.DenyAll{}.CanViewStudy(ctx, p, "alpha"))
	assert.False(t, auth.DenyAll{}.CanViewParticipant(ctx, p, res))
}
