package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/render"
	"golang.org/x/oauth2"
)

const (
	loginTxCookieName = "cc_login_tx"
	loginTxTTL        = 5 * time.Minute
	oidcHTTPTimeout   = 10 * time.Second
)

type loginTxPayload struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
	ReturnTo string `json:"returnTo"`
	Exp      int64  `json:"exp"`
}

// IDTokenVerifier abstracts OIDC ID-token verification for testability.
type IDTokenVerifier interface {
	Verify(ctx context.Context, rawIDToken string) (*oidc.IDToken, error)
}

// BFFConfig configures the Go BFF OIDC PKCE login/callback/logout handler (e.g. ZITADEL).
type BFFConfig struct {
	Issuer       string
	InternalURL  string
	ClientID     string
	ClientSecret string
	RedirectURL  string
	Scopes       []string
	SecureCookie bool
	HTTPClient   *http.Client
	Now          func() time.Time
}

// BFFHandler serves /auth/login, /auth/callback, /auth/logout, and /auth/me.
// The browser only ever holds an AEAD-encrypted HttpOnly cookie; tokens never reach JS.
type BFFHandler struct {
	mu         sync.Mutex
	conf       BFFConfig
	oauth2Cfg  *oauth2.Config
	verifier   IDTokenVerifier
	sessions   *CookieSessionAuthenticator
	httpClient *http.Client
	secure     bool
	now        func() time.Time
	logger     *slog.Logger
}

// NewBFFHandler validates OIDC config and creates a BFFHandler that performs OIDC discovery
// lazily on first /auth/login or /auth/callback so backend startup is decoupled from IdP boot order.
func NewBFFHandler(conf BFFConfig, sessions *CookieSessionAuthenticator, logger *slog.Logger) (*BFFHandler, error) {
	if strings.TrimSpace(conf.Issuer) == "" {
		return nil, errors.New("bff oidc issuer is required")
	}
	if strings.TrimSpace(conf.ClientID) == "" {
		return nil, errors.New("bff oidc client ID is required")
	}
	if strings.TrimSpace(conf.RedirectURL) == "" {
		return nil, errors.New("bff oidc redirect URL is required")
	}
	if sessions == nil {
		return nil, errors.New("cookie session authenticator is required")
	}

	httpClient := conf.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: oidcHTTPTimeout}
	}
	if strings.TrimSpace(conf.InternalURL) != "" {
		rewritten, err := withInternalOIDCTransport(httpClient, conf.Issuer, conf.InternalURL)
		if err != nil {
			return nil, err
		}
		httpClient = rewritten
	}

	if logger == nil {
		logger = slog.Default()
	}
	nowFn := conf.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	return &BFFHandler{
		conf:       conf,
		sessions:   sessions,
		httpClient: httpClient,
		secure:     conf.SecureCookie,
		now:        nowFn,
		logger:     logger,
	}, nil
}

func (h *BFFHandler) ensureOIDC() (*oauth2.Config, IDTokenVerifier, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if h.oauth2Cfg != nil {
		return h.oauth2Cfg, h.verifier, nil
	}

	// Pass context.Background() (NOT a short-lived request ctx) so go-oidc's
	// internal RemoteKeySet can refresh JWKS keys throughout the server lifetime.
	oidcCtx := oidc.ClientContext(context.Background(), h.httpClient)
	provider, err := oidc.NewProvider(oidcCtx, h.conf.Issuer)
	if err != nil {
		return nil, nil, fmt.Errorf("oidc discovery for %q: %w", h.conf.Issuer, err)
	}

	scopes := h.conf.Scopes
	if len(scopes) == 0 {
		scopes = []string{oidc.ScopeOpenID, "profile"}
	}

	h.oauth2Cfg = &oauth2.Config{
		ClientID:     h.conf.ClientID,
		ClientSecret: h.conf.ClientSecret,
		RedirectURL:  h.conf.RedirectURL,
		Endpoint:     provider.Endpoint(),
		Scopes:       scopes,
	}
	h.verifier = provider.Verifier(&oidc.Config{
		ClientID:             h.conf.ClientID,
		SupportedSigningAlgs: []string{oidc.RS256, oidc.ES256, oidc.PS256, oidc.EdDSA},
	})
	return h.oauth2Cfg, h.verifier, nil
}

type internalHostTransport struct {
	base        http.RoundTripper
	issuerHost  string
	internalURL *url.URL
}

func (t *internalHostTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL != nil && strings.EqualFold(req.URL.Host, t.issuerHost) {
		cloned := req.Clone(req.Context())
		cloned.URL.Scheme = t.internalURL.Scheme
		cloned.URL.Host = t.internalURL.Host
		cloned.Host = t.issuerHost
		return t.base.RoundTrip(cloned)
	}
	return t.base.RoundTrip(req)
}

