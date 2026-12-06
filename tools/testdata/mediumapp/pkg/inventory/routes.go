package inventory

import (
	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Check(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "in_stock"}, nil
}

func Reserve(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "reserved"}, nil
}

func CheckRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "inventory.check", Path: "/api/tenants/{tenantId}/inventory", Permission: "inventory:read"}, Check)
}

func ReserveRoute() goort.Route {
	return goort.TenantPut(goort.TenantSpec{ID: "inventory.reserve", Path: "/api/tenants/{tenantId}/inventory", Permission: "inventory:write"}, Reserve)
}
