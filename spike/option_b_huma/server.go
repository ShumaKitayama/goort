package option_b_huma

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humago"
	"github.com/goort-dev/goort/internal/privacy"
	"github.com/goort-dev/goort/internal/schema"
	"github.com/goort-dev/goort/spike/fixture"
)

// Config configures the Option B (Huma v2 + outer net/http middleware) server.
type Config struct {
	AuthProvider   *fixture.MockAuthProvider
	Handlers       *fixture.Handlers
	Counters       *fixture.Counters
	MaxConcurrency int
	MaxBodyBytes   int64
	RequestTimeout time.Duration
}

type authCtxKey struct{}
type tenantCtxKey struct{}

// Server wraps a Huma v2 API (via humago) inside GOort's outer net/http middleware.
type Server struct {
	outer  http.Handler
	routes []fixture.Route
	cfg    Config
}

// humaCreateOrderInput adapts GOort's CreateOrderInput to Huma's flat Path/Query/Header + Body struct layout.
type humaCreateOrderInput struct {
	TenantID       string `path:"tenantId" format:"uuid"`
	DryRun         bool   `query:"dryRun"`
	IdempotencyKey string `header:"Idempotency-Key" required:"true" format:"uuid"`
	Body           struct {
		ProductID    string                    `json:"productId" required:"true" format:"uuid"`
		Quantity     int32                     `json:"quantity" required:"true" minimum:"1" maximum:"100"`
		AmountMicros int64                     `json:"amountMicros,string" required:"true" minimum:"1"`
		Note         *string                   `json:"note,omitzero"`
		ContactEmail privacy.Sensitive[string] `json:"contactEmail" required:"true" format:"email"`
	}
}

type humaHealthOutput struct {
	Body fixture.HealthOutput
}

type humaMeOutput struct {
	Body fixture.MeOutput
}

type humaCreateOrderOutput struct {
	Body fixture.CreateOrderOutput
}