func withInternalOIDCTransport(client *http.Client, issuer, internalRaw string) (*http.Client, error) {
	issuerURL, err := url.Parse(strings.TrimSpace(issuer))
	if err != nil || issuerURL.Host == "" {
		return nil, fmt.Errorf("invalid OIDC issuer URL %q", issuer)
	}
	internalURL, err := url.Parse(strings.TrimSpace(internalRaw))
	if err != nil || internalURL.Host == "" || (internalURL.Scheme != "http" && internalURL.Scheme != "https") {
		return nil, fmt.Errorf("invalid AUTH_INTERNAL_URL %q", internalRaw)
	}
	base := client.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	cp := *client
	cp.Transport = &internalHostTransport{
		base:        base,
		issuerHost:  issuerURL.Host,
		internalURL: internalURL,
	}
	return &cp, nil
}

// NewBFFHandlerWithComponents builds a BFFHandler from pre-built OAuth2/OIDC components (ideal for tests).
func NewBFFHandlerWithComponents(
	oauth2Cfg *oauth2.Config,
	verifier IDTokenVerifier,
	sessions *CookieSessionAuthenticator,
	httpClient *http.Client,
	secure bool,
	nowFn func() time.Time,
	logger *slog.Logger,
) *BFFHandler {
	if logger == nil {
		logger = slog.Default()
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: oidcHTTPTimeout}
	}
	if nowFn == nil {
		nowFn = time.Now
	}
	return &BFFHandler{
		oauth2Cfg:  oauth2Cfg,
		verifier:   verifier,
		sessions:   sessions,
		httpClient: httpClient,
		secure:     secure,
		now:        nowFn,
		logger:     logger,
	}
}

// Routes returns a chi.Router serving /login, /callback, /logout, and /me
// (mount under "/auth" in the parent router).
func (h *BFFHandler) Routes() http.Handler {
	r := chi.NewRouter()
	r.Get("/login", h.handleLogin)
	r.Get("/callback", h.handleCallback)
	r.Post("/logout", h.handleLogout)
	r.Get("/me", h.handleMe)
	return r
}

func (h *BFFHandler) handleLogin(w http.ResponseWriter, r *http.Request) {
	oauth2Cfg, _, err := h.ensureOIDC()
	if err != nil {
		h.logger.WarnContext(r.Context(), "oidc provider unavailable", slog.String("error", err.Error()))
		h.writeAuthError(w, r, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "identity provider unavailable")
		return
	}

	state, err := randomToken(32)
	if err != nil {
		h.writeAuthError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to initialize login")
		return
	}
	nonce, err := randomToken(32)
	if err != nil {
		h.writeAuthError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to initialize login")
		return
	}
	verifier := oauth2.GenerateVerifier()
	returnTo := sanitizeReturnTo(r.URL.Query().Get("return_to"))

	sealed, err := h.sessions.Codec().Seal(loginTxCookieName, loginTxPayload{
		State:    state,
		Nonce:    nonce,
		Verifier: verifier,
		ReturnTo: returnTo,
		Exp:      h.now().Add(loginTxTTL).Unix(),
	})
	if err != nil {
		h.writeAuthError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to seal login transaction")
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     loginTxCookieName,
		Value:    sealed,
		Path:     "/auth",
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(loginTxTTL.Seconds()),
	})

	authURL := oauth2Cfg.AuthCodeURL(
		state,
		oauth2.S256ChallengeOption(verifier),
		oidc.Nonce(nonce),
	)
	http.Redirect(w, r, authURL, http.StatusFound)
}

