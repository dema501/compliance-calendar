package auth

import "context"

// ParticipantResource is the subset of a participant an authorization decision needs.
type ParticipantResource struct {
	StudyID       string
	ParticipantID string
	Site          string
}

// Authorizer makes resource-level access decisions after authentication (e.g. OpenFGA or SpiceDB).
// Implementations must fail closed: a zero Principal or backend error must deny access.
type Authorizer interface {
	CanViewStudy(ctx context.Context, p Principal, studyID string) bool
	CanViewParticipant(ctx context.Context, p Principal, res ParticipantResource) bool
}

// AllowAll permits every request. It is used only when authentication is disabled.
type AllowAll struct{}

// Compile-time check that AllowAll implements Authorizer.
var _ Authorizer = AllowAll{}

// CanViewStudy always returns true.
func (AllowAll) CanViewStudy(context.Context, Principal, string) bool { return true }

// CanViewParticipant always returns true.
func (AllowAll) CanViewParticipant(context.Context, Principal, ParticipantResource) bool { return true }

// DenyAll rejects every request. Useful as a fail-closed fallback and in tests.
type DenyAll struct{}

// Compile-time check that DenyAll implements Authorizer.
var _ Authorizer = DenyAll{}

// CanViewStudy always returns false.
func (DenyAll) CanViewStudy(context.Context, Principal, string) bool { return false }

// CanViewParticipant always returns false.
func (DenyAll) CanViewParticipant(context.Context, Principal, ParticipantResource) bool { return false }
