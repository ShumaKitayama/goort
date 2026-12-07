package openapi

import (
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func problemDetailsComponentSchema() *Schema {
	return &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"type":   {Type: "string"},
			"title":  {Type: "string"},
			"status": {Type: "integer", Format: "int32"},
			"detail": {Type: "string"},
			"code":   {Type: "string"},
			"field":  {Type: "string"},
			"rule":   {Type: "string"},
		},
		Required: []string{"type", "title", "status"},
	}
}

type problemVariant struct {
	Status   int
	Code     string
	Type     string
	AltTypes []string
	Title    string
	Kind     string // "declared" | "framework"
}

func buildErrorResponses(op agc.ContractOperation, hasBody bool, hasParams bool) (map[string]Response, error) {
	byStatus := make(map[int][]problemVariant)
	seenCode := make(map[string]problemVariant)

	addVariant := func(pv problemVariant) error {
		if prev, exists := seenCode[pv.Code]; exists {
			if prev.Status != pv.Status || prev.Type != pv.Type || prev.Title != pv.Title || prev.Kind != pv.Kind {
				return fmt.Errorf("operation %s: error code %q collision (%+v vs %+v)", op.OperationID, pv.Code, prev, pv)
			}
			return nil
		}
		seenCode[pv.Code] = pv
		byStatus[pv.Status] = append(byStatus[pv.Status], pv)
		return nil
	}

	// 1. Declared domain errors (shared validator with runtime error.go validateErrorSpecs).
	rules := make([]schema.ErrorSpecRule, len(op.ErrorSpecs))
	for i, es := range op.ErrorSpecs {
		rules[i] = schema.ErrorSpecRule{Code: es.Code, Status: es.Status}
	}
	if err := schema.ValidateErrorSpecs(rules); err != nil {
		return nil, fmt.Errorf("operation %s: %w", op.OperationID, err)
	}
	for _, es := range op.ErrorSpecs {
		if err := addVariant(problemVariant{
			Status: es.Status,
			Code:   es.Code,
			Type:   es.Type,
			Title:  es.Title,
			Kind:   "declared",
		}); err != nil {
			return nil, err
		}
	}

	// 2. Actual framework errors from internal/runtime/pipeline.go, internal/binding, and error.go.
	// Note: internal/runtime/pipeline.go:278 formats BindError.Type as "https://goort.dev/problems/" + bErr.Code
	// (uppercase code), whereas pipeline-level errors use lowercase slugs.
	if hasBody || hasParams {
		validationAlt := []string(nil)
		if op.Access.Level == "tenant" {
			// pipeline.go:261 emits lowercase "validation-failed" when tenant path parameter is missing.
			validationAlt = []string{"https://goort.dev/problems/validation-failed"}
		}
		for _, v := range []problemVariant{
			{Status: http.StatusBadRequest, Code: "INVALID_JSON", Type: "https://goort.dev/problems/INVALID_JSON", Title: "Bad Request", Kind: "framework"},
			{Status: http.StatusBadRequest, Code: "INVALID_TYPE", Type: "https://goort.dev/problems/INVALID_TYPE", Title: "Bad Request", Kind: "framework"},
			{Status: http.StatusBadRequest, Code: "VALIDATION_FAILED", Type: "https://goort.dev/problems/VALIDATION_FAILED", AltTypes: validationAlt, Title: "Bad Request", Kind: "framework"},
		} {
			if err := addVariant(v); err != nil {
				return nil, err
			}
		}
	}
	if len(op.InputSchema.Query) > 0 || len(op.InputSchema.Headers) > 0 {
		if err := addVariant(problemVariant{
			Status: http.StatusBadRequest, Code: "AMBIGUOUS_INPUT", Type: "https://goort.dev/problems/AMBIGUOUS_INPUT", Title: "Bad Request", Kind: "framework",
		}); err != nil {
			return nil, err
		}
	}
	if op.Access.Level != "public" {
		if err := addVariant(problemVariant{
			Status: http.StatusUnauthorized, Code: "UNAUTHENTICATED", Type: "https://goort.dev/problems/unauthenticated", Title: "Unauthorized", Kind: "framework",
		}); err != nil {
			return nil, err
		}
		if err := addVariant(problemVariant{
			Status: http.StatusForbidden, Code: "FORBIDDEN", Type: "https://goort.dev/problems/forbidden", Title: "Forbidden", Kind: "framework",
		}); err != nil {
			return nil, err
		}
	}
	if op.Method == http.MethodPost || op.Method == http.MethodPut || op.Method == http.MethodPatch || op.Method == http.MethodDelete {
		if err := addVariant(problemVariant{
			Status: http.StatusForbidden, Code: "CSRF_REJECTED", Type: "https://goort.dev/problems/csrf-rejected", Title: "Forbidden", Kind: "framework",
		}); err != nil {
			return nil, err
		}
	}
	if hasBody {
		if err := addVariant(problemVariant{
			Status: http.StatusRequestEntityTooLarge, Code: "PAYLOAD_TOO_LARGE", Type: "https://goort.dev/problems/PAYLOAD_TOO_LARGE", Title: "Payload Too Large", Kind: "framework",
		}); err != nil {
			return nil, err
		}
		if err := addVariant(problemVariant{
			Status: http.StatusUnsupportedMediaType, Code: "UNSUPPORTED_MEDIA_TYPE", Type: "https://goort.dev/problems/UNSUPPORTED_MEDIA_TYPE", Title: "Unsupported Media Type", Kind: "framework",
		}); err != nil {
			return nil, err
		}
	}
	for _, v := range []problemVariant{
		{Status: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Type: "https://goort.dev/problems/internal-error", Title: "Internal Server Error", Kind: "framework"},
		{Status: http.StatusServiceUnavailable, Code: "OVERLOADED", Type: "https://goort.dev/problems/overloaded", Title: "Service Unavailable", Kind: "framework"},
		{Status: http.StatusGatewayTimeout, Code: "REQUEST_TIMEOUT", Type: "https://goort.dev/problems/timeout", Title: "Gateway Timeout", Kind: "framework"},
	} {
		if err := addVariant(v); err != nil {
			return nil, err
		}
	}

	out := make(map[string]Response, len(byStatus))
	for status, variants := range byStatus {
		slices.SortFunc(variants, func(a, b problemVariant) int {
			if a.Code < b.Code {
				return -1
			}
			if a.Code > b.Code {
				return 1
			}
			return 0
		})
		var schemaObj *Schema
		if len(variants) == 1 {
			schemaObj = problemVariantSchema(variants[0])
		} else {
			branches := make([]*Schema, len(variants))
			for i, pv := range variants {
				branches[i] = problemVariantSchema(pv)
			}
			schemaObj = &Schema{OneOf: branches}
		}
		desc := http.StatusText(status)
		if desc == "" {
			if len(variants) == 1 && strings.TrimSpace(variants[0].Title) != "" {
				desc = variants[0].Title
			} else {
				desc = fmt.Sprintf("HTTP %d Error", status)
			}
		}
		out[strconv.Itoa(status)] = Response{
			Description: desc,
			Content: map[string]MediaType{
				"application/problem+json": {Schema: schemaObj},
			},
		}
	}
	return out, nil
}

func problemVariantSchema(pv problemVariant) *Schema {
	typeSchema := &Schema{Const: pv.Type}
	if len(pv.AltTypes) > 0 {
		enumVals := make([]any, 0, 1+len(pv.AltTypes))
		enumVals = append(enumVals, pv.Type)
		for _, alt := range pv.AltTypes {
			enumVals = append(enumVals, alt)
		}
		typeSchema = &Schema{Enum: enumVals}
	}
	return &Schema{
		AllOf: []*Schema{
			{Ref: "#/components/schemas/ProblemDetails"},
			{
				Type: "object",
				Properties: map[string]*Schema{
					"status": {Const: pv.Status},
					"code":   {Const: pv.Code},
					"type":   typeSchema,
					"title":  {Const: pv.Title},
				},
				Required: []string{"status", "code", "type", "title"},
			},
		},
	}
}
