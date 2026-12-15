package tasks

import (
	"context"
	"net/http"

	"example.com/tasks-starter-backend/internal/fixtureauth"
	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
)

// ListTasksIn defines the path parameters for GET /tenants/{tenantId}/tasks.
type ListTasksIn struct {
	TenantID string `path:"tenantId" minLength:"3" maxLength:"64" doc:"Target tenant identifier"`
}

// ListTasksOut defines the JSON response payload for listing tenant tasks.
type ListTasksOut struct {
	TenantID string     `json:"tenantId"`
	Items    []TaskItem `json:"items"`
}

// ListTasksResponse wraps ListTasksOut for Huma response serialization.
type ListTasksResponse struct {
	Body ListTasksOut
}

// Handlers exposes HTTP handlers backed by the in-memory task store.
type Handlers struct {
	store *Store
}

// NewHandlers constructs a Handlers instance.
func NewHandlers(store *Store) *Handlers {
	return &Handlers{store: store}
}

// List returns tasks belonging to the authorized tenant.
func (h *Handlers) List(_ context.Context, in *ListTasksIn) (*ListTasksResponse, error) {
	return &ListTasksResponse{
		Body: ListTasksOut{
			TenantID: in.TenantID,
			Items:    h.store.List(in.TenantID),
		},
	}, nil
}

// NewApp builds the Huma v2.41.0 + humago HTTP handler and API definition.
func NewApp(store *Store, auth *fixtureauth.Provider) (http.Handler, huma.API, error) {
	mux := http.NewServeMux()
	cfg := huma.DefaultConfig("Tasks API", "0.1.0")
	cfg.CreateHooks = nil
	cfg.OpenAPI.Components.SecuritySchemes = map[string]*huma.SecurityScheme{
		"bearerAuth": {
			Type:         "http",
			Scheme:       "bearer",
			BearerFormat: "opaque-fixture-token",
			Description:  "Synthetic bearer token for local evaluation fixtures only.",
		},
	}

	api := humago.New(mux, cfg)
	h := NewHandlers(store)

	tenantReadAuth := func(ctx huma.Context, next func(huma.Context)) {
		id, err := auth.AuthenticateBearer(ctx.Header("Authorization"))
		if err != nil {
			ctx.SetHeader("WWW-Authenticate", `Bearer realm="tasks-api"`)
			_ = huma.WriteErr(api, ctx, http.StatusUnauthorized, "Authentication required.")
			return
		}
		tenantID := ctx.Param("tenantId")
		if err := auth.AuthorizeTenant(id, tenantID, "tasks:read"); err != nil {
			_ = huma.WriteErr(api, ctx, http.StatusForbidden, "Insufficient tenant permissions.")
			return
		}
		next(ctx)
	}

	huma.Register(api, huma.Operation{
		OperationID: "tasks.list",
		Method:      http.MethodGet,
		Path:        "/tenants/{tenantId}/tasks",
		Summary:     "List tenant tasks",
		Security:    []map[string][]string{{"bearerAuth": {}}},
		Middlewares: huma.Middlewares{tenantReadAuth},
		Errors:      []int{http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden},
	}, h.List)

	return mux, api, nil
}
