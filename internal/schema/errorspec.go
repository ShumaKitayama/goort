package schema

import (
	"errors"
	"fmt"
	"net/http"
)

// Reserved framework error codes (RFC 9457 Problem Details).
const (
	CodeInvalidJSON          = "INVALID_JSON"
	CodeInvalidType          = "INVALID_TYPE"
	CodeValidationFailed     = "VALIDATION_FAILED"
	CodeAmbiguousInput       = "AMBIGUOUS_INPUT"
	CodeUnauthenticated      = "UNAUTHENTICATED"
	CodeForbidden            = "FORBIDDEN"
	CodeCSRFRejected         = "CSRF_REJECTED"
	CodeNotFound             = "NOT_FOUND"
	CodeMethodNotAllowed     = "METHOD_NOT_ALLOWED"
	CodePayloadTooLarge      = "PAYLOAD_TOO_LARGE"
	CodeUnsupportedMediaType = "UNSUPPORTED_MEDIA_TYPE"
	CodeInternalError        = "INTERNAL_ERROR"
	CodeOverloaded           = "OVERLOADED"
	CodeRequestTimeout       = "REQUEST_TIMEOUT"
)

var reservedErrorCodes = map[string]bool{
	CodeInvalidJSON:          true,
	CodeInvalidType:          true,
	CodeValidationFailed:     true,
	CodeAmbiguousInput:       true,
	CodeUnauthenticated:      true,
	CodeForbidden:            true,
	CodeCSRFRejected:         true,
	CodeNotFound:             true,
	CodeMethodNotAllowed:     true,
	CodePayloadTooLarge:      true,
	CodeUnsupportedMediaType: true,
	CodeInternalError:        true,
	CodeOverloaded:           true,
	CodeRequestTimeout:       true,
}

// IsReservedErrorCode reports whether code is reserved by the GOort runtime framework.
func IsReservedErrorCode(code string) bool {
	return reservedErrorCodes[code]
}

// ErrorSpecRule holds the minimal fields required to validate a declared domain error
// identically across runtime registration and static OpenAPI projection.
type ErrorSpecRule struct {
	Code   string
	Status int
}

// ValidateErrorSpecs enforces runtime ErrorSpec invariants:
// non-empty Code, no reserved framework code collision, no duplicate Code,
// and HTTP status in 400..599 excluding 500.
func ValidateErrorSpecs(specs []ErrorSpecRule) error {
	if len(specs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(specs))
	for _, es := range specs {
		if es.Code == "" {
			return errors.New("ErrorSpec.Code must not be empty")
		}
		if reservedErrorCodes[es.Code] {
			return fmt.Errorf("ErrorSpec.Code %q conflicts with reserved framework error code", es.Code)
		}
		if _, dup := seen[es.Code]; dup {
			return fmt.Errorf("duplicate ErrorSpec.Code %q", es.Code)
		}
		if es.Status < 400 || es.Status > 599 || es.Status == http.StatusInternalServerError {
			return fmt.Errorf("ErrorSpec %q has invalid HTTP status %d", es.Code, es.Status)
		}
		seen[es.Code] = struct{}{}
	}
	return nil
}
