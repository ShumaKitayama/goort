package dto

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/shared/types"
)

type StubAuth struct{}

func (StubAuth) Authenticate(*http.Request) (goort.Identity, error) {
	return goort.Identity{Principal: "u1"}, nil
}
func (StubAuth) AuthorizeAuth(context.Context, goort.Identity, string) error           { return nil }
func (StubAuth) AuthorizeTenant(context.Context, goort.Identity, string, string) error { return nil }

type ItemInput struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Query struct {
		Query string `query:"q"`
	}
	Body struct {
		Name   string                  `json:"name" goort:"required,min=1,max=64"`
		Secret goort.Sensitive[string] `json:"secret"`
	}
}

type ItemOutput struct {
	ID   string          `json:"id"`
	Name string          `json:"name"`
	Meta types.AuditMeta `json:"meta"`
}

type PublicPingOutput struct {
	OK bool `json:"ok"`
}
