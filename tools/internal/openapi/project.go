package openapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// Options configures deterministic OpenAPI 3.1.1 projection for a single Entrypoint.
type Options struct {
	Entrypoint     string
	Title          string
	APIVersion     string
	AuthScheme     string // "" | "bearer" | "cookie"
	AuthCookieName string // used when AuthScheme == "cookie" (default "session")
}

// Result contains the projected OpenAPI 3.1.1 document, canonical bytes, and metadata.
type Result struct {
	Document         Document
	JSON             []byte
	SHA256           string
	EntrypointID     string
	EntrypointDigest string
	OperationCount   int
}

var templateVarRegexp = regexp.MustCompile(`\{[^}]+\}`)

var reservedHeaders = map[string]bool{
	"accept":        true,
	"content-type":  true,
	"authorization": true,
}

// Project converts a Fresh AGC AnalysisResult into a deterministic OpenAPI 3.1.1 Document.
func Project(res agc.AnalysisResult, opts Options) (Result, error) {
	if res.LoadErr != nil {
		return Result{}, fmt.Errorf("cannot project OpenAPI from failed AGC load: %w", res.LoadErr)
	}
	if res.Contract.GraphVersion != agc.GraphVersion {
		return Result{}, fmt.Errorf("unsupported graphVersion %q (expected %q)", res.Contract.GraphVersion, agc.GraphVersion)
	}
	if res.Contract.SchemaIRVersion != agc.SchemaIRVersion {
		return Result{}, fmt.Errorf("unsupported schemaIRVersion %q (expected %q)", res.Contract.SchemaIRVersion, agc.SchemaIRVersion)
	}
	for _, d := range res.Graph.Diagnostics {
		if d.Severity == agc.SeverityError {
			return Result{}, fmt.Errorf("AGC error diagnostic %s (%s/%s): %s", d.RuleID, d.EntrypointID, d.OperationID, d.Message)
		}
	}

	ep, err := selectEntrypoint(res.Contract.Entrypoints, opts.Entrypoint)
	if err != nil {
		return Result{}, err
	}

	var ops []agc.ContractOperation
	for _, op := range res.Contract.Operations {
		if op.EntrypointID == ep.EntrypointID {
			ops = append(ops, op)
		}
	}
	if len(ops) == 0 {
		return Result{}, fmt.Errorf("entrypoint %q has 0 operations", ep.EntrypointID)
	}
	slices.SortFunc(ops, func(a, b agc.ContractOperation) int {
		if a.RoutePattern != b.RoutePattern {
			return strings.Compare(a.RoutePattern, b.RoutePattern)
		}
		if a.Method != b.Method {
			return strings.Compare(a.Method, b.Method)
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})

	hasProtected := false
	for _, op := range ops {
		if op.Access.Level != "public" {
			hasProtected = true
			break
		}
	}

	authAssumption, secSchemes, secReq, err := resolveAuthProjection(hasProtected, opts)
	if err != nil {
		return Result{}, err
	}

	title := opts.Title
	if strings.TrimSpace(title) == "" {
		title = ep.EntrypointID
	}
	apiVer := opts.APIVersion
	if strings.TrimSpace(apiVer) == "" {
		apiVer = "0.1.0"
	}

	epDigest, err := computeSelectedEntrypointDigest(ep, ops)
	if err != nil {
		return Result{}, err
	}

	paths := make(map[string]*PathItem)
	canonicalPathSeen := make(map[string]string) // canonicalized template -> original RoutePattern
	seenOpIDs := make(map[string]bool)

	for _, op := range ops {
		if seenOpIDs[op.OperationID] {
			return Result{}, fmt.Errorf("duplicate operationId %q in entrypoint %q", op.OperationID, ep.EntrypointID)
		}
		seenOpIDs[op.OperationID] = true

		if err := validateMethodAndPattern(op); err != nil {
			return Result{}, err
		}
		canonPattern := canonicalizePathTemplate(op.RoutePattern)
		if prev, exists := canonicalPathSeen[canonPattern]; exists && prev != op.RoutePattern {
			return Result{}, fmt.Errorf("isomorphic path template collision between %q and %q", prev, op.RoutePattern)
		}
		canonicalPathSeen[canonPattern] = op.RoutePattern

		if op.Method == http.MethodGet && op.InputSchema.Body != nil {
			return Result{}, fmt.Errorf("operation %s: GET route cannot declare a Body", op.OperationID)
		}

		fidelitySet := make(map[string]bool)
		params, err := projectParameters(op, fidelitySet)
		if err != nil {
			return Result{}, err
		}

		var reqBody *RequestBody
		hasBody := op.InputSchema.Body != nil
		if hasBody {
			bodyObj, err := buildObjectSchema(op.InputSchema.Body, true, fidelitySet)
			if err != nil {
				return Result{}, fmt.Errorf("operation %s body: %w", op.OperationID, err)
			}
			reqBody = &RequestBody{
				Required: true,
				Content: map[string]MediaType{
					"application/json": {Schema: bodyObj},
				},
			}
		}

		responses, err := buildErrorResponses(op, hasBody, len(params) > 0)
		if err != nil {
			return Result{}, err
		}
		successCode, successResp, err := projectSuccessResponse(op, fidelitySet)
		if err != nil {
			return Result{}, err
		}
		if _, exists := responses[successCode]; exists {
			return Result{}, fmt.Errorf("operation %s: success status %s collides with error response", op.OperationID, successCode)
		}
		responses[successCode] = successResp

		opSec := []map[string][]string{}
		if op.Access.Level != "public" {
			opSec = []map[string][]string{secReq}
		}

		fidelity := make([]string, 0, len(fidelitySet))
		for k := range fidelitySet {
			fidelity = append(fidelity, k)
		}
		slices.Sort(fidelity)

		oaOp := &Operation{
			OperationID:    op.OperationID,
			Parameters:     params,
			RequestBody:    reqBody,
			Responses:      responses,
			Security:       opSec,
			ImplicitHead:   op.Method == http.MethodGet,
			Access:         AccessExtension{Level: op.Access.Level, Permission: op.Access.Permission},
			Reliability:    projectReliability(op.Reliability),
			SensitiveInput: slices.Clone(op.Privacy.SensitiveInputFields),
			SchemaFidelity: fidelity,
		}

		pi := paths[op.RoutePattern]
		if pi == nil {
			pi = &PathItem{}
			paths[op.RoutePattern] = pi
		}
		switch op.Method {
		case http.MethodGet:
			if pi.Get != nil {
				return Result{}, fmt.Errorf("duplicate GET %s", op.RoutePattern)
			}
			pi.Get = oaOp
		case http.MethodPost:
			if pi.Post != nil {
				return Result{}, fmt.Errorf("duplicate POST %s", op.RoutePattern)
			}
			pi.Post = oaOp
		case http.MethodPut:
			if pi.Put != nil {
				return Result{}, fmt.Errorf("duplicate PUT %s", op.RoutePattern)
			}
			pi.Put = oaOp
		case http.MethodPatch:
			if pi.Patch != nil {
				return Result{}, fmt.Errorf("duplicate PATCH %s", op.RoutePattern)
			}
			pi.Patch = oaOp
		case http.MethodDelete:
			if pi.Delete != nil {
				return Result{}, fmt.Errorf("duplicate DELETE %s", op.RoutePattern)
			}
			pi.Delete = oaOp
		}
	}

	doc := Document{
		OpenAPI:           OpenAPIVersion,
		Info:              Info{Title: title, Version: apiVer},
		Paths:             paths,
		Components:        &Components{Schemas: map[string]*Schema{"ProblemDetails": problemDetailsComponentSchema()}, SecuritySchemes: secSchemes},
		ProjectionVersion: ProjectionVersion,
		EntrypointID:      ep.EntrypointID,
		EntrypointDigest:  epDigest,
		Entrypoint:        projectEntrypointExt(ep),
		AuthAssumption:    authAssumption,
	}

	if err := ValidateDocument(doc); err != nil {
		return Result{}, fmt.Errorf("openapi self-validation failed: %w", err)
	}
	raw, err := MarshalCanonicalJSON(doc)
	if err != nil {
		return Result{}, err
	}
	sum := sha256.Sum256(raw)
	return Result{
		Document:         doc,
		JSON:             raw,
		SHA256:           hex.EncodeToString(sum[:]),
		EntrypointID:     ep.EntrypointID,
		EntrypointDigest: epDigest,
		OperationCount:   len(ops),
	}, nil
}

func selectEntrypoint(eps []agc.ContractEntrypoint, want string) (agc.ContractEntrypoint, error) {
	if len(eps) == 0 {
		return agc.ContractEntrypoint{}, errors.New("no entrypoints found in AGC ContractProjection")
	}
	if want == "" {
		if len(eps) > 1 {
			ids := make([]string, len(eps))
			for i, e := range eps {
				ids[i] = e.EntrypointID
			}
			slices.Sort(ids)
			return agc.ContractEntrypoint{}, fmt.Errorf("multiple entrypoints found (%s); specify --entrypoint", strings.Join(ids, ", "))
		}
		return eps[0], nil
	}
	for _, e := range eps {
		if e.EntrypointID == want {
			return e, nil
		}
	}
	return agc.ContractEntrypoint{}, fmt.Errorf("entrypoint %q not found", want)
}

func resolveAuthProjection(hasProtected bool, opts Options) (*AuthAssumption, map[string]*SecurityScheme, map[string][]string, error) {
	scheme := strings.TrimSpace(opts.AuthScheme)
	if !hasProtected {
		if scheme != "" {
			return nil, nil, nil, fmt.Errorf("--auth-scheme=%q specified, but selected entrypoint has no protected operations", scheme)
		}
		return nil, nil, nil, nil
	}
	switch scheme {
	case "":
		return nil, nil, nil, errors.New("selected entrypoint contains protected operations; specify --auth-scheme=bearer or --auth-scheme=cookie")
	case "bearer":
		return &AuthAssumption{Scheme: "bearer", Status: "DECLARED_UNVERIFIED"},
			map[string]*SecurityScheme{
				"bearerAuth": {Type: "http", Scheme: "bearer", Description: "Declared bearer authentication assumption (unverified against runtime Authenticator)."},
			},
			map[string][]string{"bearerAuth": {}},
			nil
	case "cookie":
		cookieName := strings.TrimSpace(opts.AuthCookieName)
		if cookieName == "" {
			cookieName = "session"
		}
		return &AuthAssumption{Scheme: "cookie", CookieName: cookieName, Status: "DECLARED_UNVERIFIED"},
			map[string]*SecurityScheme{
				"cookieAuth": {Type: "apiKey", In: "cookie", Name: cookieName, Description: "Declared cookie authentication assumption (unverified against runtime Authenticator)."},
			},
			map[string][]string{"cookieAuth": {}},
			nil
	default:
		return nil, nil, nil, fmt.Errorf("unsupported --auth-scheme %q (expected bearer or cookie)", scheme)
	}
}

func validateMethodAndPattern(op agc.ContractOperation) error {
	switch op.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return fmt.Errorf("operation %s: unsupported HTTP method %q", op.OperationID, op.Method)
	}
	if !strings.HasPrefix(op.RoutePattern, "/") || strings.Contains(op.RoutePattern, "{$}") || strings.Contains(op.RoutePattern, "...") {
		return fmt.Errorf("operation %s: unsupported route pattern %q", op.OperationID, op.RoutePattern)
	}
	return nil
}

