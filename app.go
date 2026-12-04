package goort

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"time"

	"github.com/goort-dev/goort/internal/binding"
	"github.com/goort-dev/goort/internal/runtime"
	"github.com/goort-dev/goort/internal/schema"
)

var noContentType = reflect.TypeFor[NoContent]()

// Options configures a GOort App runtime.
type Options struct {
	// AppID is an optional static identifier for this application entrypoint.
	AppID string

	Authenticator Authenticator
	Authorizer    Authorizer

	// TrustedOrigins lists exact origins (scheme://host[:port]) allowed to make
	// cross-origin unsafe requests. CSRF protection is always on; the default is none.
	TrustedOrigins []string

	// Observer is the optional, opt-in observation boundary.
	Observer Observer

	// Optional SRE overrides (zero means default; negative values are rejected).
	Deadline             time.Duration
	MaxBodyBytes         int64
	MaxResponseBytes     int64
	MaxGlobalConcurrency int // App-wide cap (default 48)
	MaxReadConcurrency   int // shared by all InteractiveRead routes (default 32)
	MaxWriteConcurrency  int // shared by all InteractiveWrite routes (default 16)
	// MaxConcurrency, when set, overrides both profile caps (kept for P0a compatibility).
	MaxConcurrency int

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
	handler  http.Handler
	ops      []OperationMeta
	registry RegistrySnapshot
}

