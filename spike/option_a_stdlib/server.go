package option_a_stdlib

import (
	"context"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/goort-dev/goort/internal/privacy"
	"github.com/goort-dev/goort/internal/schema"
	"github.com/goort-dev/goort/spike/fixture"
)

// Config configures the Option A stdlib server for Phase 0 verification.
type Config struct {
	AuthProvider   *fixture.MockAuthProvider
	Handlers       *fixture.Handlers
	Counters       *fixture.Counters
	MaxConcurrency int           // optional override for SRE 503 tests
	MaxBodyBytes   int64         // optional override for SRE 413 tests
	RequestTimeout time.Duration // optional override for synctest timeout tests
}

// Server wraps a single stdlib http.ServeMux with GOort runtime boundaries.
type Server struct {
	mux    *http.ServeMux
	routes []fixture.Route
	cfg    Config
}

// NewServer builds an Option A server registering all canonical routes on a single http.ServeMux.
func NewServer(cfg Config) (*Server, error) {
	if cfg.Handlers == nil {
		cfg.Handlers = &fixture.Handlers{Counters: cfg.Counters}
	}
	if cfg.AuthProvider == nil {
		cfg.AuthProvider = &fixture.MockAuthProvider{Counters: cfg.Counters}
	}
	routes := fixture.Routes(cfg.Handlers)
	s := &Server{
		mux:    http.NewServeMux(),
		routes: routes,
		cfg:    cfg,
	}

	seenIDs := make(map[string]struct{}, len(routes))
	for _, r := range routes {
		if _, dup := seenIDs[r.ID]; dup {
			return nil, errors.New("duplicate route ID: " + r.ID)
		}
		seenIDs[r.ID] = struct{}{}

		limits := r.Limits()
		maxConc := limits.MaxConcurrency
		if cfg.MaxConcurrency > 0 {
			maxConc = cfg.MaxConcurrency
		}
		sem := make(chan struct{}, maxConc)

		pattern := r.Method + " " + r.Path
		s.mux.Handle(pattern, s.wrapRoute(r, sem))
	}

	return s, nil
}

// ServeHTTP implements http.Handler so the server can be mounted on any outer http.ServeMux.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

// RegisteredOperations returns a copy of runtime-derived schema.Operations for parity testing.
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

