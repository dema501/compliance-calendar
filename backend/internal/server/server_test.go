package server_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/server"
)

func newRouter(t *testing.T, opts cfg.Rest) http.Handler {
	t.Helper()
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return server.NewServer(opts, nil).Routes(okHandler)
}

func TestRateLimit_BurstThenJSON429(t *testing.T) {
	t.Parallel()

	// 1 req/s sustained with a burst of 3: the 4th back-to-back request is rejected.
	router := newRouter(t, cfg.Rest{
		Limits: cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 3},
	})

	for i := range 4 {
		req := httptest.NewRequest(http.MethodGet, "/anything", nil)
		// Each request claims a different client via headers; without trusted proxies they must be ignored.
		req.Header.Set("X-Forwarded-For", fmt.Sprintf("203.0.113.%d", i))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)

		if i < 3 {
			require.Equal(t, http.StatusOK, rec.Code, "request %d", i)
			continue
		}

		require.Equal(t, http.StatusTooManyRequests, rec.Code, "spoofed X-Forwarded-For must not bypass the limit")
		assert.Contains(t, rec.Header().Get("Content-Type"), "application/json")

		var body struct {
			Error string `json:"error"`
			Code  string `json:"code"`
		}
		require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
		assert.Equal(t, "RATE_LIMITED", body.Code)
		assert.NotEmpty(t, body.Error)
	}
}

func TestRateLimit_SeparateBucketsPerRemoteAddr(t *testing.T) {
	t.Parallel()

	router := newRouter(t, cfg.Rest{
		Limits: cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 1},
	})

	for _, addr := range []string{"192.0.2.1:1111", "192.0.2.2:2222"} {
		req := httptest.NewRequest(http.MethodGet, "/anything", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, "first request from %s", addr)
	}
}

func TestRateLimit_SeparateBucketsBehindTrustedProxy(t *testing.T) {
	t.Parallel()

	// Behind a trusted proxy (192.0.2.0/24), each forwarded client IP gets its own bucket
	// so one abusive client cannot self-DDoS other coordinators sharing the same proxy peer IP.
	router := newRouter(t, cfg.Rest{
		TrustedProxies: []string{"192.0.2.0/24"},
		Limits:         cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 1},
	})

	// Client A exhausts its burst of 1 and gets 429 on its 2nd request.
	reqA1 := httptest.NewRequest(http.MethodGet, "/anything", nil)
	reqA1.Header.Set("X-Forwarded-For", "198.51.100.10")
	recA1 := httptest.NewRecorder()
	router.ServeHTTP(recA1, reqA1)
	require.Equal(t, http.StatusOK, recA1.Code)

	reqA2 := httptest.NewRequest(http.MethodGet, "/anything", nil)
	reqA2.Header.Set("X-Forwarded-For", "198.51.100.10")
	recA2 := httptest.NewRecorder()
	router.ServeHTTP(recA2, reqA2)
	require.Equal(t, http.StatusTooManyRequests, recA2.Code)

	// Client B behind the exact same trusted proxy peer (192.0.2.1:1234) is unaffected.
	reqB := httptest.NewRequest(http.MethodGet, "/anything", nil)
	reqB.Header.Set("X-Forwarded-For", "198.51.100.20")
	recB := httptest.NewRecorder()
	router.ServeHTTP(recB, reqB)
	assert.Equal(t, http.StatusOK, recB.Code)
}

func TestRateLimit_ShedBeforeLogging(t *testing.T) {
	t.Parallel()

	var logs bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&logs, nil))
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	router := server.NewServer(cfg.Rest{
		Limits: cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 1},
	}, logger).Routes(okHandler)

	// First request succeeds and is logged.
	rec1 := httptest.NewRecorder()
	router.ServeHTTP(rec1, httptest.NewRequest(http.MethodGet, "/first", nil))
	require.Equal(t, http.StatusOK, rec1.Code)
	assert.Contains(t, logs.String(), "/first")

	// Second request is shed with 429 BEFORE slog-chi runs (prevents log-I/O flooding).
	logs.Reset()
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/flood", nil))
	require.Equal(t, http.StatusTooManyRequests, rec2.Code)
	assert.Empty(t, logs.String(), "shed 429 requests must not saturate stdout logs")
}

