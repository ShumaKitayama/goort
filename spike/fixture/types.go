package fixture

import (
	"context"
	"errors"
	"net/http"
	"reflect"

	"github.com/goort-dev/goort/internal/schema"
)

type ErrorCode string

const ErrOutOfStock ErrorCode = "ORDER_OUT_OF_STOCK"

type Profile string

const (
	InteractiveRead  Profile = "InteractiveRead"
	InteractiveWrite Profile = "InteractiveWrite"
)

type ErrorSpec struct {
	Code   ErrorCode
	Status int
	Type   string
	Title  string
}

type PublicSpec struct {
	ID      string
	Path    string
	Profile Profile
	Status  int
	Errors  []ErrorSpec
}

type AuthSpec struct {
	ID         string
	Path       string
	Permission string
	Profile    Profile
	Status     int
	Errors     []ErrorSpec
}

type TenantSpec struct {
	ID         string
	Path       string
	Permission string
	Profile    Profile
	Status     int
	Errors     []ErrorSpec
}

// ProblemDetails conforms to RFC 9457 (application/problem+json).
type ProblemDetails struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitzero"`
	Code   string `json:"code,omitzero"`
}

type codedError struct {
	code ErrorCode
}

func (e codedError) Error() string {
	return string(e.code)
}

// Fail wraps a declared ErrorCode for handler return values.
func Fail(code ErrorCode) error {
	return codedError{code: code}
}

// ExtractErrorCode returns the declared ErrorCode if err was produced by Fail.
func ExtractErrorCode(err error) (ErrorCode, bool) {
	var ce codedError
	if errors.As(err, &ce) {
		return ce.code, true
	}
	return "", false
}

// Route is an opaque route definition created only by canonical builders.
type Route struct {
	ID            string
	Method        string
	Path          string
	AccessLevel   string // "public", "auth", "tenant"
	Permission    string
	Profile       Profile
	SuccessStatus int
	Errors        []ErrorSpec

	InputType  reflect.Type
	OutputType reflect.Type

	callPublic func(context.Context, any) (any, error)
	callAuth   func(AuthContext, any) (any, error)
	callTenant func(TenantContext, any) (any, error)
}

// PublicGet registers an unauthenticated GET route.
func PublicGet[I, O any](spec PublicSpec, handler func(context.Context, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		status = http.StatusOK
	}
	return Route{
		ID:            spec.ID,
		Method:        http.MethodGet,
		Path:          spec.Path,
		AccessLevel:   "public",
		Profile:       spec.Profile,
		SuccessStatus: status,
		Errors:        append([]ErrorSpec(nil), spec.Errors...),
		InputType:     reflect.TypeFor[I](),
		OutputType:    reflect.TypeFor[O](),
		callPublic: func(ctx context.Context, raw any) (any, error) {
			in, _ := raw.(I)
			return handler(ctx, in)
		},
	}
}

// AuthGet registers an authenticated GET route.
func AuthGet[I, O any](spec AuthSpec, handler func(AuthContext, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		status = http.StatusOK
	}
	return Route{
		ID:            spec.ID,
		Method:        http.MethodGet,
		Path:          spec.Path,
		AccessLevel:   "auth",
		Permission:    spec.Permission,
		Profile:       spec.Profile,
		SuccessStatus: status,
		Errors:        append([]ErrorSpec(nil), spec.Errors...),
		InputType:     reflect.TypeFor[I](),
		OutputType:    reflect.TypeFor[O](),
		callAuth: func(ctx AuthContext, raw any) (any, error) {
			in, _ := raw.(I)
			return handler(ctx, in)
		},
	}
}

// TenantPost registers a tenant-scoped POST route.
func TenantPost[I, O any](spec TenantSpec, handler func(TenantContext, I) (O, error)) Route {
	status := spec.Status
	if status == 0 {
		status = http.StatusCreated
	}
	return Route{
		ID:            spec.ID,
		Method:        http.MethodPost,
		Path:          spec.Path,
		AccessLevel:   "tenant",
		Permission:    spec.Permission,
		Profile:       spec.Profile,
		SuccessStatus: status,
		Errors:        append([]ErrorSpec(nil), spec.Errors...),
		InputType:     reflect.TypeFor[I](),
		OutputType:    reflect.TypeFor[O](),
		callTenant: func(ctx TenantContext, raw any) (any, error) {
			in, _ := raw.(I)
			return handler(ctx, in)
		},
	}
}

// InvokePublic executes a public route handler after verifying context and access level.
func (r Route) InvokePublic(ctx context.Context, in any) (any, error) {
	if r.AccessLevel != "public" || r.callPublic == nil {
		return nil, errors.New("fixture: invalid public route invocation")
	}
	return r.callPublic(ctx, in)
}

// InvokeAuth executes an auth route handler, rejecting zero-value AuthContext.
func (r Route) InvokeAuth(ctx AuthContext, in any) (any, error) {
	if r.AccessLevel != "auth" || r.callAuth == nil || !ctx.Valid() {
		return nil, errors.New("fixture: invalid or zero-value AuthContext")
	}
	return r.callAuth(ctx, in)
}

// InvokeTenant executes a tenant route handler, rejecting zero-value TenantContext.
func (r Route) InvokeTenant(ctx TenantContext, in any) (any, error) {
	if r.AccessLevel != "tenant" || r.callTenant == nil || !ctx.Valid() {
		return nil, errors.New("fixture: invalid or zero-value TenantContext")
	}
	return r.callTenant(ctx, in)
}

// Limits returns the resolved SRE limits for the route.
func (r Route) Limits() schema.LimitsSpec {
	if r.Profile == InteractiveRead || r.Method == http.MethodGet {
		return schema.LimitsSpec{
			Profile:        string(InteractiveRead),
			DeadlineMs:     5000,
			MaxBodyBytes:   0,
			MaxRespBytes:   4 * 1024 * 1024,
			MaxConcurrency: 32,
		}
	}
	return schema.LimitsSpec{
		Profile:        string(InteractiveWrite),
		DeadlineMs:     10000,
		MaxBodyBytes:   1 * 1024 * 1024,
		MaxRespBytes:   4 * 1024 * 1024,
		MaxConcurrency: 16,
	}
}

// ToSchemaOperation builds the runtime reflect-based schema.Operation IR for parity testing.
func (r Route) ToSchemaOperation() (schema.Operation, error) {
	inSchema, err := schema.BuildInputFromReflect(r.InputType)
	if err != nil {
		return schema.Operation{}, err
	}
	outSchema, err := schema.BuildOutputFromReflect(r.OutputType)
	if err != nil {
		return schema.Operation{}, err
	}
	errs := make([]schema.ErrorSpec, 0, len(r.Errors))
	for _, e := range r.Errors {
		errs = append(errs, schema.ErrorSpec{
			Code:   string(e.Code),
			Status: e.Status,
			Type:   e.Type,
			Title:  e.Title,
		})
	}
	return schema.Operation{
		ID:            r.ID,
		Method:        r.Method,
		Path:          r.Path,
		SuccessStatus: r.SuccessStatus,
		Access: schema.AccessSpec{
			Level:      r.AccessLevel,
			Permission: r.Permission,
		},
		Limits: r.Limits(),
		Input:  inSchema,
		Output: outSchema,
		Errors: errs,
	}, nil
}
