package runtime

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"net/http"
	"reflect"
	"sync/atomic"
	"time"

	"github.com/ShumaKitayama/goort/internal/binding"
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

// RequestInfo is the safe, bounded metadata handed to observers at request start.
// It never carries bodies, principals, tokens, cookies, or raw URLs.
type RequestInfo struct {
	OperationID  string
	RoutePattern string
	Method       string
	Profile      string
}

// RequestResult is the safe outcome metadata handed to observers at request end.
type RequestResult struct {
	Status     int
	Duration   time.Duration
	ErrorCode  string
	Overloaded bool
}

// Limiter is a fixed, queue-less counting semaphore.
type Limiter struct{ ch chan struct{} }

// NewLimiter returns a Limiter admitting at most n concurrent holders.
func NewLimiter(n int) *Limiter { return &Limiter{ch: make(chan struct{}, n)} }

// InFlight reports the number of permits currently held.
func (l *Limiter) InFlight() int { return len(l.ch) }

func (l *Limiter) tryAcquire() bool {
	select {
	case l.ch <- struct{}{}:
		return true
	default:
		return false
	}
}

func (l *Limiter) release() { <-l.ch }

// Permits is a pair of held global+profile permits that can be released exactly once.
type Permits struct {
	g, p     *Limiter
	released atomic.Bool
}

// Acquire takes a Global permit and then a Profile permit without queueing.
// If the Profile permit cannot be taken, the Global permit is returned immediately.
func Acquire(global, profile *Limiter) (*Permits, bool) {
	if !global.tryAcquire() {
		return nil, false
	}
	if !profile.tryAcquire() {
		global.release()
		return nil, false
	}
	return &Permits{g: global, p: profile}, true
}

// Release returns both permits; repeated calls are no-ops (no double release).
func (p *Permits) Release() {
	if p.released.CompareAndSwap(false, true) {
		p.p.release()
		p.g.release()
	}
}

// RouteHandlerConfig configures a single compiled HTTP route pipeline.
type RouteHandlerConfig struct {
	ID               string
	Method           string
	RoutePattern     string
	ProfileName      string
	AccessLevel      string // "public", "auth", "tenant"
	Permission       string
	SuccessStatus    int
	TenantPathParam  string
	Deadline         time.Duration
	MaxBodyBytes     int64
	MaxResponseBytes int64
	Global           *Limiter
	Profile          *Limiter
	CSRF             *http.CrossOriginProtection
	Plan             *binding.Plan
	Errors           map[string]ErrorMapping

	Authenticate func(r *http.Request) (principal string, data any, err error)
	Authorize    func(ctx context.Context, principal string, data any, tenantID, permission string) error
	Invoke       func(ctx context.Context, principal string, data any, tenantID string, input reflect.Value) (any, error)
	ExtractCode  func(err error) (string, bool)
	OnDecode     func()
	Observe      func(ctx context.Context, info RequestInfo) (context.Context, func(RequestResult))
}

