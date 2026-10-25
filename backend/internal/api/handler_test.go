package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/samber/do/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/api"
	"compliance-calendar/internal/app"
	"compliance-calendar/internal/server"
)

func newTestRouter(t *testing.T, asOf string) http.Handler {
	t.Helper()

	opts := cfg.Rest{
		Listen:  ":0",
		AsOf:    asOf,
		SeedDir: "../../../seed",
		AppInfo: cfg.AppInfo{
			Name:    "COMPLIANCE-CALENDAR-TEST",
			Author:  "STUDY-PORTAL",
			Version: "1.0.0-test",
		},
	}

	injector := app.NewInjector(opts)
	t.Cleanup(func() {
		_ = injector.Shutdown()
	})

	apiRoutes, err := do.Invoke[http.Handler](injector)
	require.NoError(t, err)

	srv, err := do.Invoke[*server.Server](injector)
	require.NoError(t, err)

	return srv.Routes(apiRoutes)
}

func TestGetParticipantCalendar_A1001_October2026(t *testing.T) {
	t.Parallel()

	router := newTestRouter(t, "2026-10-21")

	req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1001/calendar?month=2026-10", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code, "body=%s", rec.Body.String())
	assert.Equal(t, "2026-10-21", rec.Header().Get("X-As-Of"))

	// Verify strict top-level JSON keys match README.md contract
	var rawMap map[string]any
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &rawMap))
	assert.Len(t, rawMap, 4, "expected strictly 4 top-level keys (participantId, site, month, days)")

	var resp api.CalendarResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))

	assert.Equal(t, "A1001", resp.ParticipantId)
	assert.Equal(t, "Site 1", resp.Site)
	assert.Equal(t, "2026-10", resp.Month)
	require.Len(t, resp.Days, 35, "expected 35 days (2026-09-27 through 2026-10-31)")

	byDate := make(map[string]api.DayCompliance, len(resp.Days))
	for _, d := range resp.Days {
		byDate[d.Date] = d
	}

	// 2026-09-27: trailing Sunday of Sep with no record -> NO_ACTIVITY
	assert.Equal(t, api.DayCompliance{
		Date:  "2026-09-27",
		State: api.NOACTIVITY,
		Wear:  api.WearStatus{Hours: 0, Met: false},
		Sync:  api.SyncStatus{Count: 0, Met: false},
	}, byDate["2026-09-27"])

	// 2026-09-28: trailing Monday of Sep -> MET (18h, 2 syncs)
	assert.Equal(t, api.DayCompliance{
		Date:  "2026-09-28",
		State: api.MET,
		Wear:  api.WearStatus{Hours: 18.0, Met: true},
		Sync:  api.SyncStatus{Count: 2, Met: true},
	}, byDate["2026-09-28"])

	// 2026-09-30: trailing Wednesday of Sep -> UNMET (12h, 1 sync)
	assert.Equal(t, api.DayCompliance{
		Date:  "2026-09-30",
		State: api.UNMET,
		Wear:  api.WearStatus{Hours: 12.0, Met: false},
		Sync:  api.SyncStatus{Count: 1, Met: true},
	}, byDate["2026-09-30"])

	// 2026-10-10: Saturday in Oct with no record -> NO_ACTIVITY
	assert.Equal(t, api.NOACTIVITY, byDate["2026-10-10"].State)

	// 2026-10-12: Monday in Oct (10.0h, 1 sync) -> UNMET
	assert.Equal(t, api.DayCompliance{
		Date:  "2026-10-12",
		State: api.UNMET,
		Wear:  api.WearStatus{Hours: 10.0, Met: false},
		Sync:  api.SyncStatus{Count: 1, Met: true},
	}, byDate["2026-10-12"])

	// 2026-10-21 (asOf): 6.5h, 0 syncs -> WAITING_TO_SYNC
	assert.Equal(t, api.DayCompliance{
		Date:  "2026-10-21",
		State: api.WAITINGTOSYNC,
		Wear:  api.WearStatus{Hours: 6.5, Met: false},
		Sync:  api.SyncStatus{Count: 0, Met: false},
	}, byDate["2026-10-21"])

	// 2026-10-22 (after asOf): -> FUTURE
	assert.Equal(t, api.FUTURE, byDate["2026-10-22"].State)
}