func TestRateLimit_DisabledWhenZero(t *testing.T) {
	t.Parallel()

	router := newRouter(t, cfg.Rest{})

	for i := range 50 {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))
		require.Equal(t, http.StatusOK, rec.Code, "request %d", i)
	}
}

func TestSecurityHeaders(t *testing.T) {
	t.Parallel()

	router := newRouter(t, cfg.Rest{})

	recAPI := httptest.NewRecorder()
	router.ServeHTTP(recAPI, httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil))
	require.Equal(t, http.StatusOK, recAPI.Code)
	assert.Equal(t, "nosniff", recAPI.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", recAPI.Header().Get("X-Frame-Options"))
	assert.Equal(t, "strict-origin-when-cross-origin", recAPI.Header().Get("Referrer-Policy"))
	assert.Equal(t, "no-store", recAPI.Header().Get("Cache-Control"))

	recAuth := httptest.NewRecorder()
	router.ServeHTTP(recAuth, httptest.NewRequest(http.MethodGet, "/auth/me", nil))
	require.Equal(t, http.StatusOK, recAuth.Code)
	assert.Equal(t, "nosniff", recAuth.Header().Get("X-Content-Type-Options"))
	assert.Equal(t, "DENY", recAuth.Header().Get("X-Frame-Options"))
	assert.Equal(t, "no-store", recAuth.Header().Get("Cache-Control"))

	recPing := httptest.NewRecorder()
	router.ServeHTTP(recPing, httptest.NewRequest(http.MethodGet, "/ping", nil))
	require.Equal(t, http.StatusOK, recPing.Code)
	assert.Equal(t, "nosniff", recPing.Header().Get("X-Content-Type-Options"))
	assert.Empty(t, recPing.Header().Get("Cache-Control"))
}

func TestClientIP_XForwardedForTrustedOnlyFromProxies(t *testing.T) {
	t.Parallel()

	const spoofed = "203.0.113.7"

	cases := []struct {
		name           string
		trustedProxies []string
		wantClientIP   string // empty: no client_ip attribute logged
	}{
		{name: "no trusted proxies ignores X-Forwarded-For"},
		{
			name:           "blank entry from empty env var is ignored",
			trustedProxies: []string{""},
		},
		{
			name:           "peer inside trusted CIDR yields forwarded client",
			trustedProxies: []string{"192.0.2.0/24"},
			wantClientIP:   spoofed,
		},
		{
			name:           "peer outside trusted CIDR is itself the client",
			trustedProxies: []string{"10.0.0.0/8"},
			wantClientIP:   "192.0.2.1",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			var logs bytes.Buffer
			logger := slog.New(slog.NewJSONHandler(&logs, nil))
			var seenRemoteAddr string
			handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				seenRemoteAddr = r.RemoteAddr
				w.WriteHeader(http.StatusOK)
			})
			router := server.NewServer(cfg.Rest{TrustedProxies: tc.trustedProxies}, logger).Routes(handler)

			req := httptest.NewRequest(http.MethodGet, "/anything", nil) // RemoteAddr 192.0.2.1:1234
			req.Header.Set("X-Forwarded-For", spoofed)
			req.Header.Set("X-Real-IP", spoofed)
			router.ServeHTTP(httptest.NewRecorder(), req)

			assert.Equal(t, "192.0.2.1:1234", seenRemoteAddr, "RemoteAddr must never be rewritten from headers")
			if tc.wantClientIP == "" {
				assert.NotContains(t, logs.String(), `"client_ip"`)
				assert.NotContains(t, logs.String(), spoofed)
				return
			}
			assert.Contains(t, logs.String(), `"client_ip":"`+tc.wantClientIP+`"`)
		})
	}
}

func TestValidateTrustedProxies(t *testing.T) {
	t.Parallel()

	require.NoError(t, server.ValidateTrustedProxies(nil))
	require.NoError(t, server.ValidateTrustedProxies([]string{""}), "empty TRUSTED_PROXIES env yields a blank entry")
	require.NoError(t, server.ValidateTrustedProxies([]string{"10.0.0.0/8", "::1/128"}))
	require.Error(t, server.ValidateTrustedProxies([]string{"10.0.0.1"}), "bare IPs need a /32 prefix")
	require.Error(t, server.ValidateTrustedProxies([]string{"not-a-cidr"}))
}
