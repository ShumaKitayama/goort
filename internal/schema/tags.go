package schema

import (
	"fmt"
	"strconv"
	"strings"
)

// ParseGoortTag parses the `goort:"..."` validation tag into ValidationRules.
func ParseGoortTag(tag string) (ValidationRules, error) {
	var rules ValidationRules
	if strings.TrimSpace(tag) == "" {
		return rules, nil
	}
	for _, part := range strings.Split(tag, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		switch {
		case part == "required":
			rules.Required = true
		case part == "uuid":
			rules.UUID = true
		case part == "email":
			rules.Email = true
		case strings.HasPrefix(part, "min="):
			val, err := strconv.ParseInt(strings.TrimPrefix(part, "min="), 10, 64)
			if err != nil {
				return rules, fmt.Errorf("invalid min rule %q: %w", part, err)
			}
			rules.Min = &val
		case strings.HasPrefix(part, "max="):
			val, err := strconv.ParseInt(strings.TrimPrefix(part, "max="), 10, 64)
			if err != nil {
				return rules, fmt.Errorf("invalid max rule %q: %w", part, err)
			}
			rules.Max = &val
		default:
			return rules, fmt.Errorf("unsupported goort tag rule %q", part)
		}
	}
	return rules, nil
}

// ParseJSONTag parses a `json:"name,opts..."` tag.
func ParseJSONTag(tag string, fallback string) (wireName string, stringEncoded bool, omitzero bool, skip bool) {
	if tag == "-" {
		return "", false, false, true
	}
	if tag == "" {
		return fallback, false, false, false
	}
	parts := strings.Split(tag, ",")
	wireName = parts[0]
	if wireName == "" {
		wireName = fallback
	}
	for _, opt := range parts[1:] {
		switch opt {
		case "string":
			stringEncoded = true
		case "omitzero":
			omitzero = true
		}
	}
	return wireName, stringEncoded, omitzero, false
}

// ValidateFieldContract enforces common wire schema rules shared by AGC and runtime reflect.
func ValidateFieldContract(location string, f FieldSchema) error {
	switch f.Type {
	case "string", "bool", "int32", "int64", "sensitive_string":
	default:
		return fmt.Errorf("unsupported wire type %q for field %s.%s", f.Type, location, f.GoName)
	}
	if f.Type == "int64" && !f.StringEncoded {
		return fmt.Errorf("int64 field %s.%s must declare json:\",string\" wire encoding", location, f.GoName)
	}
	if f.Sensitive && location == "output" {
		return fmt.Errorf("Sensitive field %s is forbidden in response output", f.GoName)
	}
	if f.Sensitive && location != "body" {
		return fmt.Errorf("Sensitive field %s is only allowed in request body (got %s)", f.GoName, location)
	}
	if (f.Rules.Min != nil || f.Rules.Max != nil) && f.Type != "int32" && f.Type != "int64" {
		return fmt.Errorf("min/max rules on %s.%s require integer type (got %s)", location, f.GoName, f.Type)
	}
	return nil
}
