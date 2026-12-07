package auth_test

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	"github.com/go-jose/go-jose/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/oauth2"

	"compliance-calendar/internal/auth"
)

const testCookieSecret = "0123456789abcdef0123456789abcdef" // 32 bytes

func TestCookieSessionAuthenticator_SecurityProperties(t *testing.T) {
	t.Parallel()

	// Weak secret (< 32 bytes) is rejected.
	_, err := auth.NewCookieSessionAuthenticator(auth.CookieSessionConfig{Secret: "too-short"})
	require.Error(t, err)

	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	sessions, err := auth.NewCookieSessionAuthenticator(auth.CookieSessionConfig{
		Secret: testCookieSecret,
		TTL:    15 * time.Minute,
		Secure: true,
		Now:    func() time.Time { return now },
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sessions.Shutdown() })

	// WriteSession sets HttpOnly, Secure, SameSite=Lax cookie.
	rec := httptest.NewRecorder()
	require.NoError(t, sessions.WriteSession(rec, auth.Principal{Subject: "user:alice", Role: "coordinator"}))

	cookies := rec.Result().Cookies()
	require.Len(t, cookies, 1)
	c := cookies[0]
	assert.Equal(t, auth.DefaultSessionCookieName, c.Name)
	assert.True(t, c.HttpOnly)
	assert.True(t, c.Secure)
	assert.Equal(t, http.SameSiteLaxMode, c.SameSite)
	assert.Equal(t, "/", c.Path)

	// Valid cookie authenticates locally (~50us, 0 external calls).
	req := httptest.NewRequest(http.MethodGet, "/api/studies/alpha/participants", nil)
	req.AddCookie(c)
	p, err := sessions.Authenticate(context.Background(), req)
	require.NoError(t, err)
	assert.Equal(t, "user:alice", p.Subject)
	assert.Equal(t, "coordinator", p.Role)
	assert.NotEmpty(t, p.SessionID)

	// Missing cookie fails.
	_, err = sessions.Authenticate(context.Background(), httptest.NewRequest(http.MethodGet, "/", nil))
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)

	// Tampered cookie fails AEAD decryption.
	tampered := *c
	tampered.Value = c.Value[:len(c.Value)-2] + "AA"
	reqTampered := httptest.NewRequest(http.MethodGet, "/", nil)
	reqTampered.AddCookie(&tampered)
	_, err = sessions.Authenticate(context.Background(), reqTampered)
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)

	// AAD purpose substitution (sealing with "cc_login_tx" and replaying as "cc_session") fails.
	wrongPurposeVal, err := sessions.Codec().Seal("cc_login_tx", map[string]any{
		"sub": "user:alice",
		"exp": now.Add(time.Hour).Unix(),
	})
	require.NoError(t, err)
	reqWrongPurpose := httptest.NewRequest(http.MethodGet, "/", nil)
	reqWrongPurpose.AddCookie(&http.Cookie{Name: auth.DefaultSessionCookieName, Value: wrongPurposeVal})
	_, err = sessions.Authenticate(context.Background(), reqWrongPurpose)
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)

	// Expired cookie fails once clock advances past TTL.
	now = now.Add(16 * time.Minute)
	_, err = sessions.Authenticate(context.Background(), req)
	assert.ErrorIs(t, err, auth.ErrUnauthenticated)
}

