package schemaparity_test

import (
	"bytes"
	"go/types"
	"reflect"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/internal/privacy"
	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/schemaparity"
	"golang.org/x/tools/go/packages"
)

type AliasString = string
type NamedCode string

type CustomMarshaler string

func (CustomMarshaler) MarshalJSON() ([]byte, error) { return []byte(`"x"`), nil }

type CustomIsZero struct{ V string }

func (c CustomIsZero) IsZero() bool { return c.V == "" }

type CyclicDTO struct {
	Next *CyclicDTO `json:"next"`
}

type EmbeddedPart struct{ A string }

type NestedItem struct {
	Code  NamedCode `json:"code" goort:"required,minLen=2,maxLen=10"`
	Score float64   `json:"score" goort:"min=0,max=100"`
}

type AllSupportedInput struct {
	Path struct {
		TenantID string `path:"tenantId" goort:"required,uuid"`
	}
	Query struct {
		DryRun bool    `query:"dryRun"`
		Limit  *int32  `query:"limit" goort:"min=1,max=50"`
		Cursor *string `query:"cursor"`
	}
	Headers struct {
		IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
		Timestamp      int64  `header:"X-Timestamp" goort:"min=0"`
	}
	Body struct {
		ProductID    AliasString               `json:"productId" goort:"required,uuid"`
		Quantity     int32                     `json:"quantity" goort:"required,min=1,max=100"`
		AmountMicros int64                     `json:"amountMicros,string" goort:"required,min=1"`
		Weight       *float64                  `json:"weight" goort:"min=0.1,max=99.5"`
		CreatedAt    time.Time                 `json:"createdAt" goort:"required"`
		Note         *string                   `json:"note,omitzero"`
		Tags         []string                  `json:"tags"`
		Nested       NestedItem                `json:"nested" goort:"required"`
		Items        []NestedItem              `json:"items"`
		ContactEmail privacy.Sensitive[string] `json:"contactEmail" goort:"required,email"`
		Ignored      string                    `json:"-"`
	}
}

type AllSupportedOutput struct {
	OrderID      string     `json:"orderId"`
	AmountMicros int64      `json:"amountMicros,string"`
	Note         *string    `json:"note,omitzero"`
	Tags         []string   `json:"tags"`
	OptTags      []string   `json:"optTags,omitzero"`
	CreatedAt    time.Time  `json:"createdAt"`
	Summary      NestedItem `json:"summary"`
	Status       string     `json:"status"`
}

type Wide65Input struct {
	Body struct {
		F000 string `json:"f000" goort:"required"`
		F001 string `json:"f001" goort:"required"`
		F002 string `json:"f002" goort:"required"`
		F003 string `json:"f003" goort:"required"`
		F004 string `json:"f004" goort:"required"`
		F005 string `json:"f005" goort:"required"`
		F006 string `json:"f006" goort:"required"`
		F007 string `json:"f007" goort:"required"`
		F008 string `json:"f008" goort:"required"`
		F009 string `json:"f009" goort:"required"`
		F010 string `json:"f010" goort:"required"`
		F011 string `json:"f011" goort:"required"`
		F012 string `json:"f012" goort:"required"`
		F013 string `json:"f013" goort:"required"`
		F014 string `json:"f014" goort:"required"`
		F015 string `json:"f015" goort:"required"`
		F016 string `json:"f016" goort:"required"`
		F017 string `json:"f017" goort:"required"`
		F018 string `json:"f018" goort:"required"`
		F019 string `json:"f019" goort:"required"`
		F020 string `json:"f020" goort:"required"`
		F021 string `json:"f021" goort:"required"`
		F022 string `json:"f022" goort:"required"`
		F023 string `json:"f023" goort:"required"`
		F024 string `json:"f024" goort:"required"`
		F025 string `json:"f025" goort:"required"`
		F026 string `json:"f026" goort:"required"`
		F027 string `json:"f027" goort:"required"`
		F028 string `json:"f028" goort:"required"`
		F029 string `json:"f029" goort:"required"`
		F030 string `json:"f030" goort:"required"`
		F031 string `json:"f031" goort:"required"`
		F032 string `json:"f032" goort:"required"`
		F033 string `json:"f033" goort:"required"`
		F034 string `json:"f034" goort:"required"`
		F035 string `json:"f035" goort:"required"`
		F036 string `json:"f036" goort:"required"`
		F037 string `json:"f037" goort:"required"`
		F038 string `json:"f038" goort:"required"`
		F039 string `json:"f039" goort:"required"`
		F040 string `json:"f040" goort:"required"`
		F041 string `json:"f041" goort:"required"`
		F042 string `json:"f042" goort:"required"`
		F043 string `json:"f043" goort:"required"`
		F044 string `json:"f044" goort:"required"`
		F045 string `json:"f045" goort:"required"`
		F046 string `json:"f046" goort:"required"`
		F047 string `json:"f047" goort:"required"`
		F048 string `json:"f048" goort:"required"`
		F049 string `json:"f049" goort:"required"`
		F050 string `json:"f050" goort:"required"`
		F051 string `json:"f051" goort:"required"`
		F052 string `json:"f052" goort:"required"`
		F053 string `json:"f053" goort:"required"`
		F054 string `json:"f054" goort:"required"`
		F055 string `json:"f055" goort:"required"`
		F056 string `json:"f056" goort:"required"`
		F057 string `json:"f057" goort:"required"`
		F058 string `json:"f058" goort:"required"`
		F059 string `json:"f059" goort:"required"`
		F060 string `json:"f060" goort:"required"`
		F061 string `json:"f061" goort:"required"`
		F062 string `json:"f062" goort:"required"`
		F063 string `json:"f063" goort:"required"`
		F064 string `json:"f064" goort:"required"`
	}
}

