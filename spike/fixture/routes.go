package fixture

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
)

const (
	TenantAlphaID = "11111111-1111-4111-8111-111111111111"
	TenantBetaID  = "22222222-2222-4222-8222-222222222222"

	TokenValidAlpha  = "Bearer valid-alpha-orders-create"
	TokenReadOnly    = "Bearer valid-alpha-readonly"
	TokenOtherTenant = "Bearer valid-beta-orders-create"
)

var (
	ErrUnauthenticated = errors.New("unauthenticated")
	ErrForbidden       = errors.New("forbidden")
)

// Counters independently tracks execution order across boundary layers.
type Counters struct {
	AuthCalls    atomic.Int64
	AuthzCalls   atomic.Int64
	DecodeCalls  atomic.Int64
	HandlerCalls atomic.Int64
	SideEffects  atomic.Int64
}

func (c *Counters) Reset() {
	c.AuthCalls.Store(0)
	c.AuthzCalls.Store(0)
	c.DecodeCalls.Store(0)
	c.HandlerCalls.Store(0)
	c.SideEffects.Store(0)
}

// MockAuthProvider simulates external Authenticator & Authorizer dependencies.
type MockAuthProvider struct {
	Counters *Counters
}

func (p *MockAuthProvider) Authenticate(r *http.Request) (AuthContext, error) {
	if p.Counters != nil {
		p.Counters.AuthCalls.Add(1)
	}
	authz := r.Header.Get("Authorization")
	switch authz {
	case TokenValidAlpha:
		return AuthContext{
			base:      r.Context(),
			principal: "user-alpha",
			tenantID:  TenantAlphaID,
			perms:     map[string]bool{"orders:create": true},
			valid:     true,
		}, nil
	case TokenReadOnly:
		return AuthContext{
			base:      r.Context(),
			principal: "user-readonly",
			tenantID:  TenantAlphaID,
			perms:     map[string]bool{"orders:read": true},
			valid:     true,
		}, nil
	case TokenOtherTenant:
		return AuthContext{
			base:      r.Context(),
			principal: "user-beta",
			tenantID:  TenantBetaID,
			perms:     map[string]bool{"orders:create": true},
			valid:     true,
		}, nil
	default:
		return AuthContext{}, ErrUnauthenticated
	}
}

func (p *MockAuthProvider) AuthorizeTenant(auth AuthContext, tenantID string, permission string) (TenantContext, error) {
	if p.Counters != nil {
		p.Counters.AuthzCalls.Add(1)
	}
	if !auth.Valid() {
		return TenantContext{}, ErrUnauthenticated
	}
	if auth.tenantID != tenantID {
		return TenantContext{}, ErrForbidden
	}
	if permission != "" && !auth.perms[permission] {
		return TenantContext{}, ErrForbidden
	}
	return TenantContext{
		base:       auth.base,
		principal:  auth.principal,
		tenantID:   tenantID,
		permission: permission,
		valid:      true,
	}, nil
}

// Handlers implements the 3 canonical Phase 0 verification routes.
type Handlers struct {
	Counters *Counters
}

func (h *Handlers) Health(ctx context.Context, _ EmptyInput) (HealthOutput, error) {
	if h.Counters != nil {
		h.Counters.HandlerCalls.Add(1)
	}
	return HealthOutput{Status: "ok"}, nil
}

func (h *Handlers) Me(ctx AuthContext, _ EmptyInput) (MeOutput, error) {
	if h.Counters != nil {
		h.Counters.HandlerCalls.Add(1)
	}
	if !ctx.Valid() {
		return MeOutput{}, errors.New("invalid AuthContext")
	}
	return MeOutput{Subject: ctx.Principal()}, nil
}

func (h *Handlers) CreateOrder(ctx TenantContext, in CreateOrderInput) (CreateOrderOutput, error) {
	if h.Counters != nil {
		h.Counters.HandlerCalls.Add(1)
	}
	if !ctx.Valid() {
		return CreateOrderOutput{}, errors.New("invalid TenantContext")
	}
	if in.Body.Note != nil {
		note := *in.Body.Note
		switch {
		case note == "trigger:out_of_stock":
			return CreateOrderOutput{}, Fail(ErrOutOfStock)
		case strings.HasPrefix(note, "trigger:error:"):
			secret := strings.TrimPrefix(note, "trigger:error:")
			return CreateOrderOutput{}, fmt.Errorf("internal db failure for %s", secret)
		case strings.HasPrefix(note, "trigger:panic:"):
			secret := strings.TrimPrefix(note, "trigger:panic:")
			panic("unexpected handler panic: " + secret)
		case note == "trigger:slow":
			<-ctx.Done()
			return CreateOrderOutput{}, ctx.Err()
		}
	}

	if h.Counters != nil && !in.Query.DryRun {
		h.Counters.SideEffects.Add(1)
	}
	status := "CREATED"
	if in.Query.DryRun {
		status = "DRY_RUN"
	}
	return CreateOrderOutput{
		OrderID:      "ord-001",
		AmountMicros: in.Body.AmountMicros,
		Note:         in.Body.Note,
		Status:       status,
	}, nil
}

// Routes returns the canonical 3-route catalog analyzed by internal/analyzer.
func Routes(h *Handlers) []Route {
	return []Route{
		PublicGet(
			PublicSpec{
				ID:      "health.get",
				Path:    "/api/health",
				Profile: InteractiveRead,
				Status:  http.StatusOK,
			},
			h.Health,
		),
		AuthGet(
			AuthSpec{
				ID:      "me.get",
				Path:    "/api/me",
				Profile: InteractiveRead,
				Status:  http.StatusOK,
			},
			h.Me,
		),
		TenantPost(
			TenantSpec{
				ID:         "orders.create",
				Path:       "/api/tenants/{tenantId}/orders",
				Permission: "orders:create",
				Profile:    InteractiveWrite,
				Status:     http.StatusCreated,
				Errors: []ErrorSpec{
					{
						Code:   ErrOutOfStock,
						Status: http.StatusConflict,
						Type:   "https://example.com/problems/out-of-stock",
						Title:  "Product is out of stock",
					},
				},
			},
			h.CreateOrder,
		),
	}
}