func signTestIDToken(t *testing.T, priv *rsa.PrivateKey, claims map[string]any) string {
	t.Helper()

	signer, err := jose.NewSigner(
		jose.SigningKey{Algorithm: jose.RS256, Key: priv},
		(&jose.SignerOptions{}).WithType("JWT"),
	)
	require.NoError(t, err)

	payload, err := json.Marshal(claims)
	require.NoError(t, err)

	jwsObj, err := signer.Sign(payload)
	require.NoError(t, err)

	compact, err := jwsObj.CompactSerialize()
	require.NoError(t, err)
	return compact
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestBFFHandler_FullPKCELoginCallbackMeLogoutAndCSRF(t *testing.T) {
	t.Parallel()

	privKey, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	now := time.Now().UTC()
	var expectedChallenge string
	var issuedNonce string
	var nonceToSign string

	// In-memory fake ZITADEL token endpoint (zero TCP sockets) verifying PKCE S256 code_verifier.
	idpClient := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, http.MethodPost, r.Method)
			require.NoError(t, r.ParseForm())

			assert.Equal(t, "auth-code-123", r.FormValue("code"))
			verifier := r.FormValue("code_verifier")
			require.NotEmpty(t, verifier)

			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			assert.Equal(t, expectedChallenge, gotChallenge, "PKCE S256 challenge must match verifier")

			idToken := signTestIDToken(t, privKey, map[string]any{
				"iss":   "https://zitadel.test",
				"aud":   "compliance-bff",
				"sub":   "user:alice",
				"nonce": nonceToSign,
				"iat":   now.Unix(),
				"exp":   now.Add(10 * time.Minute).Unix(),
				"urn:zitadel:iam:org:project:roles": map[string]any{
					"viewer":      map[string]any{"org1": "zitadel.test"},
					"coordinator": map[string]any{"org1": "zitadel.test"},
					"monitor":     map[string]any{"org1": "zitadel.test"},
				},
			})

			rec := httptest.NewRecorder()
			rec.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(rec).Encode(map[string]any{
				"access_token": "unused-by-browser",
				"token_type":   "Bearer",
				"id_token":     idToken,
			})
			return rec.Result(), nil
		}),
	}

	sessions, err := auth.NewCookieSessionAuthenticator(auth.CookieSessionConfig{
		Secret: testCookieSecret,
		TTL:    15 * time.Minute,
		Now:    func() time.Time { return now },
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sessions.Shutdown() })

	oauth2Cfg := &oauth2.Config{
		ClientID:     "compliance-bff",
		ClientSecret: "bff-secret",
		RedirectURL:  "http://localhost:3000/auth/callback",
		Endpoint: oauth2.Endpoint{
			AuthURL:  "https://zitadel.test/oauth/v2/authorize",
			TokenURL: "https://zitadel.test/oauth/v2/token",
		},
		Scopes: []string{oidc.ScopeOpenID, "profile"},
	}

	verifier := oidc.NewVerifier(
		"https://zitadel.test",
		&oidc.StaticKeySet{PublicKeys: []crypto.PublicKey{privKey.Public()}},
		&oidc.Config{
			ClientID:             "compliance-bff",
			SupportedSigningAlgs: []string{oidc.RS256},
			Now:                  func() time.Time { return now },
		},
	)

	bff := auth.NewBFFHandlerWithComponents(oauth2Cfg, verifier, sessions, idpClient, false, func() time.Time { return now }, nil)
	root := chi.NewRouter()
	root.Mount("/auth", bff.Routes())

	// 1. GET /auth/login sets HttpOnly login_tx cookie and redirects to ZITADEL with PKCE S256.
	recLogin := httptest.NewRecorder()
	root.ServeHTTP(recLogin, httptest.NewRequest(http.MethodGet, "/auth/login?return_to=/participants/A1001?month=2026-10", nil))
	require.Equal(t, http.StatusFound, recLogin.Code)

	loc, err := url.Parse(recLogin.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "S256", loc.Query().Get("code_challenge_method"))
	expectedChallenge = loc.Query().Get("code_challenge")
	issuedNonce = loc.Query().Get("nonce")
	nonceToSign = issuedNonce
	state := loc.Query().Get("state")
	require.NotEmpty(t, expectedChallenge)
	require.NotEmpty(t, issuedNonce)
	require.NotEmpty(t, state)

	loginCookies := recLogin.Result().Cookies()
	require.Len(t, loginCookies, 1)
	loginTxCookie := loginCookies[0]
	assert.Equal(t, "cc_login_tx", loginTxCookie.Name)
	assert.True(t, loginTxCookie.HttpOnly)

	// 2. Callback with state mismatch is rejected with 400.
	recBadState := httptest.NewRecorder()
	reqBadState := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-123&state=wrong-state", nil)
	reqBadState.AddCookie(loginTxCookie)
	root.ServeHTTP(recBadState, reqBadState)
	assert.Equal(t, http.StatusBadRequest, recBadState.Code)

	// 3. Callback with valid state & PKCE sets HttpOnly cc_session cookie and redirects to return_to.
	recCb := httptest.NewRecorder()
	reqCb := httptest.NewRequest(http.MethodGet, "/auth/callback?code=auth-code-123&state="+url.QueryEscape(state), nil)
	reqCb.AddCookie(loginTxCookie)
	root.ServeHTTP(recCb, reqCb)
	require.Equal(t, http.StatusFound, recCb.Code)
	assert.Equal(t, "/participants/A1001?month=2026-10", recCb.Header().Get("Location"))

	var sessionCookie *http.Cookie
	for _, c := range recCb.Result().Cookies() {
		if c.Name == auth.DefaultSessionCookieName {
			sessionCookie = c
		}
	}
	require.NotNil(t, sessionCookie)
	assert.True(t, sessionCookie.HttpOnly)

	// 4. GET /auth/me authenticates locally from cc_session cookie.
	recMe := httptest.NewRecorder()
	reqMe := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	reqMe.AddCookie(sessionCookie)
	root.ServeHTTP(recMe, reqMe)
	require.Equal(t, http.StatusOK, recMe.Code)

	var meBody map[string]any
	require.NoError(t, json.Unmarshal(recMe.Body.Bytes(), &meBody))
	assert.Equal(t, true, meBody["authenticated"])
	assert.Equal(t, "user:alice", meBody["subject"])
	assert.Equal(t, "coordinator", meBody["role"])
	perms, ok := meBody["permissions"].(map[string]any)
	require.True(t, ok, "GET /auth/me must include permissions object")
	assert.Equal(t, true, perms["canSwitchParticipants"])

	// 4b. Participant role receives canSwitchParticipants: false (fail-closed UI hint).
	recPartCookie := httptest.NewRecorder()
	require.NoError(t, sessions.WriteSession(recPartCookie, auth.Principal{Subject: "user:p1001", Role: "participant"}))
	recPartMe := httptest.NewRecorder()
	reqPartMe := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	reqPartMe.AddCookie(recPartCookie.Result().Cookies()[0])
	root.ServeHTTP(recPartMe, reqPartMe)
	require.Equal(t, http.StatusOK, recPartMe.Code)
	var partMeBody map[string]any
	require.NoError(t, json.Unmarshal(recPartMe.Body.Bytes(), &partMeBody))
	partPerms, ok := partMeBody["permissions"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, false, partPerms["canSwitchParticipants"])

	// 5. Cross-site, headerless, and cross-origin POST /auth/logout are all rejected (fail-closed CSRF).
	for _, tc := range []struct {
		name         string
		secFetchSite string
		origin       string
	}{
		{name: "cross-site Sec-Fetch-Site", secFetchSite: "cross-site"},
		{name: "missing both Sec-Fetch-Site and Origin"},
		{name: "mismatched Origin without Sec-Fetch-Site", origin: "https://evil.example"},
	} {
		recCSRF := httptest.NewRecorder()
		reqCSRF := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
		if tc.secFetchSite != "" {
			reqCSRF.Header.Set("Sec-Fetch-Site", tc.secFetchSite)
		}
		if tc.origin != "" {
			reqCSRF.Header.Set("Origin", tc.origin)
		}
		root.ServeHTTP(recCSRF, reqCSRF)
		assert.Equal(t, http.StatusForbidden, recCSRF.Code, tc.name)
	}

	// 5b. Same-origin Origin header fallback (browsers without Sec-Fetch-Site) is allowed.
	recOriginOK := httptest.NewRecorder()
	reqOriginOK := httptest.NewRequest(http.MethodPost, "http://example.com/auth/logout", nil)
	reqOriginOK.Header.Set("Origin", "http://example.com")
	root.ServeHTTP(recOriginOK, reqOriginOK)
	require.Equal(t, http.StatusOK, recOriginOK.Code)

	// 6. Same-origin POST /auth/logout succeeds, clears cc_session, and revokes the session ID server-side.
	recLogout := httptest.NewRecorder()
	reqLogout := httptest.NewRequest(http.MethodPost, "/auth/logout", nil)
	reqLogout.Header.Set("Sec-Fetch-Site", "same-origin")
	reqLogout.AddCookie(sessionCookie)
	root.ServeHTTP(recLogout, reqLogout)
	require.Equal(t, http.StatusOK, recLogout.Code)
	require.Len(t, recLogout.Result().Cookies(), 1)
	assert.Equal(t, -1, recLogout.Result().Cookies()[0].MaxAge)

	// 7. Replaying the logged-out cc_session cookie is rejected by the server-side revocation denylist.
	recReplayed := httptest.NewRecorder()
	reqReplayed := httptest.NewRequest(http.MethodGet, "/auth/me", nil)
	reqReplayed.AddCookie(sessionCookie)
	root.ServeHTTP(recReplayed, reqReplayed)
	assert.Equal(t, http.StatusUnauthorized, recReplayed.Code)
}