// Rejection fixtures
type RejectInt struct {
	Body struct {
		X int `json:"x"`
	}
}
type RejectUint struct {
	Body struct {
		X uint `json:"x"`
	}
}
type RejectFloat32 struct {
	Body struct {
		X float32 `json:"x"`
	}
}
type RejectAny struct {
	Body struct {
		X any `json:"x"`
	}
}
type RejectMap struct {
	Body struct {
		X map[string]string `json:"x"`
	}
}
type RejectArray struct {
	Body struct {
		X [2]string `json:"x"`
	}
}
type RejectDuration struct {
	Body struct {
		X time.Duration `json:"x"`
	}
}
type RejectBytes struct {
	Body struct {
		X []byte `json:"x"`
	}
}
type RejectMultiPtr struct {
	Body struct {
		X **string `json:"x"`
	}
}
type RejectCyclic struct {
	Body struct {
		X CyclicDTO `json:"x"`
	}
}
type RejectEmbedded struct{ Body struct{ EmbeddedPart } }
type RejectCustomMarshaler struct {
	Body struct {
		X CustomMarshaler `json:"x"`
	}
}
type RejectCustomIsZero struct {
	Body struct {
		X CustomIsZero `json:"x"`
	}
}
type RejectInt64NoString struct {
	Body struct {
		X int64 `json:"x"`
	}
}
type RejectInt64Slice struct {
	Body struct {
		X []int64 `json:"x"`
	}
}
type RejectOmitempty struct {
	Body struct {
		X string `json:"x,omitempty"`
	}
}
type RejectMinGtMax struct {
	Body struct {
		X int32 `json:"x" goort:"min=10,max=5"`
	}
}
type RejectDupField struct {
	Body struct {
		A string `json:"B"`
		B string
	}
}
type RejectDupHeader struct {
	Headers struct {
		A string `header:"X-Trace"`
		B string `header:"x-trace"`
	}
}
type RejectBadTag struct {
	Body struct {
		X string `json:"x" goort:"unknownRule"`
	}
}
type RejectSensitiveOutput struct {
	Email privacy.Sensitive[string] `json:"email"`
}

func loadSelfScope(t *testing.T) *types.Scope {
	t.Helper()
	cfg := &packages.Config{
		Mode:  packages.NeedName | packages.NeedTypes | packages.NeedDeps | packages.NeedImports,
		Tests: true,
	}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil {
		t.Fatalf("packages.Load: %v", err)
	}
	for _, p := range pkgs {
		if p.Types != nil && p.Types.Scope().Lookup("AllSupportedInput") != nil {
			return p.Types.Scope()
		}
	}
	t.Fatal("failed to locate schemaparity_test package scope")
	return nil
}

