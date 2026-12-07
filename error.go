package goort

import (
	"errors"
	"net/http"

	"github.com/ShumaKitayama/goort/internal/schema"
)

// ErrorCode is a stable, constant identifier for a declared domain error.
type ErrorCode string

// Reserved framework error codes (RFC 9457 Problem Details).
const (
	CodeInvalidJSON          = schema.CodeInvalidJSON
	CodeInvalidType          = schema.CodeInvalidType
	CodeValidationFailed     = schema.CodeValidationFailed
	CodeAmbiguousInput       = schema.CodeAmbiguousInput
	CodeUnauthenticated      = schema.CodeUnauthenticated
	CodeForbidden            = schema.CodeForbidden
	CodeCSRFRejected         = schema.CodeCSRFRejected
	CodeNotFound             = schema.CodeNotFound
	CodeMethodNotAllowed     = schema.CodeMethodNotAllowed
	CodePayloadTooLarge      = schema.CodePayloadTooLarge
	CodeUnsupportedMediaType = schema.CodeUnsupportedMediaType
	CodeInternalError        = schema.CodeInternalError
	CodeOverloaded           = schema.CodeOverloaded
	CodeRequestTimeout       = schema.CodeRequestTimeout
)

// ErrorSpec declares a domain error that a route may return to clients.
type ErrorSpec struct {
	Code   ErrorCode
	Status int
	Type   string
	Title  string
}

// ProblemDetails conforms to RFC 9457 (application/problem+json).
type ProblemDetails struct {
	Type   string `json:"type"`
	Title  string `json:"title"`
	Status int    `json:"status"`
	Detail string `json:"detail,omitzero"`
	Code   string `json:"code,omitzero"`
	Field  string `json:"field,omitzero"`
	Rule   string `json:"rule,omitzero"`
}

type codedError struct {
	code ErrorCode
}

func (e codedError) Error() string {
	return string(e.code)
}

// Fail returns an error carrying a declared ErrorCode. Wrapped Fail errors
// are matched via errors.AsType at the HTTP boundary.
func Fail(code ErrorCode) error {
	return codedError{code: code}
}

func extractErrorCode(err error) (ErrorCode, bool) {
	ce, ok := errors.AsType[codedError](err)
	if !ok {
		return "", false
	}
	return ce.code, true
}

func validateErrorSpecs(specs []ErrorSpec) ([]ErrorSpec, error) {
	if len(specs) == 0 {
		return nil, nil
	}
	rules := make([]schema.ErrorSpecRule, len(specs))
	for i, es := range specs {
		rules[i] = schema.ErrorSpecRule{Code: string(es.Code), Status: es.Status}
	}
	if err := schema.ValidateErrorSpecs(rules); err != nil {
		return nil, err
	}
	out := make([]ErrorSpec, len(specs))
	for i, es := range specs {
		if es.Title == "" {
			es.Title = http.StatusText(es.Status)
		}
		if es.Type == "" {
			es.Type = "https://goort.dev/problems/" + string(es.Code)
		}
		out[i] = es
	}
	return out, nil
}
