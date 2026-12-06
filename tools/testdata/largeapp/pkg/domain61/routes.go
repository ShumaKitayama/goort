package domain61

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
		goort.PublicSpec{ID: "domain61.ping", Path: "/api/domain61/ping", Status: http.StatusOK},
		Ping,
	)
}

func Route2() goort.Route {
	return goort.AuthGet(
		goort.AuthSpec{ID: "domain61.status", Path: "/api/domain61/status", Status: http.StatusOK},
		Status,
	)
}

func Route3() goort.Route {
	return goort.TenantPost(
		goort.TenantSpec{ID: "domain61.create", Path: "/api/domain61/tenants/{tenantId}/items", Permission: "domain61:write", Status: http.StatusCreated},
		Create,
	)
}
