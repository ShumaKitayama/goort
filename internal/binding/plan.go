package binding

import (
	"fmt"
	"reflect"
	"time"

	"github.com/ShumaKitayama/goort/internal/privacy"
	"github.com/ShumaKitayama/goort/internal/schema"
)

var (
	sensitiveStringType = reflect.TypeFor[privacy.Sensitive[string]]()
	timeType            = reflect.TypeFor[time.Time]()
)

// Plan is an immutable, precompiled binding and validation plan for a route's Input and Output types.
type Plan struct {
	InputType  reflect.Type
	OutputType reflect.Type

	HasPath    bool
	HasQuery   bool
	HasHeaders bool
	HasBody    bool

	PathIdx    int
	QueryIdx   int
	HeadersIdx int
	BodyIdx    int

	PathFields   []ScalarFieldPlan
	QueryFields  []ScalarFieldPlan
	HeaderFields []ScalarFieldPlan
	BodyPlan     *ObjectPlan
	OutputPlan   *ObjectPlan

	IsNoContent bool
}

// ScalarFieldPlan describes a single Path, Query, or Header field.
type ScalarFieldPlan struct {
	Index     int
	Schema    schema.FieldSchema
	IsPointer bool
	IsTime    bool
	ElemKind  reflect.Kind
}

// ObjectPlan describes a JSON object struct (request Body, nested struct, or response Output).
type ObjectPlan struct {
	Fields       []BodyFieldPlan
	ByName       map[string]int
	RequiredMask uint64
	RequiredIdx  []int
}

// BodyFieldPlan describes a single JSON field within an ObjectPlan.
type BodyFieldPlan struct {
	Index       int
	Schema      schema.FieldSchema
	IsPointer   bool
	IsSensitive bool
	IsTime      bool
	ElemKind    reflect.Kind
	Children    *ObjectPlan
	Elem        *BodyFieldPlan
}

// CompilePlan builds an immutable Plan from reflected Input/Output types and their canonical schemas.
func CompilePlan(inType, outType reflect.Type, inSchema schema.InputSchema, outSchema []schema.FieldSchema, isNoContent bool) (*Plan, error) {
	p := &Plan{
		InputType:   inType,
		OutputType:  outType,
		IsNoContent: isNoContent,
	}

	for i := range inType.NumField() {
		sec := inType.Field(i)
		switch sec.Name {
		case "Path":
			p.HasPath = true
			p.PathIdx = i
			p.PathFields = compileScalarFields(sec.Type, inSchema.Path)
		case "Query":
			p.HasQuery = true
			p.QueryIdx = i
			p.QueryFields = compileScalarFields(sec.Type, inSchema.Query)
		case "Headers":
			p.HasHeaders = true
			p.HeadersIdx = i
			p.HeaderFields = compileScalarFields(sec.Type, inSchema.Headers)
		case "Body":
			p.HasBody = true
			p.BodyIdx = i
			op, err := compileObjectPlan(sec.Type, inSchema.Body)
			if err != nil {
				return nil, fmt.Errorf("compile body plan: %w", err)
			}
			p.BodyPlan = op
		}
	}

	if !isNoContent && outType != nil && len(outSchema) > 0 {
		op, err := compileObjectPlan(outType, outSchema)
		if err != nil {
			return nil, fmt.Errorf("compile output plan: %w", err)
		}
		p.OutputPlan = op
	}

	return p, nil
}

func compileScalarFields(st reflect.Type, schemas []schema.FieldSchema) []ScalarFieldPlan {
	out := make([]ScalarFieldPlan, 0, len(schemas))
	sIdx := 0
	for i := range st.NumField() {
		sf := st.Field(i)
		if !sf.IsExported() {
			continue
		}
		fs := schemas[sIdx]
		sIdx++

		base := sf.Type
		isPtr := base.Kind() == reflect.Pointer
		if isPtr {
			base = base.Elem()
		}
		out = append(out, ScalarFieldPlan{
			Index:     i,
			Schema:    fs,
			IsPointer: isPtr,
			IsTime:    base == timeType,
			ElemKind:  base.Kind(),
		})
	}
	return out
}

func compileObjectPlan(st reflect.Type, schemas []schema.FieldSchema) (*ObjectPlan, error) {
	op := &ObjectPlan{
		Fields: make([]BodyFieldPlan, 0, len(schemas)),
		ByName: make(map[string]int, len(schemas)),
	}
	sIdx := 0
	for i := range st.NumField() {
		sf := st.Field(i)
		if !sf.IsExported() {
			continue
		}
		if j := sf.Tag.Get("json"); j == "-" {
			continue
		}
		fs := schemas[sIdx]
		sIdx++

		bfp, err := compileBodyFieldPlan(i, sf.Type, fs)
		if err != nil {
			return nil, err
		}
		fieldPos := len(op.Fields)
		op.ByName[fs.Name] = fieldPos
		if fs.InputRequired {
			if fieldPos < 64 {
				op.RequiredMask |= 1 << uint(fieldPos)
			} else {
				op.RequiredIdx = append(op.RequiredIdx, fieldPos)
			}
		}
		op.Fields = append(op.Fields, bfp)
	}
	// Objects with more than 64 fields cannot use the single-word bitset fast path:
	// every required field (including those at positions < 64) is checked via RequiredIdx.
	if len(op.Fields) > 64 {
		op.RequiredMask = 0
		op.RequiredIdx = op.RequiredIdx[:0]
		for pos := range op.Fields {
			if op.Fields[pos].Schema.InputRequired {
				op.RequiredIdx = append(op.RequiredIdx, pos)
			}
		}
	}
	return op, nil
}

func compileBodyFieldPlan(idx int, t reflect.Type, fs schema.FieldSchema) (BodyFieldPlan, error) {
	base := t
	isPtr := base.Kind() == reflect.Pointer
	if isPtr {
		base = base.Elem()
	}
	bfp := BodyFieldPlan{
		Index:       idx,
		Schema:      fs,
		IsPointer:   isPtr,
		IsSensitive: base == sensitiveStringType,
		IsTime:      base == timeType,
		ElemKind:    base.Kind(),
	}
	if fs.WireFormat == schema.WireObject {
		child, err := compileObjectPlan(base, fs.Children)
		if err != nil {
			return bfp, err
		}
		bfp.Children = child
	} else if fs.WireFormat == schema.WireArray && fs.Element != nil {
		elemPlan, err := compileBodyFieldPlan(0, base.Elem(), *fs.Element)
		if err != nil {
			return bfp, err
		}
		bfp.Elem = &elemPlan
	}
	return bfp, nil
}