func TestBFFHandler_OpenRedirectSanitization(t *testing.T) {
	t.Parallel()

	sessions, err := auth.NewCookieSessionAuthenticator(auth.CookieSessionConfig{Secret: testCookieSecret})
	require.NoError(t, err)
	t.Cleanup(func() { _ = sessions.Shutdown() })

	oauth2Cfg := &oauth2.Config{
		ClientID:    "compliance-bff",
		RedirectURL: "http://localhost:3000/auth/callback",
		Endpoint:    oauth2.Endpoint{AuthURL: "https://zitadel.test/authorize"},
	}
	bff := auth.NewBFFHandlerWithComponents(oauth2Cfg, nil, sessions, nil, false, nil, nil)
	root := chi.NewRouter()
	root.Mount("/auth", bff.Routes())

	for _, evil := range []string{"https://evil.example/steal", "//evil.example/steal", `/\evil.example`} {
		rec := httptest.NewRecorder()
		root.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/auth/login?return_to="+url.QueryEscape(evil), nil))
		require.Equal(t, http.StatusFound, rec.Code)

		cookies := rec.Result().Cookies()
		require.Len(t, cookies, 1)
		var tx struct {
			ReturnTo string `json:"returnTo"`
		}
		require.NoError(t, sessions.Codec().Open("cc_login_tx", cookies[0].Value, &tx))
		assert.Equal(t, "/", tx.ReturnTo, "evil return_to %q must sanitize to /", evil)
	}
}
