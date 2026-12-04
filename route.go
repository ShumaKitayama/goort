package goort

import (
	"context"
	"errors"
	"net/http"
	"reflect"
)

// NoInput represents an operation with no request parameters or body.
type NoInput struct{}

// NoContent represents an HTTP 204 operation with no response body.
type NoContent struct{}

// PublicSpec declares an unauthenticated route.
type PublicSpec struct {
	ID      string
	Path    string
	Profile Profile
	Status  int
	Errors  []ErrorSpec
}

// AuthSpec declares an authenticated route (with optional permission).
type AuthSpec struct {
	ID         string
	Path       string
	Permission string
	Profile    Profile
	Status     int
	Errors     []ErrorSpec
}

// TenantSpec declares a tenant-scoped route requiring authentication, tenant membership, and permission.
type TenantSpec struct {
	ID         string
	Path       string
	Permission string
	Profile    Profile
	Status     int
	Errors     []ErrorSpec
}

// Route is an opaque route definition created only by canonical GOort builders.
type Route struct {
	id            string
	method        string
	path          string
	accessLevel   string
	permission    string
	profile       Profile
	successStatus int
	errors        []ErrorSpec
	inputType     reflect.Type
	outputType    reflect.Type
	hasHandler    bool
	valid         bool

	invoke func(ctx context.Context, principal string, data any, tenantID string, in reflect.Value) (any, error)
}

func newPublicRoute[I, O any](method string, spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		status = http.StatusOK
	}
	var fn func(context.Context, string, any, string, reflect.Value) (any, error)
	if handler != nil {
		fn = func(ctx context.Context, _ string, _ any, _ string, in reflect.Value) (any, error) {
			return handler(ctx, in.Interface().(I))
		}
	}
	return Route{
		id:            spec.ID,
		method:        method,
		path:          spec.Path,
		accessLevel:   "public",
		profile:       spec.Profile,
		successStatus: status,
		errors:        append([]ErrorSpec(nil), spec.Errors...),
		inputType:     reflect.TypeFor[I](),
		outputType:    reflect.TypeFor[O](),
		hasHandler:    handler != nil,
		valid:         true,
		invoke:        fn,
	}
}

func newAuthRoute[I, O any](method string, spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		status = http.StatusOK
	}
	var fn func(context.Context, string, any, string, reflect.Value) (any, error)
	if handler != nil {
		fn = func(ctx context.Context, principal string, data any, _ string, in reflect.Value) (any, error) {
			idn, _ := data.(Identity)
			ac, revoke := newAuthContext(ctx, spec.ID, principal, idn.Roles)
			defer revoke()
			if !ac.Valid() {
				return nil, errors.New("invalid AuthContext")
			}
			return handler(ac, in.Interface().(I))
		}
	}
	return Route{
		id:            spec.ID,
		method:        method,
		path:          spec.Path,
		accessLevel:   "auth",
		permission:    spec.Permission,
		profile:       spec.Profile,
		successStatus: status,
		errors:        append([]ErrorSpec(nil), spec.Errors...),
		inputType:     reflect.TypeFor[I](),
		outputType:    reflect.TypeFor[O](),
		hasHandler:    handler != nil,
		valid:         true,
		invoke:        fn,
	}
}

func newTenantRoute[I, O any](method string, spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		if method == http.MethodPost {
			status = http.StatusCreated
		} else {
			status = http.StatusOK
		}
	}
	var fn func(context.Context, string, any, string, reflect.Value) (any, error)
	if handler != nil {
		fn = func(ctx context.Context, principal string, data any, tenantID string, in reflect.Value) (any, error) {
			idn, _ := data.(Identity)
			tc, revoke := newTenantContext(ctx, spec.ID, principal, idn.Roles, tenantID, spec.Permission)
			defer revoke()
			if !tc.Valid() {
				return nil, errors.New("invalid TenantContext")
			}
			return handler(tc, in.Interface().(I))
		}
	}
	return Route{
		id:            spec.ID,
		method:        method,
		path:          spec.Path,
		accessLevel:   "tenant",
		permission:    spec.Permission,
		profile:       spec.Profile,
		successStatus: status,
		errors:        append([]ErrorSpec(nil), spec.Errors...),
		inputType:     reflect.TypeFor[I](),
		outputType:    reflect.TypeFor[O](),
		hasHandler:    handler != nil,
		valid:         true,
		invoke:        fn,
	}
}

// Public routes
func PublicGet[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	return newPublicRoute(http.MethodGet, spec, handler)
}
func PublicPost[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	return newPublicRoute(http.MethodPost, spec, handler)
}
func PublicPut[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	return newPublicRoute(http.MethodPut, spec, handler)
}
func PublicPatch[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	return newPublicRoute(http.MethodPatch, spec, handler)
}
func PublicDelete[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	return newPublicRoute(http.MethodDelete, spec, handler)
}

// Auth routes
func AuthGet[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	return newAuthRoute(http.MethodGet, spec, handler)
}
func AuthPost[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	return newAuthRoute(http.MethodPost, spec, handler)
}
func AuthPut[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	return newAuthRoute(http.MethodPut, spec, handler)
}
func AuthPatch[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	return newAuthRoute(http.MethodPatch, spec, handler)
}
func AuthDelete[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	return newAuthRoute(http.MethodDelete, spec, handler)
}

// Tenant routes
func TenantGet[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	return newTenantRoute(http.MethodGet, spec, handler)
}
func TenantPost[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	return newTenantRoute(http.MethodPost, spec, handler)
}
func TenantPut[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	return newTenantRoute(http.MethodPut, spec, handler)
}
func TenantPatch[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	return newTenantRoute(http.MethodPatch, spec, handler)
}
func TenantDelete[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	return newTenantRoute(http.MethodDelete, spec, handler)
}