// New validates all route declarations, compiles immutable binding plans,
// and registers every route onto a single stdlib http.ServeMux.
func New(opts Options, routes ...Route) (*App, error) {
	if len(routes) == 0 {
		return nil, errors.New("goort.New: at least one route is required")
	}

	for name, v := range map[string]int{
		"MaxGlobalConcurrency": opts.MaxGlobalConcurrency, "MaxReadConcurrency": opts.MaxReadConcurrency,
		"MaxWriteConcurrency": opts.MaxWriteConcurrency, "MaxConcurrency": opts.MaxConcurrency,
	} {
		if v < 0 {
			return nil, fmt.Errorf("goort.New: %s must not be negative", name)
		}
	}
	if opts.Deadline < 0 || opts.MaxBodyBytes < 0 || opts.MaxResponseBytes < 0 {
		return nil, errors.New("goort.New: negative SRE limits are not allowed")
	}

	csrf := http.NewCrossOriginProtection()
	for _, o := range opts.TrustedOrigins {
		if err := csrf.AddTrustedOrigin(o); err != nil {
			return nil, fmt.Errorf("goort.New: invalid trusted origin %q: %w", o, err)
		}
	}

	globalCap := cmp.Or(opts.MaxGlobalConcurrency, DefaultGlobalConcurrency)
	readCap := cmp.Or(opts.MaxConcurrency, opts.MaxReadConcurrency, defaultLimitsFor(InteractiveRead, "GET").MaxConcurrency)
	writeCap := cmp.Or(opts.MaxConcurrency, opts.MaxWriteConcurrency, defaultLimitsFor(InteractiveWrite, "POST").MaxConcurrency)
	global := runtime.NewLimiter(globalCap)
	profileLimiters := map[Profile]*runtime.Limiter{
		InteractiveRead:  runtime.NewLimiter(readCap),
		InteractiveWrite: runtime.NewLimiter(writeCap),
	}
	profileCaps := map[Profile]int{
		InteractiveRead:  readCap,
		InteractiveWrite: writeCap,
	}

	var observeFunc func(context.Context, runtime.RequestInfo) (context.Context, func(runtime.RequestResult))
	if opts.Observer != nil {
		observeFunc = opts.Observer.Start
	}

	mux := http.NewServeMux()
	seenIDs := make(map[string]struct{}, len(routes))
	ops := make([]OperationMeta, 0, len(routes))
	regOps := make([]RegistryOperation, 0, len(routes))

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

		profile, okProfile := resolveProfile(r.profile, r.method)
		if !okProfile {
			return nil, fmt.Errorf("goort.New: route %q has unknown profile %q", r.id, r.profile)
		}
		limits := defaultLimitsFor(profile, r.method)
		if opts.Deadline != 0 {
			limits.Deadline = opts.Deadline
		}
		if opts.MaxBodyBytes != 0 && r.method != http.MethodGet {
			limits.MaxBodyBytes = opts.MaxBodyBytes
		}
		if opts.MaxResponseBytes != 0 {
			limits.MaxResponseBytes = opts.MaxResponseBytes
		}
		if limits.Deadline <= 0 || limits.MaxResponseBytes <= 0 || limits.MaxBodyBytes < 0 {
			return nil, fmt.Errorf("goort.New: route %q has invalid SRE limits", r.id)
		}

		plan, err := binding.CompilePlan(r.inputType, r.outputType, inSchema, outSchema, isNoContent)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q compile plan: %w", r.id, err)
		}

		h := runtime.NewRouteHandler(runtime.RouteHandlerConfig{
			ID:               r.id,
			Method:           r.method,
			RoutePattern:     r.path,
			ProfileName:      string(profile),
			Global:           global,
			Profile:          profileLimiters[profile],
			CSRF:             csrf,
			AccessLevel:      r.accessLevel,
			Permission:       r.permission,
			SuccessStatus:    r.successStatus,
			TenantPathParam:  tenantParam,
			Deadline:         limits.Deadline,
			MaxBodyBytes:     limits.MaxBodyBytes,
			MaxResponseBytes: limits.MaxResponseBytes,
			Plan:             plan,
			Errors:           errMap,
			Authenticate: func(req *http.Request) (string, any, error) {
				id, err := opts.Authenticator.Authenticate(req)
				if err != nil {
					return "", nil, err
				}
				// Defensive copy: later provider/handler mutation cannot alter the authorized identity.
				return id.Principal, Identity{Principal: id.Principal, Roles: slices.Clone(id.Roles)}, nil
			},
			Authorize: func(ctx context.Context, _ string, data any, tenantID, permission string) error {
				id, _ := data.(Identity)
				if r.accessLevel == "tenant" {
					return opts.Authorizer.AuthorizeTenant(ctx, id, tenantID, permission)
				}
				return opts.Authorizer.AuthorizeAuth(ctx, id, permission)
			},
			Invoke:      r.invoke,
			ExtractCode: func(err error) (string, bool) { c, ok := extractErrorCode(err); return string(c), ok },
			OnDecode:    opts.OnDecode,
			Observe:     observeFunc,
		})

		pattern := r.method + " " + muxPath
		if err := registerServeMuxSafely(mux, pattern, h); err != nil {
			return nil, fmt.Errorf("goort.New: route %q conflict: %w", r.id, err)
		}

		inJSON, err := schema.CanonicalJSON(inSchema)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q marshal input schema: %w", r.id, err)
		}
		outJSON, err := schema.CanonicalJSON(outSchema)
		if err != nil {
			return nil, fmt.Errorf("goort.New: route %q marshal output schema: %w", r.id, err)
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
		regOps = append(regOps, RegistryOperation{
			ID:            r.id,
			Method:        r.method,
			RoutePattern:  r.path,
			SuccessStatus: r.successStatus,
			Access: RegistryAccess{
				Level:      r.accessLevel,
				Permission: r.permission,
			},
			Profile: string(profile),
			EffectiveLimits: RegistryLimits{
				DeadlineMs:            limits.Deadline.Milliseconds(),
				MaxBodyBytes:          limits.MaxBodyBytes,
				MaxResponseBytes:      limits.MaxResponseBytes,
				MaxProfileConcurrency: profileCaps[profile],
				MaxGlobalConcurrency:  globalCap,
			},
			ErrorSpecs:           slices.Clone(errSpecs),
			SensitiveInputFields: collectSensitiveInputFields(inSchema),
			InputSchemaJSON:      inJSON,
			OutputSchemaJSON:     outJSON,
		})
	}

	sortRegistryOperations(regOps)
	trustedOrigins := slices.Clone(opts.TrustedOrigins)
	slices.Sort(trustedOrigins)

	return &App{
		handler: runtime.WrapServeMuxErrorResponses(mux, unmatchedObserver(opts.Observer)),
		ops:     ops,
		registry: RegistrySnapshot{
			AppID:             opts.AppID,
			GlobalConcurrency: globalCap,
			CSRF: RegistryCSRFContract{
				Mechanism:      "net_http_cross_origin_protection",
				TrustedOrigins: trustedOrigins,
				BypassPatterns: nil,
				Preconditions: []string{
					"https_or_trusted_tls_termination",
					"accurate_host_header_from_reverse_proxy",
					"browser_sec_fetch_site_or_origin_header",
				},
				Scope: "goort_app_boundary_only",
			},
			Operations: regOps,
		},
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

// unmatchedObserver reports 404/405 outcomes to the observer without any raw URL.
func unmatchedObserver(obs Observer) func(*http.Request, int) {
	if obs == nil {
		return nil
	}
	return func(r *http.Request, status int) {
		_, end := obs.Start(r.Context(), RequestInfo{Method: r.Method})
		if end != nil {
			code := "NOT_FOUND"
			if status == http.StatusMethodNotAllowed {
				code = "METHOD_NOT_ALLOWED"
			}
			end(RequestResult{Status: status, ErrorCode: code})
		}
	}
}
