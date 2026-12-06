package app2

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain33"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain34"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain35"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain36"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain37"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain38"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain39"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain40"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain41"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain42"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain43"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain44"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain45"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain46"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain47"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain48"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain49"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain50"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain51"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain52"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain53"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain54"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain55"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain56"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain57"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain58"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain59"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain60"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain61"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain62"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain63"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain64"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/shared/dto"
)

func LocalPing(context.Context, goort.NoInput) (dto.PublicPingOutput, error) {
	return dto.PublicPingOutput{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	auth := dto.StubAuth{}
	return goort.New(
		goort.Options{
			AppID:          "app-beta",
			Authenticator:  auth,
			Authorizer:     auth,
			TrustedOrigins: []string{"https://app.example.test"},
		},
		goort.PublicGet(
			goort.PublicSpec{ID: "app2.local1", Path: "/api/app2/local1", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app2.local2", Path: "/api/app2/local2", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app2.local3", Path: "/api/app2/local3", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app2.local4", Path: "/api/app2/local4", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app2.local5", Path: "/api/app2/local5", Status: http.StatusOK},
			LocalPing,
		),
		domain33.Route1(),
		domain33.Route2(),
		domain33.Route3(),
		domain34.Route1(),
		domain34.Route2(),
		domain34.Route3(),
		domain35.Route1(),
		domain35.Route2(),
		domain35.Route3(),
		domain36.Route1(),
		domain36.Route2(),
		domain36.Route3(),
		domain37.Route1(),
		domain37.Route2(),
		domain37.Route3(),
		domain38.Route1(),
		domain38.Route2(),
		domain38.Route3(),
		domain39.Route1(),
		domain39.Route2(),
		domain39.Route3(),
		domain40.Route1(),
		domain40.Route2(),
		domain40.Route3(),
		domain41.Route1(),
		domain41.Route2(),
		domain41.Route3(),
		domain42.Route1(),
		domain42.Route2(),
		domain42.Route3(),
		domain43.Route1(),
		domain43.Route2(),
		domain43.Route3(),
		domain44.Route1(),
		domain44.Route2(),
		domain44.Route3(),
		domain45.Route1(),
		domain45.Route2(),
		domain45.Route3(),
		domain46.Route1(),
		domain46.Route2(),
		domain46.Route3(),
		domain47.Route1(),
		domain47.Route2(),
		domain47.Route3(),
		domain48.Route1(),
		domain48.Route2(),
		domain48.Route3(),
		domain49.Route1(),
		domain49.Route2(),
		domain49.Route3(),
		domain50.Route1(),
		domain50.Route2(),
		domain50.Route3(),
		domain51.Route1(),
		domain51.Route2(),
		domain51.Route3(),
		domain52.Route1(),
		domain52.Route2(),
		domain52.Route3(),
		domain53.Route1(),
		domain53.Route2(),
		domain53.Route3(),
		domain54.Route1(),
		domain54.Route2(),
		domain54.Route3(),
		domain55.Route1(),
		domain55.Route2(),
		domain55.Route3(),
		domain56.Route1(),
		domain56.Route2(),
		domain56.Route3(),
		domain57.Route1(),
		domain57.Route2(),
		domain57.Route3(),
		domain58.Route1(),
		domain58.Route2(),
		domain58.Route3(),
		domain59.Route1(),
		domain59.Route2(),
		domain59.Route3(),
		domain60.Route1(),
		domain60.Route2(),
		domain60.Route3(),
		domain61.Route1(),
		domain61.Route2(),
		domain61.Route3(),
		domain62.Route1(),
		domain62.Route2(),
		domain62.Route3(),
		domain63.Route1(),
		domain63.Route2(),
		domain63.Route3(),
		domain64.Route1(),
		domain64.Route2(),
		domain64.Route3(),
	)
}
