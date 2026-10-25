package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	cfg "compliance-calendar/configs"
	"compliance-calendar/internal/server"
)

func newRouter(t *testing.T, limits cfg.Limits) http.Handler {
	t.Helper()
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	return server.NewServer(cfg.Rest{Limits: limits}, nil).Routes(okHandler)
}

func TestRateLimit_BurstThenJSON429(t *testing.T) {
	t.Parallel()

	// 1 req/s sustained with a burst of 3: the 4th back-to-back request is rejected.
	router := newRouter(t, cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 3})

	for i := range 4 {
		req := httptest.NewRequest(http.MethodGet, "/anything", nil)
		// Each request claims a different client via headers; the limiter must ignore them.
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

	router := newRouter(t, cfg.Limits{MaxRequestsPerUser: 1, MaxBurstPerUser: 1})

	for _, addr := range []string{"192.0.2.1:1111", "192.0.2.2:2222"} {
		req := httptest.NewRequest(http.MethodGet, "/anything", nil)
		req.RemoteAddr = addr
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		assert.Equal(t, http.StatusOK, rec.Code, "first request from %s", addr)
	}
}

func TestRateLimit_DisabledWhenZero(t *testing.T) {
	t.Parallel()

	router := newRouter(t, cfg.Limits{})

	for i := range 50 {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/anything", nil))
		require.Equal(t, http.StatusOK, rec.Code, "request %d", i)
	}
}
