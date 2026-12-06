package users

import (
	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Me(goort.AuthContext, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "me"}, nil
}

func Get(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "user"}, nil
}

func MeRoute() goort.Route {
	return goort.AuthGet(goort.AuthSpec{ID: "users.me", Path: "/api/users/me"}, Me)
}

func GetRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "users.get", Path: "/api/tenants/{tenantId}/users", Permission: "users:read"}, Get)
}
