package binding

import (
	"fmt"
	"math"
	"net/http"
	"net/mail"
	"reflect"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/ShumaKitayama/goort/internal/privacy"
	"github.com/ShumaKitayama/goort/internal/schema"
)

// BindError represents a safe, non-leaking input binding or validation failure.
type BindError struct {
	Status int
	Code   string
	Title  string
	Detail string
	Field  string
	Rule   string
}

func validationErr(field, rule, detail string) *BindError {
	return &BindError{
		Status: http.StatusBadRequest,
		Code:   "VALIDATION_FAILED",
		Title:  "Bad Request",
		Detail: detail,
		Field:  field,
		Rule:   rule,
	}
}

func validateScalarValue(v reflect.Value, fs schema.FieldSchema, isPtr bool) *BindError {
	if isPtr {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch fs.WireFormat {
	case schema.WireString:
		return validateStringConstraints(fs.Name, v.String(), fs.Constraints)
	case schema.WireInt32, schema.WireInt64String, schema.WireInt64Text:
		return validateIntConstraints(fs.Name, v.Int(), fs.Constraints)
	case schema.WireFloat64:
		return validateFloatConstraints(fs.Name, v.Float(), fs.Constraints)
	default:
		return nil
	}
}

func validateObjectValue(v reflect.Value, plan *ObjectPlan) *BindError {
	if plan == nil {
		return nil
	}
	for i := range plan.Fields {
		fp := &plan.Fields[i]
		fv := v.Field(fp.Index)
		if fp.IsPointer {
			if fv.IsNil() {
				continue
			}
			fv = fv.Elem()
		}
		if err := validateBodyFieldValue(fv, fp); err != nil {
			return err
		}
	}
	return nil
}

func validateBodyFieldValue(fv reflect.Value, fp *BodyFieldPlan) *BindError {
	fs := fp.Schema
	switch fs.WireFormat {
	case schema.WireSensitiveString:
		s := fv.Interface().(privacy.Sensitive[string])
		if fs.Constraints.MinLen != nil && privacy.RuneLen(s) < *fs.Constraints.MinLen {
			return validationErr(fs.Name, "minLen", fmt.Sprintf("field %s violates minLen", fs.Name))
		}
		if fs.Constraints.MaxLen != nil && privacy.RuneLen(s) > *fs.Constraints.MaxLen {
			return validationErr(fs.Name, "maxLen", fmt.Sprintf("field %s violates maxLen", fs.Name))
		}
		if fs.Constraints.Email {
			if err := privacy.ValidateEmail(s); err != nil {
				return validationErr(fs.Name, "email", fmt.Sprintf("field %s failed email validation", fs.Name))
			}
		}
	case schema.WireString:
		return validateStringConstraints(fs.Name, fv.String(), fs.Constraints)
	case schema.WireInt32, schema.WireInt64String:
		return validateIntConstraints(fs.Name, fv.Int(), fs.Constraints)
	case schema.WireFloat64:
		return validateFloatConstraints(fs.Name, fv.Float(), fs.Constraints)
	case schema.WireObject:
		return validateObjectValue(fv, fp.Children)
	case schema.WireArray:
		if fp.Elem != nil {
			for j := range fv.Len() {
				elem := fv.Index(j)
				if fp.Elem.IsPointer {
					if elem.IsNil() {
						continue
					}
					elem = elem.Elem()
				}
				if err := validateBodyFieldValue(elem, fp.Elem); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func validateStringConstraints(field, val string, c schema.Constraints) *BindError {
	if c.MinLen != nil || c.MaxLen != nil {
		n := utf8.RuneCountInString(val)
		if c.MinLen != nil && n < *c.MinLen {
			return validationErr(field, "minLen", fmt.Sprintf("field %s length must be >= %d", field, *c.MinLen))
		}
		if c.MaxLen != nil && n > *c.MaxLen {
			return validationErr(field, "maxLen", fmt.Sprintf("field %s length must be <= %d", field, *c.MaxLen))
		}
	}
	if c.UUID {
		if _, err := uuid.Parse(val); err != nil {
			return validationErr(field, "uuid", fmt.Sprintf("field %s must be a valid UUID", field))
		}
	}
	if c.Email {
		if err := validateEmailString(val); err != nil {
			return validationErr(field, "email", fmt.Sprintf("field %s failed email validation", field))
		}
	}
	return nil
}

func validateEmailString(v string) error {
	if v == "" || strings.ContainsAny(v, " \t\r\n") {
		return privacy.ErrInvalidEmail
	}
	addr, err := mail.ParseAddress(v)
	if err != nil || addr.Address != v {
		return privacy.ErrInvalidEmail
	}
	at := strings.LastIndexByte(v, '@')
	if at <= 0 || at >= len(v)-1 {
		return privacy.ErrInvalidEmail
	}
	domain := v[at+1:]
	if !strings.Contains(domain, ".") || strings.HasPrefix(domain, ".") || strings.HasSuffix(domain, ".") {
		return privacy.ErrInvalidEmail
	}
	return nil
}

func validateIntConstraints(field string, val int64, c schema.Constraints) *BindError {
	if c.MinInt != nil && val < *c.MinInt {
		return validationErr(field, "min", fmt.Sprintf("field %s must be >= %d", field, *c.MinInt))
	}
	if c.MaxInt != nil && val > *c.MaxInt {
		return validationErr(field, "max", fmt.Sprintf("field %s must be <= %d", field, *c.MaxInt))
	}
	return nil
}

func validateFloatConstraints(field string, val float64, c schema.Constraints) *BindError {
	if math.IsNaN(val) || math.IsInf(val, 0) {
		return &BindError{
			Status: http.StatusBadRequest,
			Code:   "INVALID_TYPE",
			Title:  "Bad Request",
			Detail: fmt.Sprintf("field %s must be a finite number", field),
			Field:  field,
		}
	}
	if c.MinFloat != nil && val < *c.MinFloat {
		return validationErr(field, "min", fmt.Sprintf("field %s must be >= %v", field, *c.MinFloat))
	}
	if c.MaxFloat != nil && val > *c.MaxFloat {
		return validationErr(field, "max", fmt.Sprintf("field %s must be <= %v", field, *c.MaxFloat))
	}
	return nil
}
