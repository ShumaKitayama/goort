package app3

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain65"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain66"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain67"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain68"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain69"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain70"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain71"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain72"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain73"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain74"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain75"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain76"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain77"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain78"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain79"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain80"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain81"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain82"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain83"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain84"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain85"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain86"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain87"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain88"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain89"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain90"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain91"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain92"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain93"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain94"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain95"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/shared/dto"
)

func LocalPing(context.Context, goort.NoInput) (dto.PublicPingOutput, error) {
	return dto.PublicPingOutput{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	auth := dto.StubAuth{}
	return goort.New(
		goort.Options{
			AppID:          "app-gamma",
			Authenticator:  auth,
			Authorizer:     auth,
			TrustedOrigins: []string{"https://app.example.test"},
		},
		goort.PublicGet(
			goort.PublicSpec{ID: "app3.local1", Path: "/api/app3/local1", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app3.local2", Path: "/api/app3/local2", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app3.local3", Path: "/api/app3/local3", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app3.local4", Path: "/api/app3/local4", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app3.local5", Path: "/api/app3/local5", Status: http.StatusOK},
			LocalPing,
		),
		domain65.Route1(),
		domain65.Route2(),
		domain65.Route3(),
		domain66.Route1(),
		domain66.Route2(),
		domain66.Route3(),
		domain67.Route1(),
		domain67.Route2(),
		domain67.Route3(),
		domain68.Route1(),
		domain68.Route2(),
		domain68.Route3(),
		domain69.Route1(),
		domain69.Route2(),
		domain69.Route3(),
		domain70.Route1(),
		domain70.Route2(),
		domain70.Route3(),
		domain71.Route1(),
		domain71.Route2(),
		domain71.Route3(),
		domain72.Route1(),
		domain72.Route2(),
		domain72.Route3(),
		domain73.Route1(),
		domain73.Route2(),
		domain73.Route3(),
		domain74.Route1(),
		domain74.Route2(),
		domain74.Route3(),
		domain75.Route1(),
		domain75.Route2(),
		domain75.Route3(),
		domain76.Route1(),
		domain76.Route2(),
		domain76.Route3(),
		domain77.Route1(),
		domain77.Route2(),
		domain77.Route3(),
		domain78.Route1(),
		domain78.Route2(),
		domain78.Route3(),
		domain79.Route1(),
		domain79.Route2(),
		domain79.Route3(),
		domain80.Route1(),
		domain80.Route2(),
		domain80.Route3(),
		domain81.Route1(),
		domain81.Route2(),
		domain81.Route3(),
		domain82.Route1(),
		domain82.Route2(),
		domain82.Route3(),
		domain83.Route1(),
		domain83.Route2(),
		domain83.Route3(),
		domain84.Route1(),
		domain84.Route2(),
		domain84.Route3(),
		domain85.Route1(),
		domain85.Route2(),
		domain85.Route3(),
		domain86.Route1(),
		domain86.Route2(),
		domain86.Route3(),
		domain87.Route1(),
		domain87.Route2(),
		domain87.Route3(),
		domain88.Route1(),
		domain88.Route2(),
		domain88.Route3(),
		domain89.Route1(),
		domain89.Route2(),
		domain89.Route3(),
		domain90.Route1(),
		domain90.Route2(),
		domain90.Route3(),
		domain91.Route1(),
		domain91.Route2(),
		domain91.Route3(),
		domain92.Route1(),
		domain92.Route2(),
		domain92.Route3(),
		domain93.Route1(),
		domain93.Route2(),
		domain93.Route3(),
		domain94.Route1(),
		domain94.Route2(),
		domain94.Route3(),
		domain95.Route1(),
		domain95.Route2(),
		domain95.Route3(),
	)
}
