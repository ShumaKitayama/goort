package webhooks

import (
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func List(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "webhooks"}, nil
}

func Register(goort.TenantContext, dto.ContactIn) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "registered"}, nil
}

func ListRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "webhooks.list", Path: "/api/tenants/{tenantId}/webhooks", Permission: "webhooks:read"}, List)
}

func RegisterRoute() goort.Route {
	return goort.TenantPost(goort.TenantSpec{ID: "webhooks.register", Path: "/api/tenants/{tenantId}/webhooks", Permission: "webhooks:write", Status: http.StatusCreated}, Register)
}
