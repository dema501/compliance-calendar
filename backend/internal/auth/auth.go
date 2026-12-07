// Package auth defines the minimal authenticated Principal, request-context helpers,
// and the Authorizer interface for resource-level access control.
package auth

import (
	"context"
	"errors"
	"net/http"
)

var (
	// ErrUnauthenticated means the request carried no valid authenticated session.
	ErrUnauthenticated = errors.New("unauthenticated request")
)

// Principal is the minimal authenticated caller identity carried on the request context.
// Fine-grained study/site permissions are never embedded here; they are evaluated by Authorizer.
type Principal struct {
	Subject   string
	Role      string
	SessionID string // opaque per-login session ID (sid) for audit correlation; never a raw cookie/token
}

// Authenticator authenticates an incoming HTTP request (e.g. via an encrypted BFF cookie)
// and returns the caller's minimal Principal.
type Authenticator interface {
	Authenticate(ctx context.Context, r *http.Request) (Principal, error)
}

type principalKey struct{}

// WithPrincipal returns a copy of ctx carrying p.
func WithPrincipal(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, principalKey{}, p)
}

// FromContext returns the Principal stored by WithPrincipal, if any.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(Principal)
	return p, ok
}
