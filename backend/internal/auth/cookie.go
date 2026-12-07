package auth

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/samber/hot"
)

const (
	// DefaultSessionCookieName is the first-party HttpOnly BFF session cookie.
	DefaultSessionCookieName = "cc_session"
	// DefaultSessionTTL bounds how long a locally-verified BFF cookie stays valid.
	DefaultSessionTTL = 15 * time.Minute

	minCookieSecretBytes = 32
	maxCookieValueBytes  = 4096
	revokedCacheCapacity = 50_000
)

type sessionPayload struct {
	SID  string `json:"sid"`
	Sub  string `json:"sub"`
	Role string `json:"role,omitempty"`
	Iat  int64  `json:"iat"`
	Exp  int64  `json:"exp"`
}

// CookieCodec seals and opens small JSON payloads using AES-256-GCM with AAD bound
// to the cookie name so cookies of different purposes (e.g. login_tx vs cc_session)
// cannot be substituted for each other.
type CookieCodec struct {
	aead cipher.AEAD
}

// NewCookieCodec derives a 256-bit AES-GCM key from secret (must be >= 32 bytes).
func NewCookieCodec(secret string) (*CookieCodec, error) {
	if len(secret) < minCookieSecretBytes {
		return nil, fmt.Errorf("cookie secret must be at least %d bytes", minCookieSecretBytes)
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, fmt.Errorf("init AES cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("init GCM: %w", err)
	}
	return &CookieCodec{aead: aead}, nil
}

// Seal marshals v to JSON and encrypts it with a fresh random nonce and AAD=purpose.
func (c *CookieCodec) Seal(purpose string, v any) (string, error) {
	plain, err := json.Marshal(v)
	if err != nil {
		return "", fmt.Errorf("marshal cookie payload: %w", err)
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate nonce: %w", err)
	}
	sealed := c.aead.Seal(nonce, nonce, plain, []byte(purpose))
	return base64.RawURLEncoding.EncodeToString(sealed), nil
}

// Open decrypts and unmarshals a cookie value sealed with the same purpose.
func (c *CookieCodec) Open(purpose, value string, dst any) error {
	if len(value) == 0 || len(value) > maxCookieValueBytes {
		return ErrUnauthenticated
	}
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return ErrUnauthenticated
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) <= nonceSize {
		return ErrUnauthenticated
	}
	plain, err := c.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], []byte(purpose))
	if err != nil {
		return ErrUnauthenticated
	}
	if err := json.Unmarshal(plain, dst); err != nil {
		return ErrUnauthenticated
	}
	return nil
}

// CookieSessionConfig configures the zero-DB AEAD HttpOnly cookie authenticator.
type CookieSessionConfig struct {
	CookieName string
	Secret     string
	TTL        time.Duration
	Secure     bool
	Now        func() time.Time
}

// CookieSessionAuthenticator authenticates API requests locally in memory (~50us, 0 DB hits)
// by decrypting and validating the AEAD-sealed HttpOnly BFF session cookie, while checking a
// bounded in-memory revocation denylist populated on explicit logout.
type CookieSessionAuthenticator struct {
	codec      *CookieCodec
	cookieName string
	ttl        time.Duration
	secure     bool
	revoked    *hot.HotCache[string, struct{}]
	now        func() time.Time
}

// Compile-time check that *CookieSessionAuthenticator implements Authenticator.
var _ Authenticator = (*CookieSessionAuthenticator)(nil)

// NewCookieSessionAuthenticator builds a CookieSessionAuthenticator.
func NewCookieSessionAuthenticator(conf CookieSessionConfig) (*CookieSessionAuthenticator, error) {
	codec, err := NewCookieCodec(conf.Secret)
	if err != nil {
		return nil, err
	}
	name := conf.CookieName
	if name == "" {
		name = DefaultSessionCookieName
	}
	ttl := conf.TTL
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	nowFn := conf.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	revoked := hot.NewHotCache[string, struct{}](hot.LRU, revokedCacheCapacity).
		WithTTL(ttl).
		WithJanitor().
		Build()

	return &CookieSessionAuthenticator{
		codec:      codec,
		cookieName: name,
		ttl:        ttl,
		secure:     conf.Secure,
		revoked:    revoked,
		now:        nowFn,
	}, nil
}

// Shutdown stops the revocation cache janitor.
func (a *CookieSessionAuthenticator) Shutdown() error {
	if a != nil && a.revoked != nil {
		a.revoked.StopJanitor()
	}
	return nil
}

// Codec exposes the underlying AEAD CookieCodec for auxiliary BFF cookies (e.g. login_tx).
func (a *CookieSessionAuthenticator) Codec() *CookieCodec {
	return a.codec
}

// Authenticate decrypts the HttpOnly session cookie, verifies its expiry and subject,
// and rejects any session ID explicitly revoked on logout.
func (a *CookieSessionAuthenticator) Authenticate(_ context.Context, r *http.Request) (Principal, error) {
	cookie, err := r.Cookie(a.cookieName)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	var payload sessionPayload
	if err := a.codec.Open(a.cookieName, cookie.Value, &payload); err != nil {
		return Principal{}, ErrUnauthenticated
	}
	if payload.Sub == "" || payload.SID == "" {
		return Principal{}, ErrUnauthenticated
	}
	now := a.now().Unix()
	if payload.Exp <= now {
		return Principal{}, fmt.Errorf("%w: session expired", ErrUnauthenticated)
	}
	if a.revoked != nil {
		if _, found, err := a.revoked.Get(payload.SID); err == nil && found {
			return Principal{}, fmt.Errorf("%w: session revoked", ErrUnauthenticated)
		}
	}
	return Principal{
		Subject:   payload.Sub,
		Role:      payload.Role,
		SessionID: payload.SID,
	}, nil
}

// WriteSession seals p with a fresh session ID into an HttpOnly SameSite=Lax cookie on w.
func (a *CookieSessionAuthenticator) WriteSession(w http.ResponseWriter, p Principal) error {
	if p.Subject == "" {
		return errors.New("principal subject is required")
	}
	sid, err := randomToken(16)
	if err != nil {
		return fmt.Errorf("generate session ID: %w", err)
	}
	now := a.now()
	val, err := a.codec.Seal(a.cookieName, sessionPayload{
		SID:  sid,
		Sub:  p.Subject,
		Role: p.Role,
		Iat:  now.Unix(),
		Exp:  now.Add(a.ttl).Unix(),
	})
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName,
		Value:    val,
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(a.ttl.Seconds()),
	})
	return nil
}

// RevokeRequest records the caller's current session ID in the bounded revocation denylist
// so a previously copied cookie cannot be replayed after logout.
func (a *CookieSessionAuthenticator) RevokeRequest(r *http.Request) {
	if a == nil || a.revoked == nil || r == nil {
		return
	}
	cookie, err := r.Cookie(a.cookieName)
	if err != nil {
		return
	}
	var payload sessionPayload
	if err := a.codec.Open(a.cookieName, cookie.Value, &payload); err != nil || payload.SID == "" {
		return
	}
	a.revoked.Set(payload.SID, struct{}{})
}

// ClearSession expires the session cookie on w.
func (a *CookieSessionAuthenticator) ClearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     a.cookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   a.secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}
