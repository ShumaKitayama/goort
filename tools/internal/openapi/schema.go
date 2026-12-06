package openapi

import (
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/ShumaKitayama/goort/internal/schema"
)

func buildFieldSchema(f schema.FieldSchema, isInput bool, fidelitySet map[string]bool) (*Schema, error) {
	if isInput && f.InputRequired && f.InputNullable {
		return nil, fmt.Errorf("contradictory schema flags on input.%s: both inputRequired and inputNullable are true", f.Name)
	}
	if !isInput && f.Privacy == schema.PrivacySensitive {
		return nil, fmt.Errorf("output.%s: Sensitive is forbidden in response output", f.Name)
	}

	s := &Schema{}
	switch f.WireFormat {
	case schema.WireString:
		s.Type = "string"
		if err := applyStringConstraints(s, f.Constraints, fidelitySet); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		s.Privacy = string(f.Privacy)

	case schema.WireSensitiveString:
		if !isInput {
			return nil, fmt.Errorf("output.%s: sensitive_string is forbidden in response output", f.Name)
		}
		s.Type = "string"
		s.WriteOnly = true
		if err := applyStringConstraints(s, f.Constraints, fidelitySet); err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		s.Privacy = string(f.Privacy)

	case schema.WireBool:
		s.Type = "boolean"
		s.Privacy = string(f.Privacy)

	case schema.WireInt32:
		s.Type = "integer"
		s.Format = "int32"
		minVal := int64(math.MinInt32)
		maxVal := int64(math.MaxInt32)
		if f.Constraints.MinInt != nil && *f.Constraints.MinInt > minVal {
			minVal = *f.Constraints.MinInt
		}
		if f.Constraints.MaxInt != nil && *f.Constraints.MaxInt < maxVal {
			maxVal = *f.Constraints.MaxInt
		}
		if minVal > maxVal {
			return nil, fmt.Errorf("%s: effective int32 range [%d,%d] is empty", f.Name, minVal, maxVal)
		}
		s.Minimum = new(float64(minVal))
		s.Maximum = new(float64(maxVal))
		s.Privacy = string(f.Privacy)

	case schema.WireInt64String, schema.WireInt64Text:
		s.Type = "string"
		s.WireFormat = string(f.WireFormat)
		if f.WireFormat == schema.WireInt64String {
			// Matches internal/binding/json.go isStrictInt64String: optional '-' followed by ASCII digits.
			s.Pattern = "^-?[0-9]+$"
		} else {
			// Matches strconv.ParseInt(..., 10, 64) used by Path/Query/Header scalar binding.
			s.Pattern = "^[+-]?[0-9]+$"
		}
		minVal := int64(math.MinInt64)
		maxVal := int64(math.MaxInt64)
		if f.Constraints.MinInt != nil && *f.Constraints.MinInt > minVal {
			minVal = *f.Constraints.MinInt
		}
		if f.Constraints.MaxInt != nil && *f.Constraints.MaxInt < maxVal {
			maxVal = *f.Constraints.MaxInt
		}
		if minVal > maxVal {
			return nil, fmt.Errorf("%s: effective int64 range [%d,%d] is empty", f.Name, minVal, maxVal)
		}
		s.Int64Range = &Int64RangeExtension{
			Minimum: strconv.FormatInt(minVal, 10),
			Maximum: strconv.FormatInt(maxVal, 10),
		}
		s.Privacy = string(f.Privacy)
		fidelitySet["int64_range_enforced_via_extension"] = true

	case schema.WireFloat64:
		s.Type = "number"
		s.Format = "double"
		if f.Constraints.MinFloat != nil {
			if math.IsNaN(*f.Constraints.MinFloat) || math.IsInf(*f.Constraints.MinFloat, 0) {
				return nil, fmt.Errorf("%s: non-finite minFloat", f.Name)
			}
			s.Minimum = new(*f.Constraints.MinFloat)
		}
		if f.Constraints.MaxFloat != nil {
			if math.IsNaN(*f.Constraints.MaxFloat) || math.IsInf(*f.Constraints.MaxFloat, 0) {
				return nil, fmt.Errorf("%s: non-finite maxFloat", f.Name)
			}
			s.Maximum = new(*f.Constraints.MaxFloat)
		}
		s.Privacy = string(f.Privacy)
		fidelitySet["float64_finite_only_at_runtime"] = true

	case schema.WireRFC3339:
		s.Type = "string"
		s.Format = "date-time"
		s.Validation = "go_time_rfc3339"
		s.Privacy = string(f.Privacy)
		fidelitySet["rfc3339_go_time_semantics"] = true

	case schema.WireObject:
		obj, err := buildObjectSchema(f.Children, isInput, fidelitySet)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Name, err)
		}
		s = obj

	case schema.WireArray:
		if f.Element == nil {
			return nil, fmt.Errorf("%s: array field missing element schema", f.Name)
		}
		elemSchema, err := buildFieldSchema(*f.Element, isInput, fidelitySet)
		if err != nil {
			return nil, fmt.Errorf("%s element: %w", f.Name, err)
		}
		s.Type = "array"
		s.Items = elemSchema

	default:
		return nil, fmt.Errorf("%s: unsupported wireFormat %q", f.Name, f.WireFormat)
	}

	if !isInput && f.OutputOmission == schema.OmitOmitzero {
		s.Omission = string(schema.OmitOmitzero)
	}

	nullable := (isInput && f.InputNullable) || (!isInput && f.OutputNullable)
	if nullable {
		// Isolate non-null constraints/subschemas from the JSON null branch (OAS 3.1).
		return &Schema{
			AnyOf: []*Schema{
				s,
				{Type: "null"},
			},
		}, nil
	}
	return s, nil
}

func applyStringConstraints(s *Schema, c schema.Constraints, fidelitySet map[string]bool) error {
	if c.MinLen != nil {
		s.MinLength = new(*c.MinLen)
	}
	if c.MaxLen != nil {
		s.MaxLength = new(*c.MaxLen)
	}
	if c.UUID && c.Email {
		return fmt.Errorf("uuid and email constraints cannot be combined")
	}
	if c.UUID {
		s.Format = "uuid"
		s.Validation = "goort_uuid_parse"
		fidelitySet["uuid_goort_parser_semantics"] = true
	}
	if c.Email {
		s.Format = "email"
		s.Validation = "goort_mail_parse_address"
		fidelitySet["email_net_mail_semantics"] = true
	}
	return nil
}

func buildObjectSchema(fields []schema.FieldSchema, isInput bool, fidelitySet map[string]bool) (*Schema, error) {
	props := make(map[string]*Schema, len(fields))
	req := make([]string, 0, len(fields))
	for _, f := range fields {
		if _, dup := props[f.Name]; dup {
			return nil, fmt.Errorf("duplicate field %q", f.Name)
		}
		fs, err := buildFieldSchema(f, isInput, fidelitySet)
		if err != nil {
			return nil, err
		}
		props[f.Name] = fs
		if isInput {
			if f.InputRequired {
				req = append(req, f.Name)
			}
		} else {
			if f.OutputOmission != schema.OmitOmitzero {
				req = append(req, f.Name)
			}
		}
	}
	slices.Sort(req)

	var addl *bool
	if isInput {
		addl = new(false)
	}
	return &Schema{
		Type:                 "object",
		Properties:           props,
		Required:             req,
		AdditionalProperties: addl,
	}, nil
}
