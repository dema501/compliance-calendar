package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/api"
	"compliance-calendar/internal/auth"
	"compliance-calendar/internal/server"
	"compliance-calendar/internal/store"
)

type stubAuthenticator struct {
	principal auth.Principal
	err       error
}

func (s stubAuthenticator) Authenticate(context.Context, *http.Request) (auth.Principal, error) {
	return s.principal, s.err
}

type siteScopedAuthorizer struct {
	allowedStudy string
	allowedSite  string
}

func (a siteScopedAuthorizer) CanViewStudy(_ context.Context, p auth.Principal, studyID string) bool {
	return p.Subject != "" && studyID == a.allowedStudy
}

func (a siteScopedAuthorizer) CanViewParticipant(ctx context.Context, p auth.Principal, res auth.ParticipantResource) bool {
	return a.CanViewStudy(ctx, p, res.StudyID) && res.Site == a.allowedSite
}

func TestAuthMiddleware_RejectsUnauthenticatedWith401(t *testing.T) {
	t.Parallel()

	seedStore, err := store.NewSeedStore("../../../seed")
	require.NoError(t, err)

	h := api.NewRestHandler(
		seedStore,
		"2026-10-21",
		nil,
		api.WithAuthenticator(stubAuthenticator{err: auth.ErrUnauthenticated}),
		api.WithAuthorizer(auth.DenyAll{}),
	)
	router := h.Routes()

	req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1001/calendar?month=2026-10", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusUnauthorized, rec.Code)

	var errResp api.ErrorResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &errResp))
	assert.Equal(t, api.ErrCodeUnauthorized, errResp.Code)
	assert.NotEmpty(t, errResp.Error)
}

func TestAuthorizer_BOLA404MaskingAndSiteFiltering(t *testing.T) {
	t.Parallel()

	seedStore, err := store.NewSeedStore("../../../seed")
	require.NoError(t, err)

	h := api.NewRestHandler(
		seedStore,
		"2026-10-21",
		nil,
		api.WithAuthenticator(stubAuthenticator{
			principal: auth.Principal{Subject: "user:alice", Role: "coordinator"},
		}),
		api.WithAuthorizer(siteScopedAuthorizer{
			allowedStudy: "alpha",
			allowedSite:  "Site 1",
		}),
	)
	router := h.Routes()

	// Site 1 participant (A1001) is allowed.
	recAllowed := httptest.NewRecorder()
	router.ServeHTTP(recAllowed, httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1001/calendar?month=2026-10", nil))
	require.Equal(t, http.StatusOK, recAllowed.Code)

	// Site 2 participant (A1011) is masked with the exact same 404 PARTICIPANT_NOT_FOUND as an unknown ID (A9999).
	recForbidden := httptest.NewRecorder()
	router.ServeHTTP(recForbidden, httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1011/calendar?month=2026-10", nil))
	require.Equal(t, http.StatusNotFound, recForbidden.Code)

	recMissing := httptest.NewRecorder()
	router.ServeHTTP(recMissing, httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A9999/calendar?month=2026-10", nil))
	require.Equal(t, http.StatusNotFound, recMissing.Code)

	var errForbidden, errMissing api.ErrorResponse
	require.NoError(t, json.Unmarshal(recForbidden.Body.Bytes(), &errForbidden))
	require.NoError(t, json.Unmarshal(recMissing.Body.Bytes(), &errMissing))
	assert.Equal(t, api.ErrCodeParticipantNotFound, errForbidden.Code)
	assert.Equal(t, errMissing.Code, errForbidden.Code)

	// ListParticipants returns only Site 1 participants.
	recList := httptest.NewRecorder()
	router.ServeHTTP(recList, httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil))
	require.Equal(t, http.StatusOK, recList.Code)

	var listResp api.ParticipantListResponse
	require.NoError(t, json.Unmarshal(recList.Body.Bytes(), &listResp))
	require.NotEmpty(t, listResp.Participants)
	for _, p := range listResp.Participants {
		assert.Equal(t, "Site 1", p.Site, "participant %s leaked from another site", p.ParticipantId)
	}
}

func TestAuthMiddleware_LogsSessionCorrelationAttributesAsJSON(t *testing.T) {
	t.Parallel()

	seedStore, err := store.NewSeedStore("../../../seed")
	require.NoError(t, err)

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))

	h := api.NewRestHandler(
		seedStore,
		"2026-10-21",
		logger,
		api.WithAuthenticator(stubAuthenticator{principal: auth.Principal{
			Subject:   "user:alice",
			Role:      "coordinator",
			SessionID: "sid-abc123",
		}}),
		api.WithAuthorizer(auth.AllowAll{}),
	)
	router := server.NewServer(cfg.Rest{}, logger).Routes(h.Routes())

	req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil)
	req.AddCookie(&http.Cookie{Name: "cc_session", Value: "secret-raw-cookie-value"})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	var logEntry map[string]any
	require.NoError(t, json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &logEntry), "log line must be valid JSON")
	assert.Equal(t, "user:alice", logEntry["auth.subject"])
	assert.Equal(t, "coordinator", logEntry["auth.role"])
	assert.Equal(t, "sid-abc123", logEntry["auth.session_id"])
	assert.NotContains(t, logs.String(), "secret-raw-cookie-value", "raw session cookie must never appear in logs")
}