func (s *Server) wrapRoute(route fixture.Route, sem chan struct{}) http.Handler {
	limits := route.Limits()
	maxBody := limits.MaxBodyBytes
	if s.cfg.MaxBodyBytes > 0 && route.Method != http.MethodGet {
		maxBody = s.cfg.MaxBodyBytes
	}
	timeout := time.Duration(limits.DeadlineMs) * time.Millisecond
	if s.cfg.RequestTimeout > 0 {
		timeout = s.cfg.RequestTimeout
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				writeProblem(w, http.StatusInternalServerError, fixture.ProblemDetails{
					Type:   "https://goort.dev/problems/internal-error",
					Title:  "Internal Server Error",
					Status: http.StatusInternalServerError,
					Detail: "An unexpected internal error occurred.",
					Code:   "INTERNAL_ERROR",
				})
			}
		}()

		// 1. Fixed semaphore concurrency limit (fail fast with 503, hold permit until handler finishes).
		select {
		case sem <- struct{}{}:
			defer func() { <-sem }()
		default:
			writeProblem(w, http.StatusServiceUnavailable, fixture.ProblemDetails{
				Type:   "https://goort.dev/problems/service-unavailable",
				Title:  "Service Unavailable",
				Status: http.StatusServiceUnavailable,
				Detail: "Server concurrency limit reached.",
				Code:   "CONCURRENCY_LIMIT_EXCEEDED",
			})
			return
		}

		// 2. Cooperative timeout + ResponseController (no http.TimeoutHandler).
		ctx, cancel := context.WithTimeout(r.Context(), timeout)
		defer cancel()
		r = r.WithContext(ctx)

		rc := http.NewResponseController(w)
		_ = rc.SetWriteDeadline(time.Now().Add(timeout + time.Second))

		// 3. Authentication & Authorization BEFORE body reading / JSON decoding.
		var authCtx fixture.AuthContext
		var tenantCtx fixture.TenantContext
		switch route.AccessLevel {
		case "auth":
			ac, err := s.cfg.AuthProvider.Authenticate(r)
			if err != nil || !ac.Valid() {
				writeProblem(w, http.StatusUnauthorized, fixture.ProblemDetails{
					Type:   "https://goort.dev/problems/unauthorized",
					Title:  "Unauthorized",
					Status: http.StatusUnauthorized,
					Detail: "Authentication required.",
					Code:   "UNAUTHORIZED",
				})
				return
			}
			authCtx = ac
		case "tenant":
			ac, err := s.cfg.AuthProvider.Authenticate(r)
			if err != nil || !ac.Valid() {
				writeProblem(w, http.StatusUnauthorized, fixture.ProblemDetails{
					Type:   "https://goort.dev/problems/unauthorized",
					Title:  "Unauthorized",
					Status: http.StatusUnauthorized,
					Detail: "Authentication required.",
					Code:   "UNAUTHORIZED",
				})
				return
			}
			tenantID := r.PathValue("tenantId")
			if _, err := uuid.Parse(tenantID); err != nil {
				writeProblem(w, http.StatusBadRequest, fixture.ProblemDetails{
					Type:   "https://goort.dev/problems/bad-request",
					Title:  "Bad Request",
					Status: http.StatusBadRequest,
					Detail: "Invalid path parameter: tenantId must be a valid UUID.",
					Code:   "INVALID_INPUT",
				})
				return
			}
			tc, err := s.cfg.AuthProvider.AuthorizeTenant(ac, tenantID, route.Permission)
			if err != nil || !tc.Valid() {
				writeProblem(w, http.StatusForbidden, fixture.ProblemDetails{
					Type:   "https://goort.dev/problems/forbidden",
					Title:  "Forbidden",
					Status: http.StatusForbidden,
					Detail: "Insufficient tenant permissions.",
					Code:   "FORBIDDEN",
				})
				return
			}
			tenantCtx = tc
		}

		// 4. Decode & validate inputs by route.
		var in any
		if route.ID == "orders.create" {
			parsed, status, prob := s.decodeAndValidateCreateOrder(w, r, maxBody)
			if prob != nil {
				writeProblem(w, status, *prob)
				return
			}
			in = parsed
		} else {
			if r.Method == http.MethodGet && r.Body != nil {
				probe := make([]byte, 1)
				n, _ := r.Body.Read(probe)
				if n > 0 {
					writeProblem(w, http.StatusBadRequest, fixture.ProblemDetails{
						Type:   "https://goort.dev/problems/bad-request",
						Title:  "Bad Request",
						Status: http.StatusBadRequest,
						Detail: "GET requests must not include a body.",
						Code:   "INVALID_INPUT",
					})
					return
				}
			}
			in = fixture.EmptyInput{}
		}

		// 5. Invoke handler.
		var out any
		var err error
		switch route.AccessLevel {
		case "public":
			out, err = route.InvokePublic(ctx, in)
		case "auth":
			out, err = route.InvokeAuth(authCtx, in)
		case "tenant":
			out, err = route.InvokeTenant(tenantCtx, in)
		}

		if ctx.Err() != nil && err != nil {
			writeProblem(w, http.StatusGatewayTimeout, fixture.ProblemDetails{
				Type:   "https://goort.dev/problems/timeout",
				Title:  "Request Timeout",
				Status: http.StatusGatewayTimeout,
				Detail: "Request deadline exceeded.",
				Code:   "REQUEST_TIMEOUT",
			})
			return
		}

		if err != nil {
			if code, ok := fixture.ExtractErrorCode(err); ok {
				for _, es := range route.Errors {
					if es.Code == code {
						writeProblem(w, es.Status, fixture.ProblemDetails{
							Type:   es.Type,
							Title:  es.Title,
							Status: es.Status,
							Code:   string(es.Code),
						})
						return
					}
				}
			}
			// Mask all undeclared errors.
			writeProblem(w, http.StatusInternalServerError, fixture.ProblemDetails{
				Type:   "https://goort.dev/problems/internal-error",
				Title:  "Internal Server Error",
				Status: http.StatusInternalServerError,
				Detail: "An unexpected internal error occurred.",
				Code:   "INTERNAL_ERROR",
			})
			return
		}

		// 6. Buffer-first JSON v2 encoding before writing status/headers.
		payload, err := jsonv2.Marshal(out)
		if err != nil || int64(len(payload)) > limits.MaxRespBytes {
			writeProblem(w, http.StatusInternalServerError, fixture.ProblemDetails{
				Type:   "https://goort.dev/problems/internal-error",
				Title:  "Internal Server Error",
				Status: http.StatusInternalServerError,
				Detail: "Failed to encode response.",
				Code:   "INTERNAL_ERROR",
			})
			return
		}

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(route.SuccessStatus)
		_, _ = w.Write(payload)
	})
}

