package app1

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain01"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain02"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain03"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain04"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain05"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain06"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain07"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain08"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain09"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain10"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain11"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain12"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain13"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain14"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain15"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain16"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain17"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain18"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain19"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain20"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain21"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain22"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain23"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain24"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain25"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain26"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain27"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain28"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain29"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain30"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain31"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/pkg/domain32"
	"github.com/ShumaKitayama/goort/tools/testdata/largeapp/shared/dto"
)

func LocalPing(context.Context, goort.NoInput) (dto.PublicPingOutput, error) {
	return dto.PublicPingOutput{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	auth := dto.StubAuth{}
	return goort.New(
		goort.Options{
			AppID:          "app-alpha",
			Authenticator:  auth,
			Authorizer:     auth,
			TrustedOrigins: []string{"https://app.example.test"},
		},
		goort.PublicGet(
			goort.PublicSpec{ID: "app1.local1", Path: "/api/app1/local1", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app1.local2", Path: "/api/app1/local2", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app1.local3", Path: "/api/app1/local3", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app1.local4", Path: "/api/app1/local4", Status: http.StatusOK},
			LocalPing,
		),
		goort.PublicGet(
			goort.PublicSpec{ID: "app1.local5", Path: "/api/app1/local5", Status: http.StatusOK},
			LocalPing,
		),
		domain01.Route1(),
		domain01.Route2(),
		domain01.Route3(),
		domain02.Route1(),
		domain02.Route2(),
		domain02.Route3(),
		domain03.Route1(),
		domain03.Route2(),
		domain03.Route3(),
		domain04.Route1(),
		domain04.Route2(),
		domain04.Route3(),
		domain05.Route1(),
		domain05.Route2(),
		domain05.Route3(),
		domain06.Route1(),
		domain06.Route2(),
		domain06.Route3(),
		domain07.Route1(),
		domain07.Route2(),
		domain07.Route3(),
		domain08.Route1(),
		domain08.Route2(),
		domain08.Route3(),
		domain09.Route1(),
		domain09.Route2(),
		domain09.Route3(),
		domain10.Route1(),
		domain10.Route2(),
		domain10.Route3(),
		domain11.Route1(),
		domain11.Route2(),
		domain11.Route3(),
		domain12.Route1(),
		domain12.Route2(),
		domain12.Route3(),
		domain13.Route1(),
		domain13.Route2(),
		domain13.Route3(),
		domain14.Route1(),
		domain14.Route2(),
		domain14.Route3(),
		domain15.Route1(),
		domain15.Route2(),
		domain15.Route3(),
		domain16.Route1(),
		domain16.Route2(),
		domain16.Route3(),
		domain17.Route1(),
		domain17.Route2(),
		domain17.Route3(),
		domain18.Route1(),
		domain18.Route2(),
		domain18.Route3(),
		domain19.Route1(),
		domain19.Route2(),
		domain19.Route3(),
		domain20.Route1(),
		domain20.Route2(),
		domain20.Route3(),
		domain21.Route1(),
		domain21.Route2(),
		domain21.Route3(),
		domain22.Route1(),
		domain22.Route2(),
		domain22.Route3(),
		domain23.Route1(),
		domain23.Route2(),
		domain23.Route3(),
		domain24.Route1(),
		domain24.Route2(),
		domain24.Route3(),
		domain25.Route1(),
		domain25.Route2(),
		domain25.Route3(),
		domain26.Route1(),
		domain26.Route2(),
		domain26.Route3(),
		domain27.Route1(),
		domain27.Route2(),
		domain27.Route3(),
		domain28.Route1(),
		domain28.Route2(),
		domain28.Route3(),
		domain29.Route1(),
		domain29.Route2(),
		domain29.Route3(),
		domain30.Route1(),
		domain30.Route2(),
		domain30.Route3(),
		domain31.Route1(),
		domain31.Route2(),
		domain31.Route3(),
		domain32.Route1(),
		domain32.Route2(),
		domain32.Route3(),
	)
}
