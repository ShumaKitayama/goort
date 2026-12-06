package catalog

import (
	"context"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func List(context.Context, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "catalog"}, nil
}

func Item(context.Context, dto.TenantPath) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "item"}, nil
}

func ListRoute() goort.Route {
	return goort.PublicGet(goort.PublicSpec{ID: "catalog.list", Path: "/api/catalog"}, List)
}

func ItemRoute() goort.Route {
	return goort.PublicGet(goort.PublicSpec{ID: "catalog.item", Path: "/api/catalog/{tenantId}"}, Item)
}
