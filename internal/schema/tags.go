package schema

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// ParseGoortTag parses and validates `goort:"..."` constraints for a given WireFormat.
func ParseGoortTag(tag string, wf WireFormat) (required bool, c Constraints, err error) {
	if strings.TrimSpace(tag) == "" {
		return false, c, nil
	}
	seen := make(map[string]struct{})
	for part := range strings.SplitSeq(tag, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			return false, c, fmt.Errorf("empty rule in goort tag %q", tag)
		}
		key := part
		if k, _, hasEq := strings.Cut(part, "="); hasEq {
			key = k
		}
		if _, dup := seen[key]; dup {
			return false, c, fmt.Errorf("duplicate goort rule %q", key)
		}
		seen[key] = struct{}{}

		switch {
		case part == "non_sensitive":
			// Privacy declaration; consumed by ClassifyPrivacy, no constraint effect.
		case part == "required":
			required = true
		case part == "uuid":
			if wf != WireString && wf != WireSensitiveString {
				return false, c, fmt.Errorf("uuid rule requires string type (got %s)", wf)
			}
			c.UUID = true
		case part == "email":
			if wf != WireString && wf != WireSensitiveString {
				return false, c, fmt.Errorf("email rule requires string type (got %s)", wf)
			}
			c.Email = true
		case strings.HasPrefix(part, "min="):
			valStr := strings.TrimPrefix(part, "min=")
			if err := parseMinMax(&c, wf, valStr, true); err != nil {
				return false, c, err
			}
		case strings.HasPrefix(part, "max="):
			valStr := strings.TrimPrefix(part, "max=")
			if err := parseMinMax(&c, wf, valStr, false); err != nil {
				return false, c, err
			}
		case strings.HasPrefix(part, "minLen="):
			if wf != WireString && wf != WireSensitiveString {
				return false, c, fmt.Errorf("minLen rule requires string type (got %s)", wf)
			}
			n, err := strconv.Atoi(strings.TrimPrefix(part, "minLen="))
			if err != nil || n < 0 {
				return false, c, fmt.Errorf("invalid minLen rule %q", part)
			}
			c.MinLen = new(n)
		case strings.HasPrefix(part, "maxLen="):
			if wf != WireString && wf != WireSensitiveString {
				return false, c, fmt.Errorf("maxLen rule requires string type (got %s)", wf)
			}
			n, err := strconv.Atoi(strings.TrimPrefix(part, "maxLen="))
			if err != nil || n < 0 {
				return false, c, fmt.Errorf("invalid maxLen rule %q", part)
			}
			c.MaxLen = new(n)
		default:
			return false, c, fmt.Errorf("unsupported goort tag rule %q", part)
		}
	}

	if c.UUID && c.Email {
		return false, c, fmt.Errorf("uuid and email rules cannot be combined")
	}
	if c.MinInt != nil && c.MaxInt != nil && *c.MinInt > *c.MaxInt {
		return false, c, fmt.Errorf("min (%d) exceeds max (%d)", *c.MinInt, *c.MaxInt)
	}
	if c.MinFloat != nil && c.MaxFloat != nil && *c.MinFloat > *c.MaxFloat {
		return false, c, fmt.Errorf("min (%v) exceeds max (%v)", *c.MinFloat, *c.MaxFloat)
	}
	if c.MinLen != nil && c.MaxLen != nil && *c.MinLen > *c.MaxLen {
		return false, c, fmt.Errorf("minLen (%d) exceeds maxLen (%d)", *c.MinLen, *c.MaxLen)
	}
	return required, c, nil
}

// HasNonSensitiveTag reports whether a `goort:"..."` tag explicitly declares non_sensitive.
func HasNonSensitiveTag(tag string) bool {
	for part := range strings.SplitSeq(tag, ",") {
		if strings.TrimSpace(part) == "non_sensitive" {
			return true
		}
	}
	return false
}

// ClassifyPrivacy derives the PrivacyClass of a non-Sensitive[T] field.
// Containers (object/array) are structural and carry PrivacyNonSensitive; leaves are
// PrivacyUnknown unless explicitly tagged `goort:"non_sensitive"`.
func ClassifyPrivacy(wf WireFormat, tag string) PrivacyClass {
	switch wf {
	case WireObject, WireArray:
		return PrivacyNonSensitive
	}
	if HasNonSensitiveTag(tag) {
		return PrivacyNonSensitive
	}
	return PrivacyUnknown
}

func parseMinMax(c *Constraints, wf WireFormat, valStr string, isMin bool) error {
	switch wf {
	case WireInt32, WireInt64String, WireInt64Text:
		v, err := strconv.ParseInt(valStr, 10, 64)
		if err != nil {
			return fmt.Errorf("invalid integer bound %q: %w", valStr, err)
		}
		if wf == WireInt32 && (v < math.MinInt32 || v > math.MaxInt32) {
			return fmt.Errorf("int32 bound %d out of range", v)
		}
		if isMin {
			c.MinInt = new(v)
		} else {
			c.MaxInt = new(v)
		}
		return nil
	case WireFloat64:
		v, err := strconv.ParseFloat(valStr, 64)
		if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("invalid finite float64 bound %q", valStr)
		}
		if isMin {
			c.MinFloat = new(v)
		} else {
			c.MaxFloat = new(v)
		}
		return nil
	default:
		return fmt.Errorf("min/max rule requires numeric type (got %s)", wf)
	}
}

