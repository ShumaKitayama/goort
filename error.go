package goort

import (
	"errors"
	"fmt"
	"net/http"
)

// ErrorCode is a stable, constant identifier for a declared domain error.
type ErrorCode string

// Reserved framework error codes (RFC 9457 Problem Details).
const (
	CodeInvalidJSON          = "INVALID_JSON"
	CodeInvalidType          = "INVALID_TYPE"
	CodeValidationFailed     = "VALIDATION_FAILED"
	CodeAmbiguousInput       = "AMBIGUOUS_INPUT"
	CodeUnauthenticated      = "UNAUTHENTICATED"
	CodeForbidden            = "FORBIDDEN"
	CodeNotFound             = "NOT_FOUND"
	CodeMethodNotAllowed     = "METHOD_NOT_ALLOWED"
	CodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMediaType = "UNSUPPORTED_MEDIA_TYPE"
	CodeInternalError        = "INTERNAL_ERROR"
	CodeOverloaded           = "OVERLOADED"
	CodeRequestTimeout       = "REQUEST_TIMEOUT"
)

var reservedErrorCodes = map[string]struct{}{
	CodeInvalidJSON:          {},
	CodeInvalidType:          {},
	CodeValidationFailed:     {},
	CodeAmbiguousInput:       {},
	CodeUnauthenticated:      {},
	CodeForbidden:            {},
	CodeNotFound:             {},
	CodeMethodNotAllowed:     {},
	CodePayloadTooLarge:      {},
	CodeUnsupportedMediaType: {},
	CodeInternalError:        {},
	CodeOverloaded:           {},
	CodeRequestTimeout:       {},
}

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
	seen := make(map[ErrorCode]struct{}, len(specs))
	out := make([]ErrorSpec, len(specs))
	for i, es := range specs {
		if es.Code == "" {
			return nil, errors.New("ErrorSpec.Code must not be empty")
		}
		if _, reserved := reservedErrorCodes[string(es.Code)]; reserved {
			return nil, fmt.Errorf("ErrorSpec.Code %q conflicts with reserved framework error code", es.Code)
		}
		if _, dup := seen[es.Code]; dup {
			return nil, fmt.Errorf("duplicate ErrorSpec.Code %q", es.Code)
		}
		if es.Status < 400 || es.Status > 599 || es.Status == http.StatusInternalServerError {
			return nil, fmt.Errorf("ErrorSpec %q has invalid HTTP status %d", es.Code, es.Status)
		}
		seen[es.Code] = struct{}{}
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