func (h *BFFHandler) handleCallback(w http.ResponseWriter, r *http.Request) {
	// Always clear the one-time login_tx cookie regardless of outcome.
	http.SetCookie(w, &http.Cookie{
		Name:     loginTxCookieName,
		Value:    "",
		Path:     "/auth",
		HttpOnly: true,
		Secure:   h.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})

	txCookie, err := r.Cookie(loginTxCookieName)
	if err != nil {
		h.writeAuthError(w, r, http.StatusBadRequest, "INVALID_LOGIN_STATE", "missing login transaction")
		return
	}
	var tx loginTxPayload
	if err := h.sessions.Codec().Open(loginTxCookieName, txCookie.Value, &tx); err != nil {
		h.writeAuthError(w, r, http.StatusBadRequest, "INVALID_LOGIN_STATE", "invalid login transaction")
		return
	}
	if tx.Exp <= h.now().Unix() {
		h.writeAuthError(w, r, http.StatusBadRequest, "INVALID_LOGIN_STATE", "login transaction expired")
		return
	}

	gotState := r.URL.Query().Get("state")
	if gotState == "" || subtle.ConstantTimeCompare([]byte(gotState), []byte(tx.State)) != 1 {
		h.writeAuthError(w, r, http.StatusBadRequest, "INVALID_LOGIN_STATE", "state mismatch")
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		h.writeAuthError(w, r, http.StatusBadRequest, "INVALID_LOGIN_STATE", "missing authorization code")
		return
	}

	oauth2Cfg, verifier, err := h.ensureOIDC()
	if err != nil {
		h.logger.WarnContext(r.Context(), "oidc provider unavailable", slog.String("error", err.Error()))
		h.writeAuthError(w, r, http.StatusServiceUnavailable, "AUTH_UNAVAILABLE", "identity provider unavailable")
		return
	}

	exchangeCtx := context.WithValue(r.Context(), oauth2.HTTPClient, h.httpClient)
	oauthToken, err := oauth2Cfg.Exchange(exchangeCtx, code, oauth2.VerifierOption(tx.Verifier))
	if err != nil {
		h.logger.WarnContext(r.Context(), "oidc code exchange failed", slog.String("error", err.Error()))
		h.writeAuthError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "authentication failed")
		return
	}

	rawIDToken, ok := oauthToken.Extra("id_token").(string)
	if !ok || rawIDToken == "" {
		h.writeAuthError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "missing id_token from identity provider")
		return
	}

	idToken, err := verifier.Verify(r.Context(), rawIDToken)
	if err != nil {
		h.logger.WarnContext(r.Context(), "id_token verification failed", slog.String("error", err.Error()))
		h.writeAuthError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "invalid id_token")
		return
	}

	if subtle.ConstantTimeCompare([]byte(idToken.Nonce), []byte(tx.Nonce)) != 1 {
		h.writeAuthError(w, r, http.StatusUnauthorized, "UNAUTHORIZED", "id_token nonce mismatch")
		return
	}

	var claims struct {
		Role         string         `json:"role"`
		ZitadelRoles map[string]any `json:"urn:zitadel:iam:org:project:roles"`
	}
	_ = idToken.Claims(&claims)

	role := claims.Role
	if role == "" && len(claims.ZitadelRoles) > 0 {
		// Sort role keys deterministically (SA-04: avoid Go map iteration randomness).
		sortedRoles := slices.Sorted(maps.Keys(claims.ZitadelRoles))
		role = sortedRoles[0]
	}

	if err := h.sessions.WriteSession(w, Principal{
		Subject: idToken.Subject,
		Role:    role,
	}); err != nil {
		h.writeAuthError(w, r, http.StatusInternalServerError, "INTERNAL_ERROR", "failed to create session")
		return
	}

	http.Redirect(w, r, sanitizeReturnTo(tx.ReturnTo), http.StatusFound)
}

func (h *BFFHandler) handleLogout(w http.ResponseWriter, r *http.Request) {
	// Fail-closed CSRF defense (SA-03): require same-origin Sec-Fetch-Site OR matching Origin host.
	if !isSameOriginPost(r) {
		h.writeAuthError(w, r, http.StatusForbidden, "CSRF_REJECTED", "cross-site logout rejected")
		return
	}

	// Revoke session ID server-side in bounded denylist (SA-02) before expiring browser cookie.
	h.sessions.RevokeRequest(r)
	h.sessions.ClearSession(w)
	render.Status(r, http.StatusOK)
	render.JSON(w, r, map[string]bool{"ok": true})
}

func isSameOriginPost(r *http.Request) bool {
	if secFetch := r.Header.Get("Sec-Fetch-Site"); secFetch != "" {
		return secFetch == "same-origin" || secFetch == "none"
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return false
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Host == "" {
		return false
	}
	return strings.EqualFold(parsed.Host, r.Host)
}

func (h *BFFHandler) handleMe(w http.ResponseWriter, r *http.Request) {
	p, err := h.sessions.Authenticate(r.Context(), r)
	if err != nil {
		render.Status(r, http.StatusUnauthorized)
		render.JSON(w, r, map[string]any{"authenticated": false})
		return
	}
	render.Status(r, http.StatusOK)
	render.JSON(w, r, map[string]any{
		"authenticated": true,
		"subject":       p.Subject,
		"role":          p.Role,
		"permissions": map[string]bool{
			"canSwitchParticipants": canSwitchParticipants(p.Role),
		},
	})
}

// canSwitchParticipants returns UX capability hints derived from the caller's role.
// Fails closed: only study admins and coordinators see the participant switcher.
func canSwitchParticipants(role string) bool {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "admin", "coordinator":
		return true
	default:
		return false
	}
}

func (h *BFFHandler) writeAuthError(w http.ResponseWriter, r *http.Request, status int, code, msg string) {
	render.Status(r, status)
	render.JSON(w, r, map[string]string{
		"error": msg,
		"code":  code,
	})
}

// sanitizeReturnTo allows only relative same-origin paths starting with a single '/'.
func sanitizeReturnTo(raw string) string {
	if raw == "" || !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.Contains(raw, `\`) {
		return "/"
	}
	return raw
}

func randomToken(numBytes int) (string, error) {
	b := make([]byte, numBytes)
	if _, err := io.ReadFull(rand.Reader, b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
