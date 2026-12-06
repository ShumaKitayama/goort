package domain50

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/shared/dto"
)

func Ping(context.Context, goort.NoInput) (dto.PublicPingOutput, error) {
	return dto.PublicPingOutput{OK: true}, nil
}

func Status(goort.AuthContext, goort.NoInput) (dto.PublicPingOutput, error) {
	return dto.PublicPingOutput{OK: true}, nil
}

func Create(_ goort.TenantContext, in dto.ItemInput) (dto.ItemOutput, error) {
	return dto.ItemOutput{ID: in.Path.TenantID, Name: in.Body.Name}, nil
}

func Route1() goort.Route {
	return goort.PublicGet(
		goort.PublicSpec{ID: "domain50.ping", Path: "/api/domain50/ping", Status: http.StatusOK},
		Ping,
	)
}

func Route2() goort.Route {
	return goort.AuthGet(
		goort.AuthSpec{ID: "domain50.status", Path: "/api/domain50/status", Status: http.StatusOK},
		Status,
	)
}

func Route3() goort.Route {
	return goort.TenantPost(
		goort.TenantSpec{ID: "domain50.create", Path: "/api/domain50/tenants/{tenantId}/items", Permission: "domain50:write", Status: http.StatusCreated},
		Create,
	)
}
