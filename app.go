package goort

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"github.com/goort-dev/goort/internal/binding"
	"github.com/goort-dev/goort/internal/runtime"
	"github.com/goort-dev/goort/internal/schema"
)

var noContentType = reflect.TypeFor[NoContent]()

// Options configures a GOort App runtime.
type Options struct {
	Authenticator Authenticator
	Authorizer    Authorizer

	// Optional SRE overrides (useful for testing and explicit tuning).
	Deadline         time.Duration
	MaxBodyBytes     int64
	MaxResponseBytes int64
	MaxConcurrency   int

	// OnDecode is an optional instrumentation hook invoked when JSON body decoding begins.
	OnDecode func()
}

// OperationMeta provides a read-only copy of a registered route's contract metadata.
type OperationMeta struct {
	ID            string
	Method        string
	Path          string
	AccessLevel   string
	Permission    string
	SuccessStatus int
	Schema        schema.OperationSchema
}

// App is a compiled GOort HTTP application implementing http.Handler.
type App struct {
	handler http.Handler
	ops     []OperationMeta
}

// New validates all route declarations, compiles immutable binding plans,
// and registers every route onto a single stdlib http.ServeMux.
func New(opts Options, routes ...Route) (*App, error) {
	if len(routes) == 0 {
		return nil, errors.New("goort.New: at least one route is required")
	}

	mux := http.NewServeMux()
	seenIDs := make(map[string]struct{}, len(routes))
	ops := make([]OperationMeta, 0, len(routes))

	for _, r := range routes {
		if !r.valid {
			return nil, errors.New("goort.New: zero-value Route is forbidden")
		}
		if !r.hasHandler || r.invoke == nil {
			return nil, fmt.Errorf("goort.New: route %q has nil handler", r.id)
		}
		if err := schema.ValidateOperationID(r.id); err != nil {
			return nil, fmt.Errorf("goort.New: %w", err)
		}
		if _, dup := seenIDs[r.id]; dup {
			return nil, fmt.Errorf("goort.New: duplicate operation ID %q", r.id)
		}
		seenIDs[r.id] = struct{}{}

		if r.accessLevel == "auth" && opts.Authenticator == nil {
			return nil, fmt.Errorf("goort.New: route %q requires Authenticator", r.id)
		}
		if r.accessLevel == "auth" && r.permission != "" && opts.Authorizer == nil {
			return nil, fmt.Errorf("goort.New: route %q with permission requires Authorizer", r.id)
		}
		if r.accessLevel == "tenant" {
			if r.permission == "" {
				return nil, fmt.Errorf("goort.New: tenant route %q requires non-empty Permission", r.id)
			}
			if opts.Authenticator == nil || opts.Authorizer == nil {
				return nil, fmt.Errorf("goort.New: tenant route %q requires both Authenticator and Authorizer", r.id)
			}
		}

		inSchema, err := schema.BuildInputSchema(r.inputType)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q input: %w", r.id, err)
		}
		if r.method == http.MethodGet && hasBodySection(r.inputType) {
			return nil, fmt.Errorf("goort.New: GET route %q must not declare Body section", r.id)
		}

		isNoContent := r.outputType == noContentType
		if isNoContent && r.successStatus != http.StatusNoContent {
			return nil, fmt.Errorf("goort.New: route %q uses NoContent so Status must be 204 (got %d)", r.id, r.successStatus)
		}
		if !isNoContent && r.successStatus == http.StatusNoContent {
			return nil, fmt.Errorf("goort.New: route %q has Status 204 so output must be NoContent", r.id)
		}
		if r.successStatus < 200 || r.successStatus > 299 {
			return nil, fmt.Errorf("goort.New: route %q has invalid success status %d", r.id, r.successStatus)
		}

		var outSchema []schema.FieldSchema
		if !isNoContent {
			outSchema, err = schema.BuildOutputSchema(r.outputType)
			if err != nil {
				return nil, fmt.Errorf("goort.New: route %q output: %w", r.id, err)
			}
		}

		muxPath, pathVars, err := schema.ParseAndValidatePath(r.path, inSchema.Path)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q path: %w", r.id, err)
		}

		var tenantParam string
		if r.accessLevel == "tenant" {
			if len(pathVars) == 0 {
				return nil, fmt.Errorf("goort.New: tenant route %q must declare a tenant path variable", r.id)
			}
			tenantParam = pathVars[0]
			for _, v := range pathVars {
				if v == "tenantId" {
					tenantParam = v
					break
				}
			}
		}

		errSpecs, err := validateErrorSpecs(r.errors)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q errors: %w", r.id, err)
		}
		errMap := make(map[string]runtime.ErrorMapping, len(errSpecs))
		for _, es := range errSpecs {
			errMap[string(es.Code)] = runtime.ErrorMapping{
				Code:   string(es.Code),
				Status: es.Status,
				Type:   es.Type,
				Title:  es.Title,
			}
		}

		limits := defaultLimitsFor(r.profile, r.method)
		if opts.Deadline != 0 {
			limits.Deadline = opts.Deadline
		}
		if opts.MaxBodyBytes != 0 && r.method != http.MethodGet {
			limits.MaxBodyBytes = opts.MaxBodyBytes
		}
		if opts.MaxResponseBytes != 0 {
			limits.MaxResponseBytes = opts.MaxResponseBytes
		}
		if opts.MaxConcurrency != 0 {
			limits.MaxConcurrency = opts.MaxConcurrency
		}
		if limits.Deadline <= 0 || limits.MaxConcurrency <= 0 || limits.MaxResponseBytes <= 0 || limits.MaxBodyBytes < 0 {
			return nil, fmt.Errorf("goort.New: route %q has invalid SRE limits", r.id)
		}

		plan, err := binding.CompilePlan(r.inputType, r.outputType, inSchema, outSchema, isNoContent)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q compile plan: %w", r.id, err)
		}

		h := runtime.NewRouteHandler(runtime.RouteHandlerConfig{
			ID:               r.id,
			Method:           r.method,
			AccessLevel:      r.accessLevel,
			Permission:       r.permission,
			SuccessStatus:    r.successStatus,
			TenantPathParam:  tenantParam,
			Deadline:         limits.Deadline,
			MaxBodyBytes:     limits.MaxBodyBytes,
			MaxResponseBytes: limits.MaxResponseBytes,
			MaxConcurrency:   limits.MaxConcurrency,
			Plan:             plan,
			Errors:           errMap,
			Authenticate: func(req *http.Request) (string, error) {
				id, err := opts.Authenticator.Authenticate(req)
				return id.Principal, err
			},
			Authorize: func(ctx context.Context, principal, tenantID, permission string) error {
				id := Identity{Principal: principal}
				if r.accessLevel == "tenant" {
					return opts.Authorizer.AuthorizeTenant(ctx, id, tenantID, permission)
				}
				return opts.Authorizer.AuthorizeAuth(ctx, id, permission)
			},
			Invoke:      r.invoke,
			ExtractCode: func(err error) (string, bool) { c, ok := extractErrorCode(err); return string(c), ok },
			OnDecode:    opts.OnDecode,
		})

		pattern := r.method + " " + muxPath
		if err := registerServeMuxSafely(mux, pattern, h); err != nil {
			return nil, fmt.Errorf("goort.New: route %q conflict: %w", r.id, err)
		}

		ops = append(ops, OperationMeta{
			ID:            r.id,
			Method:        r.method,
			Path:          r.path,
			AccessLevel:   r.accessLevel,
			Permission:    r.permission,
			SuccessStatus: r.successStatus,
			Schema: schema.OperationSchema{
				Input:  inSchema,
				Output: outSchema,
			},
		})
	}

	return &App{
		handler: runtime.WrapServeMuxErrorResponses(mux),
		ops:     ops,
	}, nil
}

// ServeHTTP implements http.Handler.
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	a.handler.ServeHTTP(w, r)
}

// Operations returns a defensive copy of all registered operation contracts.
func (a *App) Operations() []OperationMeta {
	out := make([]OperationMeta, len(a.ops))
	copy(out, a.ops)
	return out
}

func hasBodySection(t reflect.Type) bool {
	if t == nil || t.Kind() != reflect.Struct {
		return false
	}
	_, ok := t.FieldByName("Body")
	return ok
}

func registerServeMuxSafely(mux *http.ServeMux, pattern string, h http.Handler) (err error) {
	defer func() {
		if rec := recover(); rec != nil {
			err = fmt.Errorf("ServeMux registration error for %q: %v", pattern, rec)
		}
	}()
	mux.Handle(pattern, h)
	return nil
}