func canonicalizePathTemplate(p string) string {
	return templateVarRegexp.ReplaceAllString(p, "{}")
}

func projectParameters(op agc.ContractOperation, fidelitySet map[string]bool) ([]Parameter, error) {
	var params []Parameter
	for _, f := range op.InputSchema.Path {
		if !f.InputRequired || f.InputNullable {
			return nil, fmt.Errorf("operation %s: path parameter %q must be required and non-nullable", op.OperationID, f.Name)
		}
		s, err := buildFieldSchema(f, true, fidelitySet)
		if err != nil {
			return nil, fmt.Errorf("operation %s path.%s: %w", op.OperationID, f.Name, err)
		}
		params = append(params, Parameter{
			Name:     f.Name,
			In:       "path",
			Required: true,
			Style:    "simple",
			Explode:  new(false),
			Schema:   s,
		})
	}
	for _, f := range op.InputSchema.Query {
		s, err := buildFieldSchema(f, true, fidelitySet)
		if err != nil {
			return nil, fmt.Errorf("operation %s query.%s: %w", op.OperationID, f.Name, err)
		}
		params = append(params, Parameter{
			Name:            f.Name,
			In:              "query",
			Required:        f.InputRequired,
			Style:           "form",
			Explode:         new(true),
			Schema:          s,
			DuplicatePolicy: "reject_duplicate_values_at_runtime",
		})
		fidelitySet["query_duplicate_rejection_outside_json_schema"] = true
	}
	seenHeaders := make(map[string]bool)
	for _, f := range op.InputSchema.Headers {
		lower := strings.ToLower(f.Name)
		if reservedHeaders[lower] {
			return nil, fmt.Errorf("operation %s: reserved HTTP header %q cannot be projected as Input.Headers parameter", op.OperationID, f.Name)
		}
		if seenHeaders[lower] {
			return nil, fmt.Errorf("operation %s: case-insensitive duplicate header %q", op.OperationID, f.Name)
		}
		seenHeaders[lower] = true
		s, err := buildFieldSchema(f, true, fidelitySet)
		if err != nil {
			return nil, fmt.Errorf("operation %s header.%s: %w", op.OperationID, f.Name, err)
		}
		params = append(params, Parameter{
			Name:            f.Name,
			In:              "header",
			Required:        f.InputRequired,
			Style:           "simple",
			Explode:         new(false),
			Schema:          s,
			DuplicatePolicy: "reject_duplicate_values_at_runtime",
		})
		fidelitySet["header_duplicate_rejection_outside_json_schema"] = true
	}
	return params, nil
}

