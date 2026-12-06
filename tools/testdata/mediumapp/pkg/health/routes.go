package health

import (
	"context"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Live(context.Context, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "live"}, nil
}

func Ready(context.Context, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "ready"}, nil
}

func LiveRoute() goort.Route {
	return goort.PublicGet(goort.PublicSpec{ID: "health.live", Path: "/api/health/live"}, Live)
}

func ReadyRoute() goort.Route {
	return goort.PublicGet(goort.PublicSpec{ID: "health.ready", Path: "/api/health/ready"}, Ready)
}