// NewServer builds an Option B server using Huma v2's public APIs and outer net/http middleware.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Handlers == nil {
		cfg.Handlers = &fixture.Handlers{Counters: cfg.Counters}
	}
	if cfg.AuthProvider == nil {
		cfg.AuthProvider = &fixture.MockAuthProvider{Counters: cfg.Counters}
	}
	routes := fixture.Routes(cfg.Handlers)

	mux := http.NewServeMux()
	humaCfg := huma.Config{
		OpenAPI: &huma.OpenAPI{
			OpenAPI: "3.1.0",
			Info:    &huma.Info{Title: "GOort Option B (Internal)", Version: "0.1.0"},
		},
		// Disable Huma's own OpenAPI/Docs/Schema endpoints so internal/openapi remains the single source.
		OpenAPIPath: "",
		DocsPath:    "",
		SchemasPath: "",
		Formats: map[string]huma.Format{
			"application/json": {
				Marshal: huma.DefaultJSONFormat.Marshal,
				Unmarshal: func(data []byte, v any) error {
					if cfg.Counters != nil {
						cfg.Counters.DecodeCalls.Add(1)
					}
					return huma.DefaultJSONFormat.Unmarshal(data, v)
				},
			},
			"json": huma.DefaultJSONFormat,
		},
		DefaultFormat: "application/json",
	}

	api := humago.New(mux, humaCfg)

	s := &Server{
		routes: routes,
		cfg:    cfg,
	}

	routeByID := make(map[string]fixture.Route, len(routes))
	for _, r := range routes {
		routeByID[r.ID] = r
	}

	// Register PublicGet: /api/health
	huma.Register(api, huma.Operation{
		OperationID:   "health.get",
		Method:        http.MethodGet,
		Path:          "/api/health",
		DefaultStatus: http.StatusOK,
	}, func(ctx context.Context, _ *struct{}) (*humaHealthOutput, error) {
		out, err := cfg.Handlers.Health(ctx, fixture.EmptyInput{})
		if err != nil {
			return nil, mapErrorToHuma(err, routeByID["health.get"])
		}
		return &humaHealthOutput{Body: out}, nil
	})

	// Register AuthGet: /api/me
	huma.Register(api, huma.Operation{
		OperationID:   "me.get",
		Method:        http.MethodGet,
		Path:          "/api/me",
		DefaultStatus: http.StatusOK,
	}, func(ctx context.Context, _ *struct{}) (*humaMeOutput, error) {
		ac, _ := ctx.Value(authCtxKey{}).(fixture.AuthContext)
		if !ac.Valid() {
			return nil, huma.Error401Unauthorized("Authentication required.")
		}
		out, err := cfg.Handlers.Me(ac, fixture.EmptyInput{})
		if err != nil {
			return nil, mapErrorToHuma(err, routeByID["me.get"])
		}
		return &humaMeOutput{Body: out}, nil
	})

	// Register TenantPost: /api/tenants/{tenantId}/orders
	huma.Register(api, huma.Operation{
		OperationID:   "orders.create",
		Method:        http.MethodPost,
		Path:          "/api/tenants/{tenantId}/orders",
		DefaultStatus: http.StatusCreated,
		MaxBodyBytes:  effectiveMaxBody(routeByID["orders.create"], cfg),
	}, func(ctx context.Context, in *humaCreateOrderInput) (*humaCreateOrderOutput, error) {
		tc, _ := ctx.Value(tenantCtxKey{}).(fixture.TenantContext)
		if !tc.Valid() {
			return nil, huma.Error403Forbidden("Insufficient tenant permissions.")
		}
		if err := privacy.ValidateEmail(in.Body.ContactEmail); err != nil {
			return nil, huma.Error400BadRequest("body.contactEmail failed email validation")
		}
		var converted fixture.CreateOrderInput
		converted.Path.TenantID = in.TenantID
		converted.Query.DryRun = in.DryRun
		converted.Headers.IdempotencyKey = in.IdempotencyKey
		converted.Body.ProductID = in.Body.ProductID
		converted.Body.Quantity = in.Body.Quantity
		converted.Body.AmountMicros = in.Body.AmountMicros
		converted.Body.Note = in.Body.Note
		converted.Body.ContactEmail = in.Body.ContactEmail

		out, err := cfg.Handlers.CreateOrder(tc, converted)
		if err != nil {
			return nil, mapErrorToHuma(err, routeByID["orders.create"])
		}
		return &humaCreateOrderOutput{Body: out}, nil
	})

	s.outer = s.buildOuterMiddleware(mux, routeByID)
	return s, nil
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.outer.ServeHTTP(w, r)
}

// RegisteredOperations returns a copy of runtime-derived schema.Operations.
func (s *Server) RegisteredOperations() ([]schema.Operation, error) {
	ops := make([]schema.Operation, 0, len(s.routes))
	for _, r := range s.routes {
		op, err := r.ToSchemaOperation()
		if err != nil {
			return nil, err
		}
		ops = append(ops, op)
	}
	return ops, nil
}

func effectiveMaxBody(r fixture.Route, cfg Config) int64 {
	if cfg.MaxBodyBytes > 0 && r.Method != http.MethodGet {
		return cfg.MaxBodyBytes
	}
	return r.Limits().MaxBodyBytes
}