// statusWriter records the response status and safe error code for observers
// and keeps http.ResponseController working through Unwrap.
type statusWriter struct {
	http.ResponseWriter
	status int
	code   string
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(p []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	return s.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *statusWriter) statusOrOK() int {
	if s.status == 0 {
		return http.StatusOK
	}
	return s.status
}

func safeStart(obs func(context.Context, RequestInfo) (context.Context, func(RequestResult)), ctx context.Context, info RequestInfo) (c context.Context, end func(RequestResult)) {
	c = ctx
	defer func() {
		if recover() != nil {
			c, end = ctx, nil
		}
	}()
	nc, e := obs(ctx, info)
	if nc != nil {
		c = nc
	}
	return c, e
}

func safeEnd(end func(RequestResult), res RequestResult) {
	defer func() { _ = recover() }()
	end(res)
}

// NewRouteHandler constructs an http.Handler enforcing the canonical GOort execution order:
// observe start -> global+profile permits -> timeout -> CSRF -> authn -> tenant path extraction ->
// authz -> strict input binding -> handler -> bounded output encoding -> observe end.
// Permits are held until the handler actually returns (no goroutine is spawned).
func NewRouteHandler(cfg RouteHandlerConfig) http.Handler {
	info := RequestInfo{OperationID: cfg.ID, RoutePattern: cfg.RoutePattern, Method: cfg.Method, Profile: cfg.ProfileName}

	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		start := time.Now()
		w := &statusWriter{ResponseWriter: rw}
		overloaded := false

		var end func(RequestResult)
		if cfg.Observe != nil {
			var octx context.Context
			octx, end = safeStart(cfg.Observe, r.Context(), info)
			r = r.WithContext(octx)
		}
		defer func() {
			if rec := recover(); rec != nil {
				if w.status == 0 {
					writeProblem(w, http.StatusInternalServerError, internalProblem("An unexpected internal error occurred."))
				}
			}
			if end != nil {
				safeEnd(end, RequestResult{Status: w.statusOrOK(), Duration: time.Since(start), ErrorCode: w.code, Overloaded: overloaded})
			}
		}()

		// 1. Two-layer fixed semaphores (no queue). Held until the handler returns.
		permits, ok := Acquire(cfg.Global, cfg.Profile)
		if !ok {
			overloaded = true
			writeProblem(w, http.StatusServiceUnavailable, ProblemPayload{
				Type: "https://goort.dev/problems/overloaded", Title: "Service Unavailable",
				Status: http.StatusServiceUnavailable, Detail: "Server concurrency limit reached.", Code: "OVERLOADED",
			})
			return
		}
		defer permits.Release()

		// 2. Cooperative timeout; an earlier upstream deadline is honoured by WithTimeout.
		ctx, cancel := context.WithTimeout(r.Context(), cfg.Deadline)
		defer cancel()
		r = r.WithContext(ctx)
		// Best effort: failure is intentionally not reported as an enforced deadline.
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(cfg.Deadline + time.Second))

		// 3. CSRF (headers only; before authn, body parsing and the handler).
		if cfg.CSRF != nil {
			if err := cfg.CSRF.Check(r); err != nil {
				writeProblem(w, http.StatusForbidden, ProblemPayload{
					Type: "https://goort.dev/problems/csrf-rejected", Title: "Forbidden",
					Status: http.StatusForbidden, Detail: "Cross-origin request rejected.", Code: "CSRF_REJECTED",
				})
				return
			}
		}

		// 4. AuthN + AuthZ BEFORE any body read or JSON decode.
		var principal, tenantID string
		var data any
		if cfg.AccessLevel != "public" {
			p, d, err := cfg.Authenticate(r)
			if err != nil || p == "" {
				w.Header().Set("WWW-Authenticate", `Bearer realm="goort"`)
				writeProblem(w, http.StatusUnauthorized, ProblemPayload{
					Type: "https://goort.dev/problems/unauthenticated", Title: "Unauthorized",
					Status: http.StatusUnauthorized, Detail: "Authentication required.", Code: "UNAUTHENTICATED",
				})
				return
			}
			principal, data = p, d
			switch cfg.AccessLevel {
			case "auth":
				if cfg.Permission != "" {
					if err := cfg.Authorize(ctx, p, d, "", cfg.Permission); err != nil {
						writeProblem(w, http.StatusForbidden, forbiddenProblem("Insufficient permissions."))
						return
					}
				}
			case "tenant":
				tenantID = r.PathValue(cfg.TenantPathParam)
				if tenantID == "" {
					writeProblem(w, http.StatusBadRequest, ProblemPayload{
						Type: "https://goort.dev/problems/validation-failed", Title: "Bad Request",
						Status: http.StatusBadRequest, Detail: "Missing tenant path parameter.",
						Code: "VALIDATION_FAILED", Field: cfg.TenantPathParam, Rule: "required",
					})
					return
				}
				if err := cfg.Authorize(ctx, p, d, tenantID, cfg.Permission); err != nil {
					writeProblem(w, http.StatusForbidden, forbiddenProblem("Insufficient tenant permissions."))
					return
				}
			}
		}

		// 5. Generic input binding & strict JSON validation.
		inVal, bErr := binding.BindRequest(w, r, cfg.Plan, cfg.MaxBodyBytes, cfg.OnDecode)
		if bErr != nil {
			writeProblem(w, bErr.Status, ProblemPayload{
				Type: "https://goort.dev/problems/" + bErr.Code, Title: bErr.Title, Status: bErr.Status,
				Detail: bErr.Detail, Code: bErr.Code, Field: bErr.Field, Rule: bErr.Rule,
			})
			return
		}

		// 6. Typed handler.
		out, err := cfg.Invoke(ctx, principal, data, tenantID, inVal)
		if err != nil {
			switch {
			case errors.Is(ctx.Err(), context.DeadlineExceeded) && errors.Is(err, context.DeadlineExceeded):
				writeProblem(w, http.StatusGatewayTimeout, ProblemPayload{
					Type: "https://goort.dev/problems/timeout", Title: "Gateway Timeout",
					Status: http.StatusGatewayTimeout, Detail: "Request deadline exceeded.", Code: "REQUEST_TIMEOUT",
				})
				return
			case errors.Is(ctx.Err(), context.Canceled) && errors.Is(err, context.Canceled):
				// Client/upstream went away: nothing useful can be sent; record only.
				w.status, w.code = 499, "REQUEST_CANCELED"
				return
			}
			if code, ok := cfg.ExtractCode(err); ok {
				if m, declared := cfg.Errors[code]; declared {
					writeProblem(w, m.Status, ProblemPayload{Type: m.Type, Title: m.Title, Status: m.Status, Code: m.Code})
					return
				}
			}
			writeProblem(w, http.StatusInternalServerError, internalProblem("An unexpected internal error occurred."))
			return
		}

		// 7. 204 / HEAD semantics and bounded, buffer-first encoding.
		if cfg.Plan.IsNoContent || cfg.SuccessStatus == http.StatusNoContent {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		payload, err := binding.ValidateAndMarshalOutput(out, cfg.Plan.OutputPlan, cfg.MaxResponseBytes)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, internalProblem("Failed to encode response."))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(cfg.SuccessStatus)
		if r.Method != http.MethodHead {
			_, _ = w.Write(payload)
		}
	})
}

