package schemaparity_test

import (
	"bytes"
	"go/types"
	"reflect"
	"testing"
	"time"

	"github.com/goort-dev/goort/internal/privacy"
	"github.com/goort-dev/goort/internal/schema"
	"github.com/goort-dev/goort/tools/internal/schemaparity"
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
		Limit  int32   `query:"limit" goort:"min=1,max=50"`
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
		Weight       float64                   `json:"weight" goort:"min=0.1,max=99.5"`
		CreatedAt    time.Time                 `json:"createdAt" goort:"required"`
		Note         *string                   `json:"note,omitzero"`
		Tags         []string                  `json:"tags"`
		Nested       NestedItem                `json:"nested"`
		Items        []NestedItem              `json:"items"`
		ContactEmail privacy.Sensitive[string] `json:"contactEmail" goort:"required,email"`
		Ignored      string                    `json:"-"`
	}
}

type AllSupportedOutput struct {
	OrderID      string       `json:"orderId"`
	AmountMicros int64        `json:"amountMicros,string"`
	Note         *string      `json:"note,omitzero"`
	Tags         []string     `json:"tags"`
	OptTags      []string     `json:"optTags,omitzero"`
	CreatedAt    time.Time    `json:"createdAt"`
	Summary      NestedItem   `json:"summary"`
	Status       string       `json:"status"`
}

// Rejection fixtures
type RejectInt struct{ Body struct{ X int `json:"x"` } }
type RejectUint struct{ Body struct{ X uint `json:"x"` } }
type RejectFloat32 struct{ Body struct{ X float32 `json:"x"` } }
type RejectAny struct{ Body struct{ X any `json:"x"` } }
type RejectMap struct{ Body struct{ X map[string]string `json:"x"` } }
type RejectArray struct{ Body struct{ X [2]string `json:"x"` } }
type RejectDuration struct{ Body struct{ X time.Duration `json:"x"` } }
type RejectBytes struct{ Body struct{ X []byte `json:"x"` } }
type RejectMultiPtr struct{ Body struct{ X **string `json:"x"` } }
type RejectCyclic struct{ Body struct{ X CyclicDTO `json:"x"` } }
type RejectEmbedded struct{ Body struct{ EmbeddedPart } }
type RejectCustomMarshaler struct{ Body struct{ X CustomMarshaler `json:"x"` } }
type RejectCustomIsZero struct{ Body struct{ X CustomIsZero `json:"x"` } }
type RejectInt64NoString struct{ Body struct{ X int64 `json:"x"` } }
type RejectInt64Slice struct{ Body struct{ X []int64 `json:"x"` } }
type RejectOmitempty struct{ Body struct{ X string `json:"x,omitempty"` } }
type RejectMinGtMax struct{ Body struct{ X int32 `json:"x" goort:"min=10,max=5"` } }
type RejectDupField struct {
	Body struct {
		A string `json:"dup"`
		B string `json:"dup"`
	}
}
type RejectDupHeader struct {
	Headers struct {
		A string `header:"X-Trace"`
		B string `header:"x-trace"`
	}
}
type RejectBadTag struct{ Body struct{ X string `json:"x" goort:"unknownRule"` } }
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
