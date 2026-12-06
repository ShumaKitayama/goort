package apps

import (
	"context"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/admin"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/audit"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/billing"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/catalog"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/health"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/inventory"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/orders"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/users"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/pkg/webhooks"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/auth"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/shared/dto"
)

func Ping(context.Context, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "pong"}, nil
}

func Version(context.Context, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "v0.1"}, nil
}

func AdminPing(goort.AuthContext, goort.NoInput) (dto.StatusOut, error) {
	return dto.StatusOut{Status: "admin-pong"}, nil
}

// NewPublicApp registers 19 routes across 9 feature packages + 2 direct routes.
func NewPublicApp() (*goort.App, error) {
	p := auth.Provider{}
	return goort.New(
		goort.Options{
			AppID:          "public-api",
			Authenticator:  p,
			Authorizer:     p,
			TrustedOrigins: []string{"https://public.example.test"},
		},
		goort.PublicGet(goort.PublicSpec{ID: "app.ping", Path: "/api/ping"}, Ping),
		goort.PublicGet(goort.PublicSpec{ID: "app.version", Path: "/api/version"}, Version),
		health.LiveRoute(),
		health.ReadyRoute(),
		users.MeRoute(),
		users.GetRoute(),
		orders.ListRoute(),
		orders.CreateRoute(),
		orders.CancelRoute(),
		billing.InvoicesRoute(),
		billing.ChargeRoute(),
		catalog.ListRoute(),
		catalog.ItemRoute(),
		inventory.CheckRoute(),
		inventory.ReserveRoute(),
		webhooks.ListRoute(),
		webhooks.RegisterRoute(),
		audit.EventsRoute(),
		audit.SummaryRoute(),
	)
}

// NewAdminApp registers 5 routes (4 from admin.Routes() + 1 direct = 5; total across both apps = 24).
func NewAdminApp() (*goort.App, error) {
	p := auth.Provider{}
	return goort.New(
		goort.Options{
			AppID:          "admin-api",
			Authenticator:  p,
			Authorizer:     p,
			TrustedOrigins: []string{"https://admin.example.test"},
		},
		admin.UsersGetRoute(),
		admin.TenantsListRoute(),
		admin.ConfigGetRoute(),
		admin.ConfigPatchRoute(),
		goort.AuthGet(goort.AuthSpec{ID: "admin.ping", Path: "/admin/ping", Permission: "admin:read"}, AdminPing),
	)
}
