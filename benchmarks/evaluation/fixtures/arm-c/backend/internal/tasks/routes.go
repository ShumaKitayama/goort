package tasks

import (
	"example.com/tasks-starter-backend/internal/fixtureauth"
	"github.com/ShumaKitayama/goort"
)

// TenantPath binds the tenantId path parameter.
type TenantPath struct {
	TenantID string `path:"tenantId" goort:"required,minLen=3,maxLen=64"`
}

// ListTasksIn defines input parameters for GET /tenants/{tenantId}/tasks.
type ListTasksIn struct {
	Path TenantPath
}

// ListTasksOut defines the JSON response payload for listing tenant tasks.
type ListTasksOut struct {
	TenantID string     `json:"tenantId"`
	Items    []TaskItem `json:"items"`
}

// Handlers exposes typed GOort handlers backed by the in-memory task store.
type Handlers struct {
	store *Store
}

// NewHandlers constructs a Handlers instance.
func NewHandlers(store *Store) *Handlers {
	return &Handlers{store: store}
}

// List returns tasks belonging to the authorized tenant.
func (h *Handlers) List(ctx goort.TenantContext, _ ListTasksIn) (ListTasksOut, error) {
	tid := ctx.TenantID()
	return ListTasksOut{
		TenantID: tid,
		Items:    h.store.List(tid),
	}, nil
}

// NewApp constructs the GOort application entrypoint for the starter tasks API.
func NewApp(store *Store, auth *fixtureauth.Provider) (*goort.App, error) {
	h := NewHandlers(store)
	return goort.New(goort.Options{
		AppID:         "tasks-api",
		Authenticator: auth,
		Authorizer:    auth,
	},
		goort.TenantGet(goort.TenantSpec{
			ID:         "tasks.list",
			Path:       "/tenants/{tenantId}/tasks",
			Permission: "tasks:read",
		}, h.List),
	)
}
