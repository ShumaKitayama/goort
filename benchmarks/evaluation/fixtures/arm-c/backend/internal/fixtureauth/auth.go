// Package fixtureauth provides synthetic, fixture-only bearer authentication
// and tenant authorization for evaluation starter repositories.
//
// WARNING: UNSUITABLE FOR PRODUCTION. Tokens and user records are static
// local test fixtures only.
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

const (
	// Synthetic fixture bearer tokens (UNSUITABLE FOR PRODUCTION).
	TokenAlphaReader  = "fixture-token-alpha-reader"
	TokenBetaReader   = "fixture-token-beta-reader"
	TokenAlphaLimited = "fixture-token-alpha-limited"
)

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

// Provider implements goort.Authenticator and goort.Authorizer for synthetic bearer fixtures.
type Provider struct {
	secretSentinel string
}

// NewProvider creates a fixture auth provider. secretSentinel is retained
// server-side only to verify non-leakage in negative tests.
func NewProvider(secretSentinel string) *Provider {
	return &Provider{secretSentinel: secretSentinel}
}

// Authenticate validates the synthetic Bearer token on the incoming HTTP request.
func (p *Provider) Authenticate(r *http.Request) (goort.Identity, error) {
	rest, ok := strings.CutPrefix(strings.TrimSpace(r.Header.Get("Authorization")), "Bearer ")
	if !ok {
		return goort.Identity{}, errors.New("missing bearer token")
	}
	token := strings.TrimSpace(rest)
	if token == "" {
		return goort.Identity{}, errors.New("empty bearer token")
	}
	for _, u := range defaultUsers {
		if subtle.ConstantTimeCompare([]byte(token), []byte(u.Token)) == 1 {
			_ = p.secretSentinel
			return goort.Identity{Principal: u.Principal}, nil
		}
	}
	return goort.Identity{}, errors.New("invalid bearer token")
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

// AuthorizeTenant enforces both tenant membership and required permission.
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
