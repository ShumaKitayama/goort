package admin

import (
	"context"

	g "github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func UsersGet(g.AuthContext, g.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "admin-users"}, nil
}

func TenantsList(g.AuthContext, g.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "tenants"}, nil
}

func ConfigGet(g.AuthContext, g.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "config"}, nil
}

func ConfigPatch(g.AuthContext, g.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "patched"}, nil
}

func OrphanDebug(context.Context, g.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "orphan"}, nil
}

func UsersGetRoute() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "users.get", Path: "/admin/users", Permission: "admin:read"}, UsersGet)
}

func TenantsListRoute() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "admin.tenants", Path: "/admin/tenants", Permission: "admin:read"}, TenantsList)
}

func ConfigGetRoute() g.Route {
	return g.AuthGet(g.AuthSpec{ID: "admin.config", Path: "/admin/config", Permission: "admin:read"}, ConfigGet)
}

func ConfigPatchRoute() g.Route {
	return g.AuthPatch(g.AuthSpec{ID: "admin.config_patch", Path: "/admin/config", Permission: "admin:write"}, ConfigPatch)
}

// OrphanRoute is intentionally not wired into any goort.New entrypoint.
func OrphanRoute() g.Route {
	return g.PublicGet(g.PublicSpec{ID: "orphan.debug", Path: "/debug/orphan"}, OrphanDebug)
}