func projectSuccessResponse(op agc.ContractOperation, fidelitySet map[string]bool) (string, Response, error) {
	status := op.SuccessStatus
	if status < 200 || status > 299 {
		return "", Response{}, fmt.Errorf("operation %s: invalid success status %d (must be 2xx)", op.OperationID, status)
	}
	if status == http.StatusNoContent {
		if len(op.OutputSchema) > 0 {
			return "", Response{}, fmt.Errorf("operation %s: 204 No Content cannot declare output fields", op.OperationID)
		}
		return "204", Response{Description: "No Content"}, nil
	}
	if status == http.StatusResetContent || status == http.StatusNotModified || (status >= 100 && status < 200) {
		return "", Response{}, fmt.Errorf("operation %s: status %d cannot carry a JSON response body", op.OperationID, status)
	}
	obj, err := buildObjectSchema(op.OutputSchema, false, fidelitySet)
	if err != nil {
		return "", Response{}, fmt.Errorf("operation %s output: %w", op.OperationID, err)
	}
	desc := http.StatusText(status)
	if desc == "" {
		desc = "Success"
	}
	return strconv.Itoa(status), Response{
		Description: desc,
		Content: map[string]MediaType{
			"application/json": {Schema: obj},
		},
	}, nil
}

func projectReliability(rel agc.ReliabilityContract) ReliabilityExtension {
	lim := rel.EffectiveLimits
	return ReliabilityExtension{
		Profile:               rel.Profile,
		DeadlineNs:            int64PtrString(lim.DeadlineNs),
		MaxBodyBytes:          int64PtrString(lim.MaxBodyBytes),
		MaxResponseBytes:      int64PtrString(lim.MaxResponseBytes),
		MaxProfileConcurrency: intPtrString(lim.MaxProfileConcurrency),
		MaxGlobalConcurrency:  intPtrString(lim.MaxGlobalConcurrency),
	}
}

