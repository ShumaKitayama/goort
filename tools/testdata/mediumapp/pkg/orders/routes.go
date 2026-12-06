package orders

import (
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func List(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "list"}, nil
}

func Create(goort.TenantContext, dto.ContactIn) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "created"}, nil
}

func Cancel(goort.TenantContext, dto.TenantPath) (goort.NoContent, error) {
	return goort.NoContent{}, nil
}

func ListRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "orders.list", Path: "/api/tenants/{tenantId}/orders", Permission: "orders:read"}, List)
}

func CreateRoute() goort.Route {
	return goort.TenantPost(goort.TenantSpec{ID: "orders.create", Path: "/api/tenants/{tenantId}/orders", Permission: "orders:create", Status: http.StatusCreated}, Create)
}

func CancelRoute() goort.Route {
	return goort.TenantDelete(goort.TenantSpec{ID: "orders.cancel", Path: "/api/tenants/{tenantId}/orders", Permission: "orders:cancel", Status: http.StatusNoContent}, Cancel)
}
