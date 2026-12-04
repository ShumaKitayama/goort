package fixture

import (
	"context"
	"time"
)

// AuthContext is an opaque concrete context representing an authenticated principal.
// Its fields are unexported; zero-value AuthContext{} is always invalid.
type AuthContext struct {
	base      context.Context
	principal string
	tenantID  string
	perms     map[string]bool
	valid     bool
}

func (c AuthContext) Valid() bool {
	return c.valid && c.base != nil && c.principal != ""
}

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
// tenant-authorized principal. Its fields are unexported; zero-value TenantContext{} is invalid.
type TenantContext struct {
	base       context.Context
	principal  string
	tenantID   string
	permission string
	valid      bool
}

func (c TenantContext) Valid() bool {
	return c.valid && c.base != nil && c.principal != "" && c.tenantID != "" && c.permission != ""
}

func (c TenantContext) Principal() string {
	if !c.Valid() {
		return ""
	}
	return c.principal
}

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