func int64PtrString(p *int64) string {
	if p == nil {
		return "UNKNOWN"
	}
	return strconv.FormatInt(*p, 10)
}

func intPtrString(p *int) string {
	if p == nil {
		return "UNKNOWN"
	}
	return strconv.Itoa(*p)
}

func projectEntrypointExt(ep agc.ContractEntrypoint) *EntrypointExtension {
	var gc *string
	if ep.GlobalConcurrency != nil {
		gc = new(strconv.Itoa(*ep.GlobalConcurrency))
	}
	return &EntrypointExtension{
		GlobalConcurrency: gc,
		CSRF: &CSRFExtension{
			Mechanism:           ep.CSRFContract.Mechanism,
			TrustedOriginsState: ep.CSRFContract.TrustedOriginsState,
			TrustedOrigins:      ep.CSRFContract.TrustedOrigins,
			BypassPatterns:      ep.CSRFContract.BypassPatterns,
			Preconditions:       ep.CSRFContract.Preconditions,
			Scope:               ep.CSRFContract.Scope,
		},
	}
}

func computeSelectedEntrypointDigest(ep agc.ContractEntrypoint, ops []agc.ContractOperation) (string, error) {
	selected := struct {
		Entrypoint agc.ContractEntrypoint  `json:"entrypoint"`
		Operations []agc.ContractOperation `json:"operations"`
	}{
		Entrypoint: ep,
		Operations: ops,
	}
	b, err := schema.CanonicalJSON(selected)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}
