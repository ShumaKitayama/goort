package schema_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/internal/privacy"
	"github.com/ShumaKitayama/goort/internal/schema"
)

type aliasStr = string
type namedStr string

type customJSON string

func (customJSON) MarshalJSON() ([]byte, error) { return []byte(`"x"`), nil }

type customIsZero struct {
	V string
}

func (c customIsZero) IsZero() bool { return c.V == "" }

type cyclicNode struct {
	Next *cyclicNode `json:"next"`
}

func TestBuildInputSchema_SupportedTypes(t *testing.T) {
	type nested struct {
		Tag string `json:"tag" goort:"required,minLen=1,maxLen=10"`
	}
	type goodInput struct {
		Path struct {
			TenantID string `path:"tenantId" goort:"required,uuid"`
		}
		Query struct {
			DryRun bool `query:"dryRun"`
		}
		Headers struct {
			IdempotencyKey string `header:"Idempotency-Key" goort:"required,uuid"`
		}
		Body struct {
			ID       aliasStr                  `json:"id" goort:"required"`
			Named    namedStr                  `json:"named"`
			Count    int32                     `json:"count" goort:"required,min=1,max=100"`
			Amount   int64                     `json:"amount,string" goort:"required,min=1"`
			Score    float64                   `json:"score" goort:"min=0,max=1.5"`
			At       time.Time                 `json:"at"`
			Note     *string                   `json:"note,omitzero"`
			Tags     []string                  `json:"tags"`
			Nested   nested                    `json:"nested" goort:"required"`
			Email    privacy.Sensitive[string] `json:"email" goort:"required,email"`
			Internal string                    `json:"-"`
		}
	}

	in, err := schema.BuildInputSchema(reflect.TypeFor[goodInput]())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(in.Path) != 1 || len(in.Query) != 1 || len(in.Headers) != 1 || len(in.Body) != 10 {
		t.Fatalf("unexpected field counts: path=%d query=%d headers=%d body=%d", len(in.Path), len(in.Query), len(in.Headers), len(in.Body))
	}
	if in.Body[3].WireFormat != schema.WireInt64String {
		t.Fatalf("expected int64_string, got %s", in.Body[3].WireFormat)
	}
	if !in.Body[6].InputNullable || in.Body[6].OutputOmission != schema.OmitOmitzero {
		t.Fatalf("unexpected pointer/omitzero IR: %+v", in.Body[6])
	}
}

func TestBuildSchema_Rejections(t *testing.T) {
	type embed struct{ A string }

	cases := []struct {
		name string
		typ  reflect.Type
		out  bool
	}{
		{"int", reflect.TypeFor[struct{ Body struct{ X int } }](), false},
		{"uint", reflect.TypeFor[struct{ Body struct{ X uint } }](), false},
		{"float32", reflect.TypeFor[struct{ Body struct{ X float32 } }](), false},
		{"complex64", reflect.TypeFor[struct{ Body struct{ X complex64 } }](), false},
		{"uintptr", reflect.TypeFor[struct{ Body struct{ X uintptr } }](), false},
		{"any", reflect.TypeFor[struct{ Body struct{ X any } }](), false},
		{"map", reflect.TypeFor[struct{ Body struct{ X map[string]string } }](), false},
		{"chan", reflect.TypeFor[struct{ Body struct{ X chan int } }](), false},
		{"func", reflect.TypeFor[struct{ Body struct{ X func() } }](), false},
		{"fixed_array", reflect.TypeFor[struct{ Body struct{ X [2]string } }](), false},
		{"duration", reflect.TypeFor[struct{ Body struct{ X time.Duration } }](), false},
		{"bytes", reflect.TypeFor[struct{ Body struct{ X []byte } }](), false},
		{"multi_ptr", reflect.TypeFor[struct{ Body struct{ X **string } }](), false},
		{"cyclic", reflect.TypeFor[struct{ Body struct{ X cyclicNode } }](), false},
		{"embedded", reflect.TypeFor[struct{ Body struct{ embed } }](), false},
		{"custom_json", reflect.TypeFor[struct{ Body struct{ X customJSON } }](), false},
		{"custom_iszero", reflect.TypeFor[struct{ Body struct{ X customIsZero } }](), false},
		{"int64_without_string_tag", reflect.TypeFor[struct {
			Body struct {
				X int64 `json:"x"`
			}
		}](), false},
		{"int64_slice", reflect.TypeFor[struct {
			Body struct {
				X []int64 `json:"x"`
			}
		}](), false},
		{"omitempty_tag", reflect.TypeFor[struct {
			Body struct {
				X string `json:"x,omitempty"`
			}
		}](), false},
		{"bad_section", reflect.TypeFor[struct{ Extra struct{ X string } }](), false},
		{"min_gt_max", reflect.TypeFor[struct {
			Body struct {
				X int32 `json:"x" goort:"min=10,max=5"`
			}
		}](), false},
		{"dup_header_case", reflect.TypeFor[struct {
			Headers struct {
				A string `header:"X-Req"`
				B string `header:"x-req"`
			}
		}](), false},
		{"sensitive_in_output", reflect.TypeFor[struct {
			Email privacy.Sensitive[string] `json:"email"`
		}](), true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var err error
			if tc.out {
				_, err = schema.BuildOutputSchema(tc.typ)
			} else {
				_, err = schema.BuildInputSchema(tc.typ)
			}
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
		})
	}
}

func TestValidatePathAndOperationID(t *testing.T) {
	if err := schema.ValidateOperationID("orders.create"); err != nil {
		t.Fatalf("valid op ID rejected: %v", err)
	}
	for _, bad := range []string{"health", "Orders.create", "orders..create", "orders.create/1"} {
		if err := schema.ValidateOperationID(bad); err == nil {
			t.Fatalf("expected bad op ID %q to fail", bad)
		}
	}

	muxPat, vars, err := schema.ParseAndValidatePath("/api/tenants/{tenantId}/orders", []schema.FieldSchema{{Name: "tenantId"}})
	if err != nil || muxPat != "/api/tenants/{tenantId}/orders" || len(vars) != 1 {
		t.Fatalf("unexpected path result: pat=%q vars=%v err=%v", muxPat, vars, err)
	}
	if pat, _, err := schema.ParseAndValidatePath("/", nil); err != nil || pat != "/{$}" {
		t.Fatalf("root path failed: pat=%q err=%v", pat, err)
	}
	for _, bad := range []string{"api/health", "/api/health/", "/api/{a...}", "/api/{id}/{id}"} {
		if _, _, err := schema.ParseAndValidatePath(bad, nil); err == nil {
			t.Fatalf("expected bad path %q to fail", bad)
		}
	}
}