func internalProblem(detail string) ProblemPayload {
	return ProblemPayload{
		Type: "https://goort.dev/problems/internal-error", Title: "Internal Server Error",
		Status: http.StatusInternalServerError, Detail: detail, Code: "INTERNAL_ERROR",
	}
}

func forbiddenProblem(detail string) ProblemPayload {
	return ProblemPayload{
		Type: "https://goort.dev/problems/forbidden", Title: "Forbidden",
		Status: http.StatusForbidden, Detail: detail, Code: "FORBIDDEN",
	}
}

func writeProblem(w http.ResponseWriter, status int, p ProblemPayload) {
	if sw, ok := w.(*statusWriter); ok {
		sw.code = p.Code
	}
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
// onUnmatched (optional) is told the final status without any raw URL.
func WrapServeMuxErrorResponses(mux *http.ServeMux, onUnmatched func(r *http.Request, status int)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pat := mux.Handler(r); pat != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := &statusInterceptor{ResponseWriter: w}
		mux.ServeHTTP(rec, r)
		if !rec.intercepted {
			return
		}
		switch rec.status {
		case http.StatusMethodNotAllowed:
			writeProblem(w, http.StatusMethodNotAllowed, ProblemPayload{
				Type: "https://goort.dev/problems/method-not-allowed", Title: "Method Not Allowed",
				Status: http.StatusMethodNotAllowed, Detail: "HTTP method is not allowed for this route.", Code: "METHOD_NOT_ALLOWED",
			})
		default:
			writeProblem(w, http.StatusNotFound, ProblemPayload{
				Type: "https://goort.dev/problems/not-found", Title: "Not Found",
				Status: http.StatusNotFound, Detail: "Route not found.", Code: "NOT_FOUND",
			})
		}
		if onUnmatched != nil {
			func() {
				defer func() { _ = recover() }()
				onUnmatched(r, rec.status)
			}()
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
	s.passed = true
	return s.ResponseWriter.Write(p)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusInterceptor) Unwrap() http.ResponseWriter { return s.ResponseWriter }
