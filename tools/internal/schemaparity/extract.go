package schemaparity

import (
	"fmt"
	"go/types"
	"reflect"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
)

const (
	privacyPkgPath = "github.com/ShumaKitayama/goort/internal/privacy"
	timePkgPath    = "time"
)

// BuildInputSchemaFromTypes extracts canonical InputSchema from a go/types.Type
// using types.Unalias and the shared schema tag/validation rules.
func BuildInputSchemaFromTypes(t types.Type) (schema.InputSchema, error) {
	var res schema.InputSchema
	if t == nil {
		return res, fmt.Errorf("input type cannot be nil")
	}
	t = types.Unalias(t)
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return res, fmt.Errorf("input type must be a struct, got %s", t.String())
	}

	for i := range st.NumFields() {
		sec := st.Field(i)
		if !sec.Exported() {
			return res, fmt.Errorf("unexported input section %q is not allowed", sec.Name())
		}
		if sec.Anonymous() {
			return res, fmt.Errorf("anonymous embedded input section %q is not supported", sec.Name())
		}
		secType := types.Unalias(sec.Type())
		secStruct, ok := secType.Underlying().(*types.Struct)
		if !ok {
			return res, fmt.Errorf("input section %s must be a struct, got %s", sec.Name(), secType.String())
		}
		visiting := map[types.Type]bool{secType: true}
		switch sec.Name() {
		case "Path":
			fields, err := extractStructFields(schema.SourcePath, secStruct, visiting)
			if err != nil {
				return res, err
			}
			res.Path = fields
		case "Query":
			fields, err := extractStructFields(schema.SourceQuery, secStruct, visiting)
			if err != nil {
				return res, err
			}
			res.Query = fields
		case "Headers":
			fields, err := extractStructFields(schema.SourceHeader, secStruct, visiting)
			if err != nil {
				return res, err
			}
			res.Headers = fields
		case "Body":
			fields, err := extractStructFields(schema.SourceBody, secStruct, visiting)
			if err != nil {
				return res, err
			}
			res.Body = fields
		default:
			return res, fmt.Errorf("unsupported input section %q (allowed: Path, Query, Headers, Body)", sec.Name())
		}
	}
	return res, nil
}

// BuildOutputSchemaFromTypes extracts canonical output FieldSchemas from a go/types.Type.
func BuildOutputSchemaFromTypes(t types.Type) ([]schema.FieldSchema, error) {
	if t == nil {
		return nil, fmt.Errorf("output type cannot be nil")
	}
	t = types.Unalias(t)
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil, fmt.Errorf("output type must be a struct, got %s", t.String())
	}
	visiting := map[types.Type]bool{t: true}
	return extractStructFields(schema.SourceOutput, st, visiting)
}

func extractStructFields(src schema.Source, st *types.Struct, visiting map[types.Type]bool) ([]schema.FieldSchema, error) {
	fields := make([]schema.FieldSchema, 0, st.NumFields())
	seenNames := make(map[string]struct{}, st.NumFields())

	for i := range st.NumFields() {
		f := st.Field(i)
		if f.Anonymous() {
			return nil, fmt.Errorf("%s.%s: anonymous embedded structs are not supported", src, f.Name())
		}
		if !f.Exported() {
			continue
		}

		tag := reflect.StructTag(st.Tag(i))
		var wireName string
		var stringTag, omitzero bool
		switch src {
		case schema.SourcePath, schema.SourceQuery, schema.SourceHeader:
			wireName = tag.Get(string(src))
			if wireName == "" {
				return nil, fmt.Errorf("%s.%s: missing %s struct tag", src, f.Name(), src)
			}
		case schema.SourceBody, schema.SourceOutput:
			var skip bool
			var err error
			wireName, stringTag, omitzero, skip, err = schema.ParseJSONTag(tag.Get("json"), f.Name())
			if err != nil {
				return nil, fmt.Errorf("%s.%s: %w", src, f.Name(), err)
			}
			if skip {
				continue
			}
		}

		dedupKey := wireName
		if src == schema.SourceHeader {
			dedupKey = strings.ToLower(wireName)
		}
		if _, dup := seenNames[dedupKey]; dup {
			return nil, fmt.Errorf("%s: duplicate wire field name %q", src, wireName)
		}
		seenNames[dedupKey] = struct{}{}

		fs, err := buildFieldSchema(src, wireName, f.Type(), tag.Get("goort"), stringTag, omitzero, visiting)
		if err != nil {
			return nil, fmt.Errorf("%s.%s: %w", src, f.Name(), err)
		}
		fields = append(fields, fs)
	}
	return fields, nil
}