func (s *Server) decodeAndValidateCreateOrder(w http.ResponseWriter, r *http.Request, maxBody int64) (fixture.CreateOrderInput, int, *fixture.ProblemDetails) {
	var in fixture.CreateOrderInput

	// Path (isolated from Body)
	in.Path.TenantID = r.PathValue("tenantId")
	if _, err := uuid.Parse(in.Path.TenantID); err != nil {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("path.tenantId must be a valid UUID")
	}

	// Query (reject ambiguous multiple values)
	q := r.URL.Query()
	if vals, exists := q["dryRun"]; exists {
		if len(vals) != 1 {
			return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("query.dryRun must not have multiple values")
		}
		b, err := strconv.ParseBool(vals[0])
		if err != nil {
			return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("query.dryRun must be a boolean")
		}
		in.Query.DryRun = b
	}

	// Headers (reject ambiguous multiple values)
	idempVals := r.Header.Values("Idempotency-Key")
	if len(idempVals) == 0 {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("header.Idempotency-Key is required")
	}
	if len(idempVals) > 1 {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("header.Idempotency-Key must not have multiple values")
	}
	if _, err := uuid.Parse(idempVals[0]); err != nil {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("header.Idempotency-Key must be a valid UUID")
	}
	in.Headers.IdempotencyKey = idempVals[0]

	// Content-Type check
	ct := r.Header.Get("Content-Type")
	mediaType, _, err := mime.ParseMediaType(ct)
	if err != nil || mediaType != "application/json" {
		return fixture.CreateOrderInput{}, http.StatusUnsupportedMediaType, &fixture.ProblemDetails{
			Type:   "https://goort.dev/problems/unsupported-media-type",
			Title:  "Unsupported Media Type",
			Status: http.StatusUnsupportedMediaType,
			Detail: "Content-Type must be application/json.",
			Code:   "UNSUPPORTED_MEDIA_TYPE",
		}
	}

	// Body size limit via MaxBytesReader (does not trust Content-Length).
	r.Body = http.MaxBytesReader(w, r.Body, maxBody)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			return fixture.CreateOrderInput{}, http.StatusRequestEntityTooLarge, &fixture.ProblemDetails{
				Type:   "https://goort.dev/problems/payload-too-large",
				Title:  "Payload Too Large",
				Status: http.StatusRequestEntityTooLarge,
				Detail: "Request body exceeds maximum allowed size.",
				Code:   "PAYLOAD_TOO_LARGE",
			}
		}
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("failed to read request body")
	}

	if !utf8.Valid(rawBody) {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("request body contains invalid UTF-8")
	}

	if s.cfg.Counters != nil {
		s.cfg.Counters.DecodeCalls.Add(1)
	}

	// Reject non-object or trailing tokens / duplicate keys / unknown members.
	if err := validateStrictSingleJSONObject(rawBody); err != nil {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem(err.Error())
	}

	if err := jsonv2.Unmarshal(rawBody, &in.Body, jsonv2.RejectUnknownMembers(true)); err != nil {
		// Discard partially decoded struct on error; never echo raw input.
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("invalid JSON body structure or field types")
	}

	// Validation (never echo Sensitive values)
	if _, err := uuid.Parse(in.Body.ProductID); err != nil {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("body.productId must be a valid UUID")
	}
	if in.Body.Quantity < 1 || in.Body.Quantity > 100 {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("body.quantity must be between 1 and 100")
	}
	if in.Body.AmountMicros < 1 {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("body.amountMicros must be >= 1")
	}
	if privacy.IsEmpty(in.Body.ContactEmail) {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("body.contactEmail is required")
	}
	if err := privacy.ValidateEmail(in.Body.ContactEmail); err != nil {
		return fixture.CreateOrderInput{}, http.StatusBadRequest, badRequestProblem("body.contactEmail failed email validation")
	}

	return in, 0, nil
}

// validateStrictSingleJSONObject ensures the payload is a single JSON object
// without trailing tokens or case-insensitive key collisions.
func validateStrictSingleJSONObject(raw []byte) error {
	dec := jsontext.NewDecoder(strings.NewReader(string(raw)))
	tok, err := dec.ReadToken()
	if err != nil {
		return errors.New("malformed JSON body")
	}
	if tok.Kind() != '{' {
		return errors.New("JSON body must be a single object")
	}
	// Walk object to ensure no duplicate keys and valid syntax, then ensure EOF.
	depth := 1
	keysAtDepth := make(map[int]map[string]struct{})
	keysAtDepth[1] = make(map[string]struct{})
	expectKey := true
	for depth > 0 {
		t, err := dec.ReadToken()
		if err != nil {
			return errors.New("malformed JSON body")
		}
		switch t.Kind() {
		case '{':
			depth++
			keysAtDepth[depth] = make(map[string]struct{})
			expectKey = true
		case '}':
			delete(keysAtDepth, depth)
			depth--
			expectKey = depth > 0
		case '[':
			// Consume array tokens until matching ']'
			arrDepth := 1
			for arrDepth > 0 {
				at, err := dec.ReadToken()
				if err != nil {
					return errors.New("malformed JSON array")
				}
				if at.Kind() == '[' {
					arrDepth++
				} else if at.Kind() == ']' {
					arrDepth--
				}
			}
			expectKey = depth > 0
		default:
			if expectKey && t.Kind() == '"' {
				k := t.String()
				if _, dup := keysAtDepth[depth][k]; dup {
					return errors.New("duplicate JSON object key")
				}
				keysAtDepth[depth][k] = struct{}{}
				expectKey = false
			} else {
				expectKey = depth > 0
			}
		}
	}
	if _, err := dec.ReadToken(); !errors.Is(err, io.EOF) {
		return errors.New("trailing data after JSON object")
	}
	return nil
}

func badRequestProblem(detail string) *fixture.ProblemDetails {
	return &fixture.ProblemDetails{
		Type:   "https://goort.dev/problems/bad-request",
		Title:  "Bad Request",
		Status: http.StatusBadRequest,
		Detail: detail,
		Code:   "INVALID_INPUT",
	}
}

func writeProblem(w http.ResponseWriter, status int, p fixture.ProblemDetails) {
	b, err := jsonv2.Marshal(p)
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}

// Ensure slices import is used if needed; remove if unused.
var _ = slices.Clone[[]byte]
