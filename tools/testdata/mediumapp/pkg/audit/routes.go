package audit

import (
	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Events(goort.TenantContext, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "events"}, nil
}

func Summary(goort.AuthContext, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "summary"}, nil
}

func EventsRoute() goort.Route {
	return goort.TenantGet(goort.TenantSpec{ID: "audit.events", Path: "/api/tenants/{tenantId}/audit", Permission: "audit:read"}, Events)
}

func SummaryRoute() goort.Route {
	return goort.AuthGet(goort.AuthSpec{ID: "audit.summary", Path: "/api/audit/summary"}, Summary)
}