func (s *Server) buildOuterMiddleware(next http.Handler, routeByID map[string]fixture.Route) http.Handler {
	sems := make(map[string]chan struct{}, len(s.routes))
	for _, r := range s.routes {
		maxConc := r.Limits().MaxConcurrency
		if s.cfg.MaxConcurrency > 0 {
			maxConc = s.cfg.MaxConcurrency
		}
		sems[r.ID] = make(chan struct{}, maxConc)
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				writeMasked500(w)
			}
		}()

		routeID, tenantID, matched := matchRoute(r.Method, r.URL.Path)
		if !matched {
			next.ServeHTTP(w, r)
			return
		}
		route := routeByID[routeID]
		sem := sems[routeID]

		// 1. Concurrency limit (503)
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			writeOuterProblem(w, http.StatusServiceUnavailable, "Service Unavailable", "Server concurrency limit reached.", "CONCURRENCY_LIMIT_EXCEEDED")
			return
		}

		// 2. Cooperative timeout + ResponseController
		timeout := time.Duration(route.Limits().DeadlineMs) * time.Millisecond
		if s.cfg.RequestTimeout > 0 {
			timeout = s.cfg.RequestTimeout
		}
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		r = r.WithContext(ctx)
		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(timeout + time.Second))

		// 3. AuthN / AuthZ BEFORE body reading or Huma decoding
		switch route.AccessLevel {
		case "auth":
			ac, err := s.cfg.AuthProvider.Authenticate(r)
			if err != nil || !ac.Valid() {
				writeOuterProblem(w, http.StatusUnauthorized, "Unauthorized", "Authentication required.", "UNAUTHORIZED")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), authCtxKey{}, ac))
		case "tenant":
			ac, err := s.cfg.AuthProvider.Authenticate(r)
			if err != nil || !ac.Valid() {
				writeOuterProblem(w, http.StatusUnauthorized, "Unauthorized", "Authentication required.", "UNAUTHORIZED")
				return
			}
			if _, err := uuid.Parse(tenantID); err != nil {
				writeOuterProblem(w, http.StatusBadRequest, "Bad Request", "Invalid path parameter: tenantId must be a valid UUID.", "INVALID_INPUT")
				return
			}
			tc, err := s.cfg.AuthProvider.AuthorizeTenant(ac, tenantID, route.Permission)
			if err != nil || !tc.Valid() {
				writeOuterProblem(w, http.StatusForbidden, "Forbidden", "Insufficient tenant permissions.", "FORBIDDEN")
				return
			}
			r = r.WithContext(context.WithValue(r.Context(), tenantCtxKey{}, tc))
		}

		// 4. Outer body size limit (413)
		maxBody := effectiveMaxBody(route, s.cfg)
		if maxBody > 0 {
			r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		}

		next.ServeHTTP(w, r)
	})
}

func matchRoute(method, path string) (routeID, tenantID string, ok bool) {
	if method == http.MethodGet && path == "/api/health" {
		return "health.get", "", true
	}
	if method == http.MethodGet && path == "/api/me" {
		return "me.get", "", true
	}
	if method == http.MethodPost && strings.HasPrefix(path, "/api/tenants/") && strings.HasSuffix(path, "/orders") {
		trimmed := strings.TrimPrefix(path, "/api/tenants/")
		trimmed = strings.TrimSuffix(trimmed, "/orders")
		if trimmed != "" && !strings.Contains(trimmed, "/") {
			return "orders.create", trimmed, true
		}
	}
	return "", "", false
}

func mapErrorToHuma(err error, route fixture.Route) error {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return huma.NewError(http.StatusGatewayTimeout, "Request deadline exceeded.")
	}
	if code, ok := fixture.ExtractErrorCode(err); ok {
		for _, es := range route.Errors {
			if es.Code == code {
				return &humaProblemError{
					ProblemDetails: fixture.ProblemDetails{
						Type:   es.Type,
						Title:  es.Title,
						Status: es.Status,
						Code:   string(es.Code),
					},
				}
			}
		}
	}
	return huma.Error500InternalServerError("An unexpected internal error occurred.")
}

type humaProblemError struct {
	fixture.ProblemDetails
}

func (e *humaProblemError) Error() string {
	return e.Title
}

func (e *humaProblemError) GetStatus() int {
	return e.Status
}

func writeMasked500(w http.ResponseWriter) {
	writeOuterProblem(w, http.StatusInternalServerError, "Internal Server Error", "An unexpected internal error occurred.", "INTERNAL_ERROR")
}

func writeOuterProblem(w http.ResponseWriter, status int, title, detail, code string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, `{"type":"https://goort.dev/problems/error","title":"`+title+`","status":`+strconv.Itoa(status)+`,"detail":"`+detail+`","code":"`+code+`"}`)
}