func buildFieldSchema(src schema.Source, wireName string, t types.Type, goortTag string, stringTag, omitzero bool, visiting map[types.Type]bool) (schema.FieldSchema, error) {
	t = types.Unalias(t)
	var nullable bool
	baseType := t
	if ptr, ok := t.Underlying().(*types.Pointer); ok {
		elem := types.Unalias(ptr.Elem())
		if _, isMulti := elem.Underlying().(*types.Pointer); isMulti {
			return schema.FieldSchema{}, fmt.Errorf("multi-level pointer %s is not supported", t.String())
		}
		nullable = true
		baseType = elem
	}

	if err := checkCustomInterfaces(baseType); err != nil {
		return schema.FieldSchema{}, err
	}

	var wf schema.WireFormat
	var priv schema.PrivacyClass
	var children []schema.FieldSchema
	var elemSchema *schema.FieldSchema

	switch {
	case isSensitiveStringType(baseType):
		wf = schema.WireSensitiveString
		priv = schema.PrivacySensitive
		if nullable {
			return schema.FieldSchema{}, fmt.Errorf("pointer to Sensitive[string] is not supported")
		}
	case isTimeType(baseType):
		wf = schema.WireRFC3339
	case isDurationType(baseType):
		return schema.FieldSchema{}, fmt.Errorf("time.Duration is not supported")
	default:
		switch u := baseType.Underlying().(type) {
		case *types.Basic:
			switch u.Kind() {
			case types.String:
				wf = schema.WireString
			case types.Bool:
				wf = schema.WireBool
			case types.Int32:
				wf = schema.WireInt32
			case types.Int64:
				if src == schema.SourceBody || src == schema.SourceOutput {
					wf = schema.WireInt64String
				} else {
					wf = schema.WireInt64Text
				}
			case types.Float64:
				wf = schema.WireFloat64
			default:
				return schema.FieldSchema{}, fmt.Errorf("unsupported basic type %s", t.String())
			}
		case *types.Slice:
			elem := types.Unalias(u.Elem())
			if b, ok := elem.Underlying().(*types.Basic); ok && b.Kind() == types.Uint8 {
				return schema.FieldSchema{}, fmt.Errorf("[]byte is not supported in P0a")
			}
			wf = schema.WireArray
			elemTag := ""
			if schema.HasNonSensitiveTag(goortTag) {
				elemTag = "non_sensitive"
			}
			es, err := buildFieldSchema(src, "", u.Elem(), elemTag, false, false, visiting)
			if err != nil {
				return schema.FieldSchema{}, fmt.Errorf("slice element: %w", err)
			}
			elemSchema = &es
		case *types.Struct:
			if visiting[baseType] {
				return schema.FieldSchema{}, fmt.Errorf("recursive/cyclic DTO type %s is not supported", baseType.String())
			}
			visiting[baseType] = true
			defer delete(visiting, baseType)
			wf = schema.WireObject
			ch, err := extractStructFields(src, u, visiting)
			if err != nil {
				return schema.FieldSchema{}, err
			}
			children = ch
		default:
			return schema.FieldSchema{}, fmt.Errorf("unsupported type %s", t.String())
		}
	}

	required, constraints, err := schema.ParseGoortTag(goortTag, wf)
	if err != nil {
		return schema.FieldSchema{}, err
	}
	if priv == schema.PrivacySensitive {
		if schema.HasNonSensitiveTag(goortTag) {
			return schema.FieldSchema{}, fmt.Errorf("Sensitive[T] field cannot be tagged non_sensitive")
		}
	} else {
		priv = schema.ClassifyPrivacy(wf, goortTag)
	}

	omission := schema.OmitNever
	if omitzero {
		omission = schema.OmitOmitzero
	}

	fs := schema.FieldSchema{
		Name:                    wireName,
		Source:                  src,
		InputRequired:           src == schema.SourcePath || (src != schema.SourceOutput && required),
		InputNullable:           src == schema.SourceBody && nullable,
		PresenceDistinguishable: false,
		OutputNullable:          src == schema.SourceOutput && nullable,
		OutputOmission:          omission,
		WireFormat:              wf,
		Constraints:             constraints,
		Privacy:                 priv,
		Children:                children,
		Element:                 elemSchema,
	}

	if err := schema.ValidateFieldRules(src, fs, stringTag, nullable); err != nil {
		return schema.FieldSchema{}, err
	}
	return fs, nil
}

func isSensitiveStringType(t types.Type) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	if named.Obj().Pkg().Path() != privacyPkgPath || named.Obj().Name() != "Sensitive" {
		return false
	}
	args := named.TypeArgs()
	if args == nil || args.Len() != 1 {
		return false
	}
	b, ok := types.Unalias(args.At(0)).Underlying().(*types.Basic)
	return ok && b.Kind() == types.String
}

func isNamedPkgType(t types.Type, pkgPath, name string) bool {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj() == nil || named.Obj().Pkg() == nil {
		return false
	}
	return named.Obj().Pkg().Path() == pkgPath && named.Obj().Name() == name
}

func isTimeType(t types.Type) bool {
	return isNamedPkgType(t, timePkgPath, "Time")
}

func isDurationType(t types.Type) bool {
	return isNamedPkgType(t, timePkgPath, "Duration")
}

var forbiddenMethodNames = map[string]bool{
	"MarshalJSON":       true,
	"UnmarshalJSON":     true,
	"MarshalJSONTo":     true,
	"UnmarshalJSONFrom": true,
	"MarshalText":       true,
	"UnmarshalText":     true,
	"IsZero":            true,
}

func checkCustomInterfaces(t types.Type) error {
	if isSensitiveStringType(t) || isTimeType(t) {
		return nil
	}
	mset := types.NewMethodSet(types.NewPointer(t))
	for i := range mset.Len() {
		fn := mset.At(i).Obj()
		if forbiddenMethodNames[fn.Name()] {
			return fmt.Errorf("custom marshaling/IsZero type %s (%s) is not supported", t.String(), fn.Name())
		}
	}
	return nil
}
