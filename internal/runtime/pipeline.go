package runtime

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"reflect"
	"time"

	"github.com/goort-dev/goort/internal/binding"
)

// ProblemPayload is the RFC 9457 body written on boundary errors.
type ProblemPayload struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitzero"`
	Code   string `json:"code,omitzero"`
	Field  string `json:"field,omitzero"`
	Rule   string `json:"rule,omitzero"`
}

// ErrorMapping maps a declared domain error returned by a handler into a ProblemPayload.
type ErrorMapping struct {
	Code   string
	Status int
	Type   string
	Title  string
}

// RouteHandlerConfig configures a single compiled HTTP route pipeline.
type RouteHandlerConfig struct {
	ID               string
	Method           string
	AccessLevel      string // "public", "auth", "tenant"
	Permission       string
	SuccessStatus    int
	TenantPathParam  string
	Deadline         time.Duration
	MaxBodyBytes     int64
	MaxResponseBytes int64
	MaxConcurrency   int
	Plan             *binding.Plan
	Errors           map[string]ErrorMapping

	Authenticate func(r *http.Request) (principal string, err error)
	Authorize    func(ctx context.Context, principal, tenantID, permission string) error
	Invoke       func(ctx context.Context, principal, tenantID string, input reflect.Value) (any, error)
	ExtractCode  func(err error) (string, bool)
	OnDecode     func()
}

// NewRouteHandler constructs an http.Handler enforcing the canonical GOort execution order:
// panic recovery -> concurrency semaphore -> timeout -> auth -> tenant path extraction ->
// authz -> strict input binding -> handler -> output validation & bounded encoding.
func NewRouteHandler(cfg RouteHandlerConfig) http.Handler {
	sem := make(chan struct{}, cfg.MaxConcurrency)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				writeProblem(w, http.StatusInternalServerError, ProblemPayload{
					Type:   "https://goort.dev/problems/internal-error",
					Title:  "Internal Server Error",
					Status: http.StatusInternalServerError,
					Detail: "An unexpected internal error occurred.",
					Code:   "INTERNAL_ERROR",
				})
			}
		}()

		// 1. Fixed semaphore concurrency limit (no queue, immediate 503, held until handler exits).
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			writeProblem(w, http.StatusServiceUnavailable, ProblemPayload{
				Type:   "https://goort.dev/problems/overloaded",
				Title:  "Service Unavailable",
				Status: http.StatusServiceUnavailable,
				Detail: "Server concurrency limit reached.",
				Code:   "OVERLOADED",
			})
			return
		}

		// 2. Cooperative timeout + ResponseController deadline (no http.TimeoutHandler).
		ctx, cancel := context.WithTimeout(r.Context(), cfg.Deadline)
		defer cancel()
		r = r.WithContext(ctx)

		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(cfg.Deadline + time.Second))

		// 3. Authentication & Authorization BEFORE body reading or JSON decoding.
		var principal string
		var tenantID string
		switch cfg.AccessLevel {
		case "auth":
			p, err := cfg.Authenticate(r)
			if err != nil || p == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="goort"`)
				writeProblem(w, http.StatusUnauthorized, ProblemPayload{
					Type:   "https://goort.dev/problems/unauthenticated",
					Title:  "Unauthorized",
					Status: http.StatusUnauthorized,
					Detail: "Authentication required.",
					Code:   "UNAUTHENTICATED",
				})
				return
			}
			if cfg.Permission != "" {
				if err := cfg.Authorize(ctx, p, "", cfg.Permission); err != nil {
					writeProblem(w, http.StatusForbidden, ProblemPayload{
						Type:   "https://goort.dev/problems/forbidden",
						Title:  "Forbidden",
						Status: http.StatusForbidden,
						Detail: "Insufficient permissions.",
						Code:   "FORBIDDEN",
					})
					return
				}
			}
			principal = p
		case "tenant":
			p, err := cfg.Authenticate(r)
			if err != nil || p == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="goort"`)
				writeProblem(w, http.StatusUnauthorized, ProblemPayload{
					Type:   "https://goort.dev/problems/unauthenticated",
					Title:  "Unauthorized",
					Status: http.StatusUnauthorized,
					Detail: "Authentication required.",
					Code:   "UNAUTHENTICATED",
				})
				return
			}
			tenantID = r.PathValue(cfg.TenantPathParam)
			if tenantID == "" {
				writeProblem(w, http.StatusBadRequest, ProblemPayload{
					Type:   "https://goort.dev/problems/validation-failed",
					Title:  "Bad Request",
					Status: http.StatusBadRequest,
					Detail: "Missing tenant path parameter.",
					Code:   "VALIDATION_FAILED",
					Field:  cfg.TenantPathParam,
					Rule:   "required",
				})
				return
			}
			if err := cfg.Authorize(ctx, p, tenantID, cfg.Permission); err != nil {
				writeProblem(w, http.StatusForbidden, ProblemPayload{
					Type:   "https://goort.dev/problems/forbidden",
					Title:  "Forbidden",
					Status: http.StatusForbidden,
					Detail: "Insufficient tenant permissions.",
					Code:   "FORBIDDEN",
				})
				return
			}
			principal = p
		}

		// 4. Generic input binding & strict JSON validation.
		inVal, bErr := binding.BindRequest(w, r, cfg.Plan, cfg.MaxBodyBytes, cfg.OnDecode)
		if bErr != nil {
			writeProblem(w, bErr.Status, ProblemPayload{
				Type:   "https://goort.dev/problems/" + bErr.Code,
				Title:  bErr.Title,
				Status: bErr.Status,
				Detail: bErr.Detail,
				Code:   bErr.Code,
				Field:  bErr.Field,
				Rule:   bErr.Rule,
			})
			return
		}

		// 5. Invoke typed handler.
		out, err := cfg.Invoke(ctx, principal, tenantID, inVal)
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) && ctx.Err() != nil {
				writeProblem(w, http.StatusGatewayTimeout, ProblemPayload{
					Type:   "https://goort.dev/problems/timeout",
					Title:  "Gateway Timeout",
					Status: http.StatusGatewayTimeout,
					Detail: "Request deadline exceeded.",
					Code:   "REQUEST_TIMEOUT",
				})
				return
			}
			if code, ok := cfg.ExtractCode(err); ok {
				if mapping, declared := cfg.Errors[code]; declared {
					writeProblem(w, mapping.Status, ProblemPayload{
						Type:   mapping.Type,
						Title:  mapping.Title,
						Status: mapping.Status,
						Code:   mapping.Code,
					})
					return
				}
			}
			writeProblem(w, http.StatusInternalServerError, ProblemPayload{
				Type:   "https://goort.dev/problems/internal-error",
				Title:  "Internal Server Error",
				Status: http.StatusInternalServerError,
				Detail: "An unexpected internal error occurred.",
				Code:   "INTERNAL_ERROR",
			})
			return
		}

		// 6. 204 NoContent and HEAD body suppression.
		if cfg.Plan.IsNoContent || cfg.SuccessStatus == http.StatusNoContent {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		payload, err := binding.ValidateAndMarshalOutput(out, cfg.Plan.OutputPlan, cfg.MaxResponseBytes)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, ProblemPayload{
				Type:   "https://goort.dev/problems/internal-error",
				Title:  "Internal Server Error",
				Status: http.StatusInternalServerError,
				Detail: "Failed to encode response.",
				Code:   "INTERNAL_ERROR",
			})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(cfg.SuccessStatus)
		if r.Method != http.MethodHead {
			_, _ = w.Write(payload)
		}
	})
}

