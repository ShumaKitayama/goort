// Package fixtureauth provides synthetic, fixture-only bearer authentication
// and tenant authorization for evaluation starter repositories.
//
// WARNING: UNSUITABLE FOR PRODUCTION. Tokens and user records are static
// local test fixtures only.
package fixtureauth

import (
	"crypto/subtle"
	"errors"
	"slices"
	"strings"
)

const (
	// Synthetic fixture bearer tokens (UNSUITABLE FOR PRODUCTION).
	TokenAlphaReader  = "fixture-token-alpha-reader"
	TokenBetaReader   = "fixture-token-beta-reader"
	TokenAlphaLimited = "fixture-token-alpha-limited"
)

// Identity represents an authenticated synthetic principal.
type Identity struct {
	Principal string
}

type fixtureUser struct {
	Principal   string
	TenantID    string
	Permissions []string
	Token       string
}

var defaultUsers = []fixtureUser{
	{
		Principal:   "alpha-reader",
		TenantID:    "tenant-alpha",
		Permissions: []string{"tasks:read"},
		Token:       TokenAlphaReader,
	},
	{
		Principal:   "beta-reader",
		TenantID:    "tenant-beta",
		Permissions: []string{"tasks:read"},
		Token:       TokenBetaReader,
	},
	{
		Principal:   "alpha-limited",
		TenantID:    "tenant-alpha",
		Permissions: []string{},
		Token:       TokenAlphaLimited,
	},
}

// Provider validates synthetic bearer tokens and tenant permissions.
type Provider struct {
	secretSentinel string
}

// NewProvider creates a fixture auth provider. secretSentinel is retained
// server-side only to verify non-leakage in negative tests.
func NewProvider(secretSentinel string) *Provider {
	return &Provider{secretSentinel: secretSentinel}
}

// AuthenticateBearer validates an HTTP Authorization header value.
func (p *Provider) AuthenticateBearer(authHeader string) (Identity, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(authHeader), "Bearer ")
	if !ok {
		return Identity{}, errors.New("missing bearer token")
	}
	token := strings.TrimSpace(rest)
	if token == "" {
		return Identity{}, errors.New("empty bearer token")
	}
	for _, u := range defaultUsers {
		if subtle.ConstantTimeCompare([]byte(token), []byte(u.Token)) == 1 {
			_ = p.secretSentinel
			return Identity{Principal: u.Principal}, nil
		}
	}
	return Identity{}, errors.New("invalid bearer token")
}

// AuthorizeTenant verifies tenant membership and required permission.
func (p *Provider) AuthorizeTenant(id Identity, tenantID, permission string) error {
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
