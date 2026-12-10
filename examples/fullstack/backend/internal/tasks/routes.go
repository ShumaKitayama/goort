package tasks

import (
	"context"
	"net/http"

	"example.com/goort-fullstack-backend/internal/fixtureauth"
	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	Status string `json:"status"`
	Mode   string `json:"mode"`
}

type WhoAmIOut struct {
	Principal string `json:"principal"`
	Mode      string `json:"mode"`
}

type TenantPath struct {
	TenantID string `path:"tenantId" goort:"required,minLen=3,maxLen=64"`
}

type ListTasksIn struct {
	Path TenantPath
}

type ListTasksOut struct {
	TenantID string     `json:"tenantId"`
	Items    []TaskItem `json:"items"`
}

type CreateTaskBody struct {
	Title string  `json:"title" goort:"required,minLen=3,maxLen=80"`
	Note  *string `json:"note,omitzero" goort:"maxLen=200"`
}

type CreateTaskIn struct {
	Path TenantPath
	Body CreateTaskBody
}

type CreateTaskOut struct {
	Item TaskItem `json:"item"`
}

type Handlers struct {
	store *Store
	mode  string
}

func NewHandlers(store *Store, mode string) *Handlers {
	return &Handlers{store: store, mode: mode}
}

func (h *Handlers) Health(context.Context, goort.NoInput) (HealthOut, error) {
	return HealthOut{Status: "ok", Mode: h.mode}, nil
}

func (h *Handlers) WhoAmI(ctx goort.AuthContext, _ goort.NoInput) (WhoAmIOut, error) {
	return WhoAmIOut{Principal: ctx.Principal(), Mode: h.mode}, nil
}

func (h *Handlers) List(ctx goort.TenantContext, _ ListTasksIn) (ListTasksOut, error) {
	tid := ctx.TenantID()
	return ListTasksOut{
		TenantID: tid,
		Items:    h.store.List(tid),
	}, nil
}

func (h *Handlers) Create(ctx goort.TenantContext, in CreateTaskIn) (CreateTaskOut, error) {
	item, err := h.store.Create(ctx.TenantID(), in.Body.Title, in.Body.Note)
	if err != nil {
		return CreateTaskOut{}, err
	}
	return CreateTaskOut{Item: item}, nil
}

func routesFor(h *Handlers) []goort.Route {
	return []goort.Route{
		goort.PublicGet(goort.PublicSpec{
			ID:   "tasks.health",
			Path: "/api/health",
		}, h.Health),
		goort.AuthGet(goort.AuthSpec{
			ID:   "tasks.whoami",
			Path: "/api/me",
		}, h.WhoAmI),
		goort.TenantGet(goort.TenantSpec{
			ID:         "tasks.list",
			Path:       "/api/tenants/{tenantId}/tasks",
			Permission: "tasks:read",
		}, h.List),
		goort.TenantPost(goort.TenantSpec{
			ID:         "tasks.create",
			Path:       "/api/tenants/{tenantId}/tasks",
			Permission: "tasks:write",
			Status:     http.StatusCreated,
			Errors: []goort.ErrorSpec{
				{
					Code:   CodeTaskDuplicate,
					Status: http.StatusConflict,
					Title:  "Task Already Exists",
				},
			},
		}, h.Create),
	}
}

// NewBearerApp constructs the canonical bearer-auth tasks application entrypoint.
func NewBearerApp(store *Store, auth *fixtureauth.Provider) (*goort.App, error) {
	h := NewHandlers(store, string(fixtureauth.ModeBearer))
	return goort.New(goort.Options{
		AppID:         "tasks-bearer-api",
		Authenticator: auth,
		Authorizer:    auth,
	}, routesFor(h)...)
}

// NewCookieApp constructs the canonical cookie-auth tasks application entrypoint.
func NewCookieApp(store *Store, auth *fixtureauth.Provider) (*goort.App, error) {
	h := NewHandlers(store, string(fixtureauth.ModeCookie))
	return goort.New(goort.Options{
		AppID:         "tasks-cookie-api",
		Authenticator: auth,
		Authorizer:    auth,
	}, routesFor(h)...)
}
