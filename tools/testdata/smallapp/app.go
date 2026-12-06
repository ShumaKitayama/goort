package smallapp

import (
	"context"
	"net/http"

	g "github.com/ShumaKitayama/goort"
)

const ErrOutOfStock g.ErrorCode = "ORDER_OUT_OF_STOCK"

type StubAuth struct{}

func (StubAuth) Authenticate(*http.Request) (g.Identity, error) {
	return g.Identity{Principal: "u1"}, nil
}
func (StubAuth) AuthorizeAuth(context.Context, g.Identity, string) error           { return nil }
func (StubAuth) AuthorizeTenant(context.Context, g.Identity, string, string) error { return nil }

type HealthOut struct {
	Status string `json:"status"`
}

type MeOut struct {
	Subject string `json:"subject"`
}

type CreateOrderIn struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Query struct {
		DryRun bool `query:"dryRun"`
	}
	Headers struct {
		IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
	}
	Body struct {
		ProductID    string              `json:"productId" goort:"required,uuid"`
		Quantity     int32               `json:"quantity" goort:"required,min=1,max=100"`
		AmountMicros int64               `json:"amountMicros,string" goort:"required,min=1"`
		Note         *string             `json:"note,omitzero"`
		ContactEmail g.Sensitive[string] `json:"contactEmail" goort:"required,email"`
	}
}

type CreateOrderOut struct {
	OrderID      string `json:"orderId"`
	AmountMicros int64  `json:"amountMicros,string"`
	Status       string `json:"status"`
}

func Health(context.Context, g.NoInput) (HealthOut, error) {
	return HealthOut{Status: "ok"}, nil
}

func Me(ctx g.AuthContext, _ g.NoInput) (MeOut, error) {
	return MeOut{Subject: ctx.Principal()}, nil
}

func CreateOrder(ctx g.TenantContext, in CreateOrderIn) (CreateOrderOut, error) {
	return CreateOrderOut{OrderID: "ord-1", AmountMicros: in.Body.AmountMicros, Status: "CREATED"}, nil
}

func NewApp() (*g.App, error) {
	auth := StubAuth{}
	return g.New(
		g.Options{
			AppID:          "small-api",
			Authenticator:  auth,
			Authorizer:     auth,
			TrustedOrigins: []string{"https://app.example.test"},
		},
		g.PublicGet(g.PublicSpec{ID: "health.get", Path: "/api/health", Status: http.StatusOK}, Health),
		g.AuthGet(g.AuthSpec{ID: "users.me", Path: "/api/me", Status: http.StatusOK}, Me),
		g.TenantPost(g.TenantSpec{
			ID: "orders.create", Path: "/api/tenants/{tenantId}/orders",
			Permission: "orders:create", Status: http.StatusCreated,
			Errors: []g.ErrorSpec{{Code: ErrOutOfStock, Status: http.StatusConflict, Type: "https://example.com/problems/out-of-stock", Title: "Out of stock"}},
		}, CreateOrder),
	)
}
