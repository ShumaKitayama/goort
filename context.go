package goort

import (
	"context"
	"net/http"
	"time"
)

// Identity represents an authenticated principal produced by an Authenticator.
type Identity struct {
	Principal string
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

// AuthContext is an opaque concrete context representing an authenticated principal.
// Zero-value AuthContext{} is invalid and rejected by route boundaries.
type AuthContext struct {
	base      context.Context
	principal string
	valid     bool
}

func newAuthContext(base context.Context, principal string) AuthContext {
	if base == nil || principal == "" {
		return AuthContext{}
	}
	return AuthContext{
		base:      base,
		principal: principal,
		valid:     true,
	}
}

// Valid reports whether AuthContext was constructed from a verified authentication boundary.
func (c AuthContext) Valid() bool {
	return c.valid && c.base != nil && c.principal != ""
}

// Principal returns the authenticated subject identifier, or "" if invalid.
func (c AuthContext) Principal() string {
	if !c.Valid() {
		return ""
	}
	return c.principal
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
type TenantContext struct {
	base       context.Context
	principal  string
	tenantID   string
	permission string
	valid      bool
}

func newTenantContext(base context.Context, principal, tenantID, permission string) TenantContext {
	if base == nil || principal == "" || tenantID == "" || permission == "" {
		return TenantContext{}
	}
	return TenantContext{
		base:       base,
		principal:  principal,
		tenantID:   tenantID,
		permission: permission,
		valid:      true,
	}
}

// Valid reports whether TenantContext was constructed from a verified tenant authorization boundary.
func (c TenantContext) Valid() bool {
	return c.valid && c.base != nil && c.principal != "" && c.tenantID != "" && c.permission != ""
}

// Principal returns the authenticated subject identifier, or "" if invalid.
func (c TenantContext) Principal() string {
	if !c.Valid() {
		return ""
	}
	return c.principal
}

// TenantID returns the authorized tenant identifier, or "" if invalid.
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
