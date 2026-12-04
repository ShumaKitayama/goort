package schema

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/goort-dev/goort/internal/privacy"
)

var sensitiveStringType = reflect.TypeFor[privacy.Sensitive[string]]()

// BuildInputFromReflect extracts a normalized InputSchema from an input struct type.
func BuildInputFromReflect(inputType reflect.Type) (InputSchema, error) {
	var schema InputSchema
	if inputType == nil {
		return schema, nil
	}
	if inputType.Kind() == reflect.Pointer {
		inputType = inputType.Elem()
	}
	if inputType.Kind() != reflect.Struct {
		return schema, fmt.Errorf("input type must be a struct, got %s", inputType.Kind())
	}

	for i := range inputType.NumField() {
		sec := inputType.Field(i)
		if sec.Anonymous {
			return schema, fmt.Errorf("anonymous embedded section %s is not supported", sec.Name)
		}
		if sec.Type.Kind() != reflect.Struct {
			return schema, fmt.Errorf("input section %s must be a struct, got %s", sec.Name, sec.Type.Kind())
		}
		switch sec.Name {
		case "Path":
			fields, err := extractSectionFields("path", sec.Type)
			if err != nil {
				return schema, err
			}
			schema.Path = fields
		case "Query":
			fields, err := extractSectionFields("query", sec.Type)
			if err != nil {
				return schema, err
			}
			schema.Query = fields
		case "Headers":
			fields, err := extractSectionFields("header", sec.Type)
			if err != nil {
				return schema, err
			}
			schema.Headers = fields
		case "Body":
			fields, err := extractSectionFields("body", sec.Type)
			if err != nil {
				return schema, err
			}
			schema.Body = fields
		default:
			return schema, fmt.Errorf("unsupported input section %q (allowed: Path, Query, Headers, Body)", sec.Name)
		}
	}
	return schema, nil
}

// BuildOutputFromReflect extracts normalized output FieldSchemas from an output struct type.
func BuildOutputFromReflect(outputType reflect.Type) ([]FieldSchema, error) {
	if outputType == nil {
		return nil, nil
	}
	if outputType.Kind() == reflect.Pointer {
		outputType = outputType.Elem()
	}
	if outputType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("output type must be a struct, got %s", outputType.Kind())
	}
	return extractSectionFields("output", outputType)
}

func extractSectionFields(location string, st reflect.Type) ([]FieldSchema, error) {
	fields := make([]FieldSchema, 0, st.NumField())
	for i := range st.NumField() {
		sf := st.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Anonymous {
			return nil, fmt.Errorf("anonymous embedded field %s.%s is not supported", location, sf.Name)
		}
		rules, err := ParseGoortTag(sf.Tag.Get("goort"))
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", location, sf.Name, err)
		}

		wireType, nullable, isSensitive, err := classifyReflectType(sf.Type)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", location, sf.Name, err)
		}

		var wireName string
		var stringEncoded bool
		var optional bool
		switch location {
		case "path", "query", "header":
			wireName = sf.Tag.Get(location)
			if wireName == "" {
				return nil, fmt.Errorf("%s.%s missing %s struct tag", location, sf.Name, location)
			}
			optional = !rules.Required
		case "body", "output":
			var skip bool
			wireName, stringEncoded, optional, skip = ParseJSONTag(sf.Tag.Get("json"), sf.Name)
			if skip {
				continue
			}
			if !rules.Required && nullable {
				optional = true
			}
			if location == "output" && !optional {
				// Output non-omitzero fields are always present in JSON responses.
				optional = false
			}
		}

		fs := FieldSchema{
			GoName:        sf.Name,
			WireName:      wireName,
			Type:          wireType,
			Nullable:      nullable,
			Optional:      optional,
			StringEncoded: stringEncoded,
			Sensitive:     isSensitive,
			Rules:         rules,
		}
		if err := ValidateFieldContract(location, fs); err != nil {
			return nil, err
		}
		fields = append(fields, fs)
	}
	return fields, nil
}

func classifyReflectType(t reflect.Type) (wireType string, nullable bool, isSensitive bool, err error) {
	if t == sensitiveStringType {
		return "sensitive_string", false, true, nil
	}
	if t.Kind() == reflect.Pointer {
		elem := t.Elem()
		if elem.Kind() == reflect.String && elem != sensitiveStringType {
			return "string", true, false, nil
		}
		return "", false, false, fmt.Errorf("unsupported pointer type *%s", elem.String())
	}
	switch t.Kind() {
	case reflect.String:
		return "string", false, false, nil
	case reflect.Bool:
		return "bool", false, false, nil
	case reflect.Int32:
		return "int32", false, false, nil
	case reflect.Int64:
		return "int64", false, false, nil
	case reflect.Int, reflect.Uint, reflect.Map, reflect.Interface:
		return "", false, false, fmt.Errorf("unsupported type %s (v0.1 rejects int/uint/map/any)", strings.ToLower(t.Kind().String()))
	default:
		return "", false, false, fmt.Errorf("unsupported type %s", t.String())
	}
}