// ParseJSONTag parses a `json:"name,opts..."` tag, rejecting unsupported options such as omitempty.
func ParseJSONTag(tag string, fallback string) (wireName string, stringTag bool, omitzero bool, skip bool, err error) {
	if tag == "-" {
		return "", false, false, true, nil
	}
	if tag == "" {
		return fallback, false, false, false, nil
	}
	parts := strings.Split(tag, ",")
	wireName = parts[0]
	if wireName == "" {
		wireName = fallback
	}
	for _, opt := range parts[1:] {
		switch opt {
		case "string":
			stringTag = true
		case "omitzero":
			omitzero = true
		case "omitempty":
			return "", false, false, false, fmt.Errorf("json omitempty is not supported in P0a; use omitzero")
		default:
			return "", false, false, false, fmt.Errorf("unsupported json tag option %q", opt)
		}
	}
	return wireName, stringTag, omitzero, false, nil
}

// ValidateFieldRules enforces cross-field and source-specific schema rules,
// including R01 required/pointer/zero-value invariants shared by Runtime and AGC.
func ValidateFieldRules(src Source, f FieldSchema, stringTag, isPtr bool) error {
	if src == SourcePath || src == SourceQuery || src == SourceHeader {
		switch f.WireFormat {
		case WireArray, WireObject:
			return fmt.Errorf("%s.%s: %s is not supported in %s", src, f.Name, f.WireFormat, src)
		case WireSensitiveString:
			return fmt.Errorf("%s.%s: Sensitive is only allowed in body", src, f.Name)
		}
	}
	if src == SourcePath && isPtr {
		return fmt.Errorf("%s.%s: pointer type is not supported in path", src, f.Name)
	}
	if src != SourceOutput {
		if f.InputRequired && isPtr {
			return fmt.Errorf("%s.%s: required pointer input (*T) is not supported; use non-pointer T", src, f.Name)
		}
		if !f.InputRequired && !isPtr && f.Name != "" {
			if err := validateZeroValueSatisfiesConstraints(src, f); err != nil {
				return err
			}
		}
	}
	if src == SourceOutput && f.Privacy == PrivacySensitive {
		return fmt.Errorf("output.%s: Sensitive is forbidden in response output", f.Name)
	}
	if f.WireFormat == WireInt64String && !stringTag {
		return fmt.Errorf("%s.%s: int64 in %s must declare json:\",string\"", src, f.Name, src)
	}
	if stringTag && f.WireFormat != WireInt64String {
		return fmt.Errorf("%s.%s: json:\",string\" is only supported on int64 in P0a", src, f.Name)
	}
	if f.Element != nil {
		if f.Element.WireFormat == WireInt64String || f.Element.WireFormat == WireInt64Text {
			return fmt.Errorf("%s.%s: int64 slice elements cannot guarantee json:\",string\" wire format in P0a", src, f.Name)
		}
		if src == SourceOutput && f.Element.Privacy == PrivacySensitive {
			return fmt.Errorf("output.%s: Sensitive is forbidden in response output", f.Name)
		}
	}
	return nil
}

func validateZeroValueSatisfiesConstraints(src Source, f FieldSchema) error {
	c := f.Constraints
	switch f.WireFormat {
	case WireString, WireSensitiveString, WireRFC3339:
		if c.MinLen != nil && *c.MinLen > 0 {
			return fmt.Errorf("%s.%s: optional non-pointer string with minLen=%d cannot satisfy constraint when omitted; use *string or required", src, f.Name, *c.MinLen)
		}
		if c.UUID {
			return fmt.Errorf("%s.%s: optional non-pointer string with uuid cannot satisfy constraint when omitted; use *string or required", src, f.Name)
		}
		if c.Email {
			return fmt.Errorf("%s.%s: optional non-pointer string with email cannot satisfy constraint when omitted; use *string or required", src, f.Name)
		}
	case WireInt32, WireInt64String, WireInt64Text:
		if c.MinInt != nil && *c.MinInt > 0 {
			return fmt.Errorf("%s.%s: optional non-pointer int with min=%d cannot satisfy constraint when omitted; use pointer or required", src, f.Name, *c.MinInt)
		}
		if c.MaxInt != nil && *c.MaxInt < 0 {
			return fmt.Errorf("%s.%s: optional non-pointer int with max=%d cannot satisfy constraint when omitted; use pointer or required", src, f.Name, *c.MaxInt)
		}
	case WireFloat64:
		if c.MinFloat != nil && *c.MinFloat > 0 {
			return fmt.Errorf("%s.%s: optional non-pointer float64 with min=%v cannot satisfy constraint when omitted; use *float64 or required", src, f.Name, *c.MinFloat)
		}
		if c.MaxFloat != nil && *c.MaxFloat < 0 {
			return fmt.Errorf("%s.%s: optional non-pointer float64 with max=%v cannot satisfy constraint when omitted; use *float64 or required", src, f.Name, *c.MaxFloat)
		}
	case WireObject:
		for _, ch := range f.Children {
			if ch.InputRequired {
				return fmt.Errorf("%s.%s: optional non-pointer object cannot contain required child %s; use pointer or required", src, f.Name, ch.Name)
			}
			if !ch.InputNullable {
				if err := validateZeroValueSatisfiesConstraints(src, ch); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
