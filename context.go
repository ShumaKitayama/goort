package goort

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync/atomic"
	"time"
)

// Identity represents an authenticated principal produced by an Authenticator.
// GOort copies Roles at the authentication boundary so later mutation by the
// provider or by handlers cannot alter an already authorized request.
type Identity struct {
	Principal string
	Roles     []string
}

// Authenticator verifies request credentials and returns an Identity.
type Authenticator interface {
	Authenticate(r *http.Request) (Identity, error)
}

// Authorizer verifies permissions and tenant membership for an authenticated Identity.
type Authorizer interface {
	AuthorizeAuth(ctx context.Context, id Identity, permission string) error
	AuthorizeTenant(ctx context.Context, id Identity, tenantID string, permission string) error
}

var (
	// ErrContextInvalid is returned when a context is zero-valued, revoked (request finished) or cancelled.
	ErrContextInvalid = errors.New("goort: context is not a valid trusted context")
	// ErrContextScopeMismatch is returned when a context belongs to a different operation, tenant or permission.
	ErrContextScopeMismatch = errors.New("goort: context scope does not match the requested scope")
)

// trustState is the per-request lifecycle shared by the contexts created for one handler run.
// It is revoked when the handler returns, so retained copies stop being trusted.
type trustState struct {
	active      atomic.Bool
	operationID string
}

func newTrustState(operationID string) *trustState {
	s := &trustState{operationID: operationID}
	s.active.Store(true)
	return s
}

// AuthContext is an opaque concrete context representing an authenticated principal.
// Zero-value AuthContext{} is invalid. It stops being valid when the request ends or is cancelled.
type AuthContext struct {
	base      context.Context
	principal string
	roles     []string
	st        *trustState
}

func newAuthContext(base context.Context, operationID, principal string, roles []string) (AuthContext, func()) {
	if base == nil || principal == "" {
		return AuthContext{}, func() {}
	}
	st := newTrustState(operationID)
	return AuthContext{base: base, principal: principal, roles: slices.Clone(roles), st: st}, func() { st.active.Store(false) }
}

// Valid reports whether the context is a live, non-cancelled trusted context.
func (c AuthContext) Valid() bool {
	return c.st != nil && c.st.active.Load() && c.base != nil && c.principal != "" && c.base.Err() == nil
}

// Verify checks that the context is live and was issued for operationID.
func (c AuthContext) Verify(operationID string) error {
	if !c.Valid() {
		return ErrContextInvalid
	}
	if c.st.operationID != operationID {
		return ErrContextScopeMismatch
	}
	return nil
}

// Principal returns the authenticated subject identifier, or "" if the context is not valid.
func (c AuthContext) Principal() string {
	if !c.Valid() {
		return ""
	}
	return c.principal
}

// Roles returns a copy of the authenticated roles, or nil if the context is not valid.
func (c AuthContext) Roles() []string {
	if !c.Valid() {
		return nil
	}
	return slices.Clone(c.roles)
}

func (c AuthContext) Deadline() (time.Time, bool) {
	if c.base == nil {
		return time.Time{}, false
	}
	return c.base.Deadline()
}

func (c AuthContext) Done() <-chan struct{} {
	if c.base == nil {
		return nil
	}
	return c.base.Done()
}

func (c AuthContext) Err() error {
	if c.base == nil {
		return context.Canceled
	}
	return c.base.Err()
}

func (c AuthContext) Value(key any) any {
	if c.base == nil {
		return nil
	}
	return c.base.Value(key)
}

// TenantContext is an opaque concrete context representing an authenticated and
// tenant-authorized principal. Zero-value TenantContext{} is invalid.
// It stops being valid when the request ends or is cancelled.
type TenantContext struct {
	base       context.Context
	principal  string
	roles      []string
	tenantID   string
	permission string
	st         *trustState
}

func newTenantContext(base context.Context, operationID, principal string, roles []string, tenantID, permission string) (TenantContext, func()) {
	if base == nil || principal == "" || tenantID == "" || permission == "" {
		return TenantContext{}, func() {}
	}
	st := newTrustState(operationID)
	return TenantContext{base: base, principal: principal, roles: slices.Clone(roles), tenantID: tenantID, permission: permission, st: st},
		func() { st.active.Store(false) }
}

// Valid reports whether the context is a live, non-cancelled trusted context.
func (c TenantContext) Valid() bool {
	return c.st != nil && c.st.active.Load() && c.base != nil && c.principal != "" &&
		c.tenantID != "" && c.permission != "" && c.base.Err() == nil
}

// Verify checks that the context is live and was issued for exactly this operation, tenant and permission.
func (c TenantContext) Verify(operationID, tenantID, permission string) error {
	if !c.Valid() {
		return ErrContextInvalid
	}
	if c.st.operationID != operationID || c.tenantID != tenantID || c.permission != permission {
		return ErrContextScopeMismatch
	}
	return nil
}

// Principal returns the authenticated subject identifier, or "" if the context is not valid.
func (c TenantContext) Principal() string {
	if !c.Valid() {
		return ""
	}
	return c.principal
}

// Roles returns a copy of the authenticated roles, or nil if the context is not valid.
func (c TenantContext) Roles() []string {
	if !c.Valid() {
		return nil
	}
	return slices.Clone(c.roles)
}

// TenantID returns the authorized tenant identifier, or "" if the context is not valid.
func (c TenantContext) TenantID() string {
	if !c.Valid() {
		return ""
	}
	return c.tenantID
}

func (c TenantContext) Deadline() (time.Time, bool) {
	if c.base == nil {
		return time.Time{}, false
	}
	return c.base.Deadline()
}

func (c TenantContext) Done() <-chan struct{} {
	if c.base == nil {
		return nil
	}
	return c.base.Done()
}

func (c TenantContext) Err() error {
	if c.base == nil {
		return context.Canceled
	}
	return c.base.Err()
}

func (c TenantContext) Value(key any) any {
	if c.base == nil {
		return nil
	}
	return c.base.Value(key)
}
