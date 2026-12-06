package schema

import (
	"encoding"
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/internal/privacy"
)

var (
	sensitiveStringType = reflect.TypeFor[privacy.Sensitive[string]]()
	timeType            = reflect.TypeFor[time.Time]()
	durationType        = reflect.TypeFor[time.Duration]()

	jsonMarshalerType     = reflect.TypeFor[jsonv1.Marshaler]()
	jsonUnmarshalerType   = reflect.TypeFor[jsonv1.Unmarshaler]()
	jsonV2MarshalerType   = reflect.TypeFor[jsonv2.MarshalerTo]()
	jsonV2UnmarshalerType = reflect.TypeFor[jsonv2.UnmarshalerFrom]()
	textMarshalerType     = reflect.TypeFor[encoding.TextMarshaler]()
	textUnmarshalerType   = reflect.TypeFor[encoding.TextUnmarshaler]()
	isZeroType            = reflect.TypeFor[interface{ IsZero() bool }]()
)

// BuildInputSchema extracts normalized InputSchema from an input struct type via reflect.
func BuildInputSchema(inputType reflect.Type) (InputSchema, error) {
	var res InputSchema
	if inputType == nil {
		return res, fmt.Errorf("input type cannot be nil")
	}
	if inputType.Kind() != reflect.Struct {
		return res, fmt.Errorf("input type must be a struct, got %s", inputType.Kind())
	}

	for i := range inputType.NumField() {
		sec := inputType.Field(i)
		if !sec.IsExported() {
			return res, fmt.Errorf("unexported input section %q is not allowed", sec.Name)
		}
		if sec.Anonymous {
			return res, fmt.Errorf("anonymous embedded input section %q is not supported", sec.Name)
		}
		if sec.Type.Kind() != reflect.Struct {
			return res, fmt.Errorf("input section %s must be a struct, got %s", sec.Name, sec.Type.Kind())
		}
		visiting := map[reflect.Type]bool{sec.Type: true}
		switch sec.Name {
		case "Path":
			fields, err := extractStructFields(SourcePath, sec.Type, visiting)
			if err != nil {
				return res, err
			}
			res.Path = fields
		case "Query":
			fields, err := extractStructFields(SourceQuery, sec.Type, visiting)
			if err != nil {
				return res, err
			}
			res.Query = fields
		case "Headers":
			fields, err := extractStructFields(SourceHeader, sec.Type, visiting)
			if err != nil {
				return res, err
			}
			res.Headers = fields
		case "Body":
			fields, err := extractStructFields(SourceBody, sec.Type, visiting)
			if err != nil {
				return res, err
			}
			res.Body = fields
		default:
			return res, fmt.Errorf("unsupported input section %q (allowed: Path, Query, Headers, Body)", sec.Name)
		}
	}
	return res, nil
}

// BuildOutputSchema extracts normalized output FieldSchemas from an output struct type via reflect.
func BuildOutputSchema(outputType reflect.Type) ([]FieldSchema, error) {
	if outputType == nil {
		return nil, fmt.Errorf("output type cannot be nil")
	}
	if outputType.Kind() != reflect.Struct {
		return nil, fmt.Errorf("output type must be a struct, got %s", outputType.Kind())
	}
	visiting := map[reflect.Type]bool{outputType: true}
	return extractStructFields(SourceOutput, outputType, visiting)
}

func extractStructFields(src Source, st reflect.Type, visiting map[reflect.Type]bool) ([]FieldSchema, error) {
	fields := make([]FieldSchema, 0, st.NumField())
	seenNames := make(map[string]struct{}, st.NumField())

	for i := range st.NumField() {
		sf := st.Field(i)
		if sf.Anonymous {
			return nil, fmt.Errorf("%s.%s: anonymous embedded structs are not supported", src, sf.Name)
		}
		if !sf.IsExported() {
			continue
		}

		var wireName string
		var stringTag, omitzero bool
		switch src {
		case SourcePath, SourceQuery, SourceHeader:
			wireName = sf.Tag.Get(string(src))
			if wireName == "" {
				return nil, fmt.Errorf("%s.%s: missing %s struct tag", src, sf.Name, src)
			}
		case SourceBody, SourceOutput:
			var skip bool
			var err error
			wireName, stringTag, omitzero, skip, err = ParseJSONTag(sf.Tag.Get("json"), sf.Name)
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", src, sf.Name, err)
			}
			if skip {
				continue
			}
		}

		dedupKey := wireName
		if src == SourceHeader {
			dedupKey = strings.ToLower(wireName)
		}
		if _, dup := seenNames[dedupKey]; dup {
			return nil, fmt.Errorf("%s: duplicate wire field name %q", src, wireName)
		}
		seenNames[dedupKey] = struct{}{}

		fs, err := buildFieldSchema(src, wireName, sf.Type, sf.Tag.Get("goort"), stringTag, omitzero, visiting)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", src, sf.Name, err)
		}
		fields = append(fields, fs)
	}
	return fields, nil
}