func TestGetParticipantCalendar_SeedBoundaryParticipants(t *testing.T) {
	t.Parallel()

	router := newTestRouter(t, "2026-10-21")

	t.Run("A1010 wear threshold boundary 16.0 MET vs 15.9 UNMET", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1010/calendar?month=2026-10", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)

		var resp api.CalendarResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))

		byDate := make(map[string]api.DayCompliance, len(resp.Days))
		for _, d := range resp.Days {
			byDate[d.Date] = d
		}

		assert.Equal(t, api.DayCompliance{
			Date:  "2026-10-16",
			State: api.MET,
			Wear:  api.WearStatus{Hours: 16.0, Met: true},
			Sync:  api.SyncStatus{Count: 1, Met: true},
		}, byDate["2026-10-16"])

		assert.Equal(t, api.DayCompliance{
			Date:  "2026-10-17",
			State: api.UNMET,
			Wear:  api.WearStatus{Hours: 15.9, Met: false},
			Sync:  api.SyncStatus{Count: 1, Met: true},
		}, byDate["2026-10-17"])
	})

	t.Run("A1009 zero wear with 1 sync is UNMET even on asOf", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants/A1009/calendar?month=2026-10", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)

		var resp api.CalendarResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))

		byDate := make(map[string]api.DayCompliance, len(resp.Days))
		for _, d := range resp.Days {
			byDate[d.Date] = d
		}

		assert.Equal(t, api.DayCompliance{
			Date:  "2026-10-21",
			State: api.UNMET,
			Wear:  api.WearStatus{Hours: 0, Met: false},
			Sync:  api.SyncStatus{Count: 1, Met: true},
		}, byDate["2026-10-21"])
	})
}

func TestGetParticipantCalendar_ValidationAndNotFoundErrors(t *testing.T) {
	t.Parallel()

	router := newTestRouter(t, "2026-10-21")

	cases := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantCode   string
	}{
		{
			name:       "missing month query param returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "malformed month 2026-13 returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-13",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "single digit month 2026-1 returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-1",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "non-date month string returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=october",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "month with leading whitespace returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=%202026-10",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "month with trailing whitespace returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-10%20",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "full date instead of month returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-10-01",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "year 0000 returns 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=0000-01",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "repeated month query param returns JSON 400",
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-10&month=2026-09",
			wantStatus: http.StatusBadRequest,
			wantCode:   api.ErrCodeInvalidMonth,
		},
		{
			name:       "unknown route returns JSON 404",
			path:       "/api/studies/alpha/unknown",
			wantStatus: http.StatusNotFound,
			wantCode:   api.ErrCodeNotFound,
		},
		{
			name:       "unsupported method returns JSON 405",
			method:     http.MethodPost,
			path:       "/api/studies/alpha/participants/A1001/calendar?month=2026-10",
			wantStatus: http.StatusMethodNotAllowed,
			wantCode:   api.ErrCodeMethodNotAllowed,
		},
		{
			name:       "unknown participant returns 404",
			path:       "/api/studies/alpha/participants/A9999/calendar?month=2026-10",
			wantStatus: http.StatusNotFound,
			wantCode:   api.ErrCodeParticipantNotFound,
		},
		{
			name:       "unknown study returns 404",
			path:       "/api/studies/beta/participants/A1001/calendar?month=2026-10",
			wantStatus: http.StatusNotFound,
			wantCode:   api.ErrCodeStudyNotFound,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			method := tc.method
			if method == "" {
				method = http.MethodGet
			}
			req := httptest.NewRequest(method, tc.path, nil)
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)

			require.Equal(t, tc.wantStatus, rec.Code, "%s %s body=%s", method, tc.path, rec.Body.String())
			assert.Equal(t, "2026-10-21", rec.Header().Get("X-As-Of"))
			assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")

			var errResp api.ErrorResponse
			require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &errResp))
			assert.Equal(t, tc.wantCode, errResp.Code)
			assert.NotEmpty(t, errResp.Error)
		})
	}
}

func TestListParticipantsAndPing(t *testing.T) {
	t.Parallel()

	router := newTestRouter(t, "2026-10-21")

	t.Run("GET /api/studies/alpha/participants returns all 14 participants and asOf", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "2026-10-21", rec.Header().Get("X-As-Of"))

		var resp api.ParticipantListResponse
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
		assert.Equal(t, "2026-10-21", resp.AsOf)
		assert.Len(t, resp.Participants, 14)
	})

	t.Run("GET /ping returns 200 OK with AppInfo headers", func(t *testing.T) {
		t.Parallel()
		req := httptest.NewRequest(http.MethodGet, "/ping", nil)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		require.Equal(t, http.StatusOK, rec.Code)
		assert.Equal(t, "COMPLIANCE-CALENDAR-TEST", rec.Header().Get("App-Name"))
	})
}
