// Package fixtureauth provides synthetic, fixture-only authentication and
// authorization for the P1b-2a developer example.
//
// WARNING: UNSUITABLE FOR PRODUCTION. Tokens, cookie values, and user tables
// are deterministic local test fixtures only.
package fixtureauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort"
)

// Mode selects the explicit authentication transport profile.
type Mode string

const (
	ModeBearer Mode = "bearer"
	ModeCookie Mode = "cookie"

	SessionCookieName = "goort_session"

	// Synthetic fixture tokens (UNSUITABLE FOR PRODUCTION).
	TokenAlphaWriter = "fixture-token-alpha-writer"
	TokenAlphaReader = "fixture-token-alpha-reader"
	TokenBetaWriter  = "fixture-token-beta-writer"
)

type fixtureUser struct {
	Principal   string
	TenantID    string
	Permissions []string
	Token       string
}

var defaultUsers = []fixtureUser{
	{
		Principal:   "alpha-writer",
		TenantID:    "tenant-alpha",
		Permissions: []string{"tasks:read", "tasks:write"},
		Token:       TokenAlphaWriter,
	},
	{
		Principal:   "alpha-reader",
		TenantID:    "tenant-alpha",
		Permissions: []string{"tasks:read"},
		Token:       TokenAlphaReader,
	},
	{
		Principal:   "beta-writer",
		TenantID:    "tenant-beta",
		Permissions: []string{"tasks:read", "tasks:write"},
		Token:       TokenBetaWriter,
	},
}

// Provider implements goort.Authenticator and goort.Authorizer for one explicit profile.
type Provider struct {
	mode           Mode
	secretSentinel string
}

// NewProvider creates a fixture auth provider bound to ModeBearer or ModeCookie.
// secretSentinel is kept server-side only (used to test DEV-05a non-leakage).
func NewProvider(mode Mode, secretSentinel string) (*Provider, error) {
	if mode != ModeBearer && mode != ModeCookie {
		return nil, errors.New("fixtureauth: mode must be 'bearer' or 'cookie'")
	}
	return &Provider{
		mode:           mode,
		secretSentinel: secretSentinel,
	}, nil
}

// Mode returns the configured authentication mode.
func (p *Provider) Mode() Mode {
	return p.mode
}

// LookupToken resolves a synthetic fixture token into a user record.
func (p *Provider) LookupToken(token string) (string, string, []string, bool) {
	for _, u := range defaultUsers {
		if subtle.ConstantTimeCompare([]byte(token), []byte(u.Token)) == 1 {
			return u.Principal, u.TenantID, slices.Clone(u.Permissions), true
		}
	}
	return "", "", nil, false
}

// Authenticate validates credentials strictly from the configured transport (never inferred).
func (p *Provider) Authenticate(r *http.Request) (goort.Identity, error) {
	var token string
	switch p.mode {
	case ModeBearer:
		authz := strings.TrimSpace(r.Header.Get("Authorization"))
		rest, ok := strings.CutPrefix(authz, "Bearer ")
		if !ok || strings.TrimSpace(rest) == "" {
			return goort.Identity{}, errors.New("missing bearer token")
		}
		token = strings.TrimSpace(rest)
	case ModeCookie:
		c, err := r.Cookie(SessionCookieName)
		if err != nil || strings.TrimSpace(c.Value) == "" {
			return goort.Identity{}, errors.New("missing session cookie")
		}
		token = strings.TrimSpace(c.Value)
	default:
		return goort.Identity{}, errors.New("unsupported auth mode")
	}

	principal, _, _, ok := p.LookupToken(token)
	if !ok {
		return goort.Identity{}, errors.New("invalid fixture credential")
	}
	// Never expose p.secretSentinel in Identity or errors.
	_ = p.secretSentinel
	return goort.Identity{Principal: principal}, nil
}

// AuthorizeAuth validates authenticated non-tenant access.
func (p *Provider) AuthorizeAuth(_ context.Context, id goort.Identity, _ string) error {
	for _, u := range defaultUsers {
		if u.Principal == id.Principal {
			return nil
		}
	}
	return errors.New("unknown principal")
}

// AuthorizeTenant enforces both tenant membership and permission.
func (p *Provider) AuthorizeTenant(_ context.Context, id goort.Identity, tenantID, permission string) error {
	for _, u := range defaultUsers {
		if u.Principal != id.Principal {
			continue
		}
		if u.TenantID != tenantID {
			return errors.New("cross-tenant access denied")
		}
		if slices.Contains(u.Permissions, permission) {
			return nil
		}
		return errors.New("insufficient tenant permission")
	}
	return errors.New("unknown principal")
}