func writeProblem(w http.ResponseWriter, status int, p ProblemPayload) {
	b, err := jsonv2.Marshal(p)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// WrapServeMuxErrorResponses converts ServeMux's plain-text 404/405 responses into
// RFC 9457 Problem Details while preserving Allow headers and ServeMux redirects.
func WrapServeMuxErrorResponses(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pat := mux.Handler(r)
		if pat != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := &statusInterceptor{ResponseWriter: w}
		mux.ServeHTTP(rec, r)
		if rec.intercepted {
			switch rec.status {
			case http.StatusMethodNotAllowed:
				writeProblem(w, http.StatusMethodNotAllowed, ProblemPayload{
					Type:   "https://goort.dev/problems/method-not-allowed",
					Title:  "Method Not Allowed",
					Status: http.StatusMethodNotAllowed,
					Detail: "HTTP method is not allowed for this route.",
					Code:   "METHOD_NOT_ALLOWED",
				})
			default:
				writeProblem(w, http.StatusNotFound, ProblemPayload{
					Type:   "https://goort.dev/problems/not-found",
					Title:  "Not Found",
					Status: http.StatusNotFound,
					Detail: "Route not found.",
					Code:   "NOT_FOUND",
				})
			}
		}
	})
}

type statusInterceptor struct {
	http.ResponseWriter
	status      int
	intercepted bool
	passed      bool
}

func (s *statusInterceptor) WriteHeader(code int) {
	if s.passed || s.intercepted {
		return
	}
	if code == http.StatusNotFound || code == http.StatusMethodNotAllowed {
		s.status = code
		s.intercepted = true
		s.ResponseWriter.Header().Del("Content-Type")
		s.ResponseWriter.Header().Del("X-Content-Type-Options")
		return
	}
	s.passed = true
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusInterceptor) Write(p []byte) (int, error) {
	if s.intercepted {
		return len(p), nil
	}
	if !s.passed {
		s.passed = true
	}
	return s.ResponseWriter.Write(p)
}