func TestSchemaParity_ByteExactMatch(t *testing.T) {
	scope := loadSelfScope(t)

	// Reflect side
	rIn, err := schema.BuildInputSchema(reflect.TypeFor[AllSupportedInput]())
	if err != nil {
		t.Fatalf("reflect BuildInputSchema: %v", err)
	}
	rOut, err := schema.BuildOutputSchema(reflect.TypeFor[AllSupportedOutput]())
	if err != nil {
		t.Fatalf("reflect BuildOutputSchema: %v", err)
	}
	rBytes, err := schema.CanonicalJSON(schema.OperationSchema{Input: rIn, Output: rOut})
	if err != nil {
		t.Fatalf("reflect CanonicalJSON: %v", err)
	}

	// go/types side
	tInObj := scope.Lookup("AllSupportedInput").Type()
	tOutObj := scope.Lookup("AllSupportedOutput").Type()
	tIn, err := schemaparity.BuildInputSchemaFromTypes(tInObj)
	if err != nil {
		t.Fatalf("types BuildInputSchemaFromTypes: %v", err)
	}
	tOut, err := schemaparity.BuildOutputSchemaFromTypes(tOutObj)
	if err != nil {
		t.Fatalf("types BuildOutputSchemaFromTypes: %v", err)
	}
	tBytes, err := schema.CanonicalJSON(schema.OperationSchema{Input: tIn, Output: tOut})
	if err != nil {
		t.Fatalf("types CanonicalJSON: %v", err)
	}

	if !bytes.Equal(rBytes, tBytes) {
		t.Fatalf("schema parity mismatch!\nreflect: %s\ntypes:   %s", string(rBytes), string(tBytes))
	}
}

func TestSchemaParity_RejectionAgreement(t *testing.T) {
	scope := loadSelfScope(t)

	cases := []struct {
		name     string
		rType    reflect.Type
		isOutput bool
	}{
		{"RejectInt", reflect.TypeFor[RejectInt](), false},
		{"RejectUint", reflect.TypeFor[RejectUint](), false},
		{"RejectFloat32", reflect.TypeFor[RejectFloat32](), false},
		{"RejectAny", reflect.TypeFor[RejectAny](), false},
		{"RejectMap", reflect.TypeFor[RejectMap](), false},
		{"RejectArray", reflect.TypeFor[RejectArray](), false},
		{"RejectDuration", reflect.TypeFor[RejectDuration](), false},
		{"RejectBytes", reflect.TypeFor[RejectBytes](), false},
		{"RejectMultiPtr", reflect.TypeFor[RejectMultiPtr](), false},
		{"RejectCyclic", reflect.TypeFor[RejectCyclic](), false},
		{"RejectEmbedded", reflect.TypeFor[RejectEmbedded](), false},
		{"RejectCustomMarshaler", reflect.TypeFor[RejectCustomMarshaler](), false},
		{"RejectCustomIsZero", reflect.TypeFor[RejectCustomIsZero](), false},
		{"RejectInt64NoString", reflect.TypeFor[RejectInt64NoString](), false},
		{"RejectInt64Slice", reflect.TypeFor[RejectInt64Slice](), false},
		{"RejectOmitempty", reflect.TypeFor[RejectOmitempty](), false},
		{"RejectMinGtMax", reflect.TypeFor[RejectMinGtMax](), false},
		{"RejectDupField", reflect.TypeFor[RejectDupField](), false},
		{"RejectDupHeader", reflect.TypeFor[RejectDupHeader](), false},
		{"RejectBadTag", reflect.TypeFor[RejectBadTag](), false},
		{"RejectSensitiveOutput", reflect.TypeFor[RejectSensitiveOutput](), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obj := scope.Lookup(tc.name)
			if obj == nil {
				t.Fatalf("type %s not found in scope", tc.name)
			}
			var rErr, tErr error
			if tc.isOutput {
				_, rErr = schema.BuildOutputSchema(tc.rType)
				_, tErr = schemaparity.BuildOutputSchemaFromTypes(obj.Type())
			} else {
				_, rErr = schema.BuildInputSchema(tc.rType)
				_, tErr = schemaparity.BuildInputSchemaFromTypes(obj.Type())
			}
			if rErr == nil {
				t.Errorf("%s: reflect unexpectedly accepted invalid type", tc.name)
			}
			if tErr == nil {
				t.Errorf("%s: go/types unexpectedly accepted invalid type", tc.name)
			}
		})
	}
}

func TestSchemaParity_Wide65Fields(t *testing.T) {
	scope := loadSelfScope(t)
	rIn, err := schema.BuildInputSchema(reflect.TypeFor[Wide65Input]())
	if err != nil {
		t.Fatalf("reflect Wide65Input: %v", err)
	}
	tIn, err := schemaparity.BuildInputSchemaFromTypes(scope.Lookup("Wide65Input").Type())
	if err != nil {
		t.Fatalf("types Wide65Input: %v", err)
	}
	rb, _ := schema.CanonicalJSON(rIn)
	tb, _ := schema.CanonicalJSON(tIn)
	if !bytes.Equal(rb, tb) {
		t.Fatalf("Wide65 parity mismatch")
	}
}