func buildFieldSchema(src Source, wireName string, t reflect.Type, goortTag string, stringTag, omitzero bool, visiting map[reflect.Type]bool) (FieldSchema, error) {
	var nullable bool
	baseType := t
	if t.Kind() == reflect.Pointer {
		if src == SourcePath || src == SourceQuery || src == SourceHeader {
			// Single pointers in query/header/path are allowed? §10.3: Path/Query/Header do not support multi-pointer;
			// §8.4: Path/Query/Header have no JSON null concept; allow *T or reject? Wait: §8.4 says Path/Query/Header
			// do not bring JSON null concept. Let's support *T in Body/Output and reject pointers in Path (required),
			// while allowing *T in Query/Header if needed or keeping *T in Body/Output. Let's allow *T in Body/Output/Query/Header
			// with InputNullable=false for Path/Query/Header and true for Body.
		}
		elem := t.Elem()
		if elem.Kind() == reflect.Pointer {
			return FieldSchema{}, fmt.Errorf("multi-level pointer %s is not supported", t.String())
		}
		nullable = true
		baseType = elem
	}

	if err := checkCustomInterfaces(baseType); err != nil {
		return FieldSchema{}, err
	}

	var wf WireFormat
	var priv PrivacyClass
	var children []FieldSchema
	var elemSchema *FieldSchema

	switch {
	case baseType == sensitiveStringType:
		wf = WireSensitiveString
		priv = PrivacySensitive
		if nullable {
			return FieldSchema{}, fmt.Errorf("pointer to Sensitive[string] is not supported")
		}
	case baseType == timeType:
		wf = WireRFC3339
	case baseType == durationType:
		return FieldSchema{}, fmt.Errorf("time.Duration is not supported")
	case baseType.Kind() == reflect.String:
		wf = WireString
	case baseType.Kind() == reflect.Bool:
		wf = WireBool
	case baseType.Kind() == reflect.Int32:
		wf = WireInt32
	case baseType.Kind() == reflect.Int64:
		if src == SourceBody || src == SourceOutput {
			wf = WireInt64String
		} else {
			wf = WireInt64Text
		}
	case baseType.Kind() == reflect.Float64:
		wf = WireFloat64
	case baseType.Kind() == reflect.Slice:
		if baseType.Elem().Kind() == reflect.Uint8 {
			return FieldSchema{}, fmt.Errorf("[]byte is not supported in P0a")
		}
		wf = WireArray
		elemTag := ""
		if HasNonSensitiveTag(goortTag) {
			elemTag = "non_sensitive"
		}
		es, err := buildFieldSchema(src, "", baseType.Elem(), elemTag, false, false, visiting)
		if err != nil {
			return FieldSchema{}, fmt.Errorf("slice element: %w", err)
		}
		elemSchema = &es
	case baseType.Kind() == reflect.Struct:
		if visiting[baseType] {
			return FieldSchema{}, fmt.Errorf("recursive/cyclic DTO type %s is not supported", baseType.String())
		}
		visiting[baseType] = true
		defer delete(visiting, baseType)
		wf = WireObject
		ch, err := extractStructFields(src, baseType, visiting)
		if err != nil {
			return FieldSchema{}, err
		}
		children = ch
	default:
		return FieldSchema{}, fmt.Errorf("unsupported type %s", t.String())
	}

	required, constraints, err := ParseGoortTag(goortTag, wf)
	if err != nil {
		return FieldSchema{}, err
	}
	if priv == PrivacySensitive {
		if HasNonSensitiveTag(goortTag) {
			return FieldSchema{}, fmt.Errorf("Sensitive[T] field cannot be tagged non_sensitive")
		}
	} else {
		priv = ClassifyPrivacy(wf, goortTag)
	}

	omission := OmitNever
	if omitzero {
		omission = OmitOmitzero
	}

	fs := FieldSchema{
		Name:                    wireName,
		Source:                  src,
		InputRequired:           src == SourcePath || (src != SourceOutput && required),
		InputNullable:           src == SourceBody && nullable,
		PresenceDistinguishable: false,
		OutputNullable:          src == SourceOutput && nullable,
		OutputOmission:          omission,
		WireFormat:              wf,
		Constraints:             constraints,
		Privacy:                 priv,
		Children:                children,
		Element:                 elemSchema,
	}

	if err := ValidateFieldRules(src, fs, stringTag, nullable); err != nil {
		return FieldSchema{}, err
	}
	return fs, nil
}

func checkCustomInterfaces(t reflect.Type) error {
	if t == sensitiveStringType || t == timeType {
		return nil
	}
	ptr := reflect.PointerTo(t)
	for _, iface := range []reflect.Type{
		jsonMarshalerType, jsonUnmarshalerType,
		jsonV2MarshalerType, jsonV2UnmarshalerType,
		textMarshalerType, textUnmarshalerType,
		isZeroType,
	} {
		if t.Implements(iface) || ptr.Implements(iface) {
			return fmt.Errorf("custom marshaling/IsZero type %s (%s) is not supported", t.String(), iface.Name())
		}
	}
	return nil
}
