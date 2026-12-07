package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/render"
	"github.com/samber/hot"
	"golang.org/x/sync/singleflight"
)

const (
	defaultKratosSessionCookie  = "ory_kratos_session"
	defaultKratosTimeout        = 3 * time.Second
	defaultKratosCacheTTL       = 10 * time.Second
	defaultKratosCacheCapacity  = 10_000
	defaultKratosSupportedStudy = "alpha"
)

// KratosConfig configures Ory Kratos session validation via GET /sessions/whoami.
type KratosConfig struct {
	PublicURL     string
	CookieName    string
	Timeout       time.Duration
	CacheTTL      time.Duration
	CacheCapacity int
	DisableCache  bool
	HTTPClient    *http.Client
}

// KratosAuthenticator validates browser sessions against Ory Kratos Public API.
// Uses a bounded samber/hot cache keyed by sha256(cookie) + singleflight to absorb DDoS bursts.
type KratosAuthenticator struct {
	whoamiURL  string
	cookieName string
	client     *http.Client
	cache      *hot.HotCache[string, Principal]
	sf         singleflight.Group
	logger     *slog.Logger
}

// Compile-time check that *KratosAuthenticator implements Authenticator.
var _ Authenticator = (*KratosAuthenticator)(nil)

// NewKratosAuthenticator builds a fail-closed Ory Kratos session authenticator.
func NewKratosAuthenticator(conf KratosConfig, logger *slog.Logger) (*KratosAuthenticator, error) {
	base := strings.TrimRight(strings.TrimSpace(conf.PublicURL), "/")
	if base == "" {
		return nil, errors.New("kratos public URL is required")
	}
	cookieName := strings.TrimSpace(conf.CookieName)
	if cookieName == "" {
		cookieName = defaultKratosSessionCookie
	}
	timeout := conf.Timeout
	if timeout <= 0 {
		timeout = defaultKratosTimeout
	}
	client := conf.HTTPClient
	if client == nil {
		client = &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				MaxIdleConns:        100,
				MaxIdleConnsPerHost: 100,
				IdleConnTimeout:     90 * time.Second,
			},
		}
	}
	if logger == nil {
		logger = slog.Default()
	}

	var sessionCache *hot.HotCache[string, Principal]
	if !conf.DisableCache {
		ttl := conf.CacheTTL
		if ttl <= 0 {
			ttl = defaultKratosCacheTTL
		}
		capSize := conf.CacheCapacity
		if capSize <= 0 {
			capSize = defaultKratosCacheCapacity
		}
		sessionCache = hot.NewHotCache[string, Principal](hot.WTinyLFU, capSize).
			WithTTL(ttl).
			WithJanitor().
			Build()
	}

	return &KratosAuthenticator{
		whoamiURL:  base + "/sessions/whoami",
		cookieName: cookieName,
		client:     client,
		cache:      sessionCache,
		logger:     logger,
	}, nil
}

// Shutdown stops the session cache janitor.
func (k *KratosAuthenticator) Shutdown() error {
	if k != nil && k.cache != nil {
		k.cache.StopJanitor()
	}
	return nil
}

// Authenticate forwards the browser's ory_kratos_session cookie to Kratos /sessions/whoami.
func (k *KratosAuthenticator) Authenticate(ctx context.Context, r *http.Request) (Principal, error) {
	cookie, err := r.Cookie(k.cookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		return Principal{}, ErrUnauthenticated
	}

	sum := sha256.Sum256([]byte(cookie.Value))
	cacheKey := hex.EncodeToString(sum[:])

	if k.cache != nil {
		if p, found, err := k.cache.Get(cacheKey); err == nil && found {
			return p, nil
		}
	}

	rawCookieHeader := cookie.Name + "=" + cookie.Value
	val, err, _ := k.sf.Do(cacheKey, func() (any, error) {
		if k.cache != nil {
			if p, found, err := k.cache.Get(cacheKey); err == nil && found {
				return p, nil
			}
		}
		p, err := k.fetchWhoAmI(ctx, rawCookieHeader)
		if err != nil {
			return Principal{}, err
		}
		if k.cache != nil {
			k.cache.Set(cacheKey, p)
		}
		return p, nil
	})
	if err != nil {
		return Principal{}, err
	}
	p, ok := val.(Principal)
	if !ok || p.Subject == "" {
		return Principal{}, ErrUnauthenticated
	}
	return p, nil
}

func (k *KratosAuthenticator) fetchWhoAmI(ctx context.Context, cookieHeader string) (Principal, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, k.whoamiURL, nil)
	if err != nil {
		return Principal{}, fmt.Errorf("%w: build whoami request", ErrUnauthenticated)
	}
	req.Header.Set("Cookie", cookieHeader)
	req.Header.Set("Accept", "application/json")

	resp, err := k.client.Do(req)
	if err != nil {
		k.logger.WarnContext(ctx, "kratos whoami failed (fail-closed)", slog.String("error", err.Error()))
		return Principal{}, ErrUnauthenticated
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return Principal{}, ErrUnauthenticated
	}

	var payload struct {
		ID       string `json:"id"`
		Active   bool   `json:"active"`
		Identity struct {
			ID     string `json:"id"`
			Traits struct {
				Email string `json:"email"`
				Role  string `json:"role"`
			} `json:"traits"`
		} `json:"identity"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		k.logger.WarnContext(ctx, "kratos whoami decode failed (fail-closed)", slog.String("error", err.Error()))
		return Principal{}, ErrUnauthenticated
	}
	if !payload.Active || strings.TrimSpace(payload.Identity.ID) == "" {
		return Principal{}, ErrUnauthenticated
	}

	return Principal{
		Subject:   payload.Identity.ID,
		Role:      strings.TrimSpace(payload.Identity.Traits.Role),
		SessionID: payload.ID,
	}, nil
}

// CapabilityChecker is an optional extension on Authorizer for UI capability hints
// evaluated directly by the ReBAC engine (e.g. Ory Keto OPL Study#switch_participants).
type CapabilityChecker interface {
	CanSwitchParticipants(ctx context.Context, p Principal, studyID string) bool
}

// NewAuthMeHandler returns a thin HTTP handler for GET /api/auth/me that validates the
// Kratos session cookie and evaluates UI capabilities via Ory Keto (zero browser->Keto exposure).
func NewAuthMeHandler(authenticator Authenticator, authorizer Authorizer) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, err := authenticator.Authenticate(r.Context(), r)
		if err != nil {
			render.Status(r, http.StatusUnauthorized)
			render.JSON(w, r, map[string]any{"authenticated": false})
			return
		}

		canSwitch := false
		if checker, ok := authorizer.(CapabilityChecker); ok {
			canSwitch = checker.CanSwitchParticipants(r.Context(), p, defaultKratosSupportedStudy)
		} else {
			canSwitch = canSwitchParticipants(p.Role)
		}

		render.Status(r, http.StatusOK)
		render.JSON(w, r, map[string]any{
			"authenticated": true,
			"subject":       p.Subject,
			"role":          p.Role,
			"permissions": map[string]bool{
				"canSwitchParticipants": canSwitch,
			},
		})
	}
}
