package binding_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/internal/binding"
	"github.com/ShumaKitayama/goort/internal/schema"
)

// buildWide returns a struct type with n required string fields F000..F(n-1).
func buildWide(n int) reflect.Type {
	fields := make([]reflect.StructField, n)
	for i := range n {
		fields[i] = reflect.StructField{
			Name: fmt.Sprintf("F%03d", i),
			Type: reflect.TypeFor[string](),
			Tag:  reflect.StructTag(fmt.Sprintf(`json:"f%03d" goort:"required"`, i)),
		}
	}
	return reflect.StructOf(fields)
}

func widePlan(t *testing.T, n int) (*binding.ObjectPlan, reflect.Type) {
	t.Helper()
	typ := buildWide(n)
	in, err := schema.BuildInputSchema(reflect.StructOf([]reflect.StructField{{Name: "Body", Type: typ}}))
	if err != nil {
		t.Fatalf("n=%d schema: %v", n, err)
	}
	plan, err := binding.CompilePlan(reflect.StructOf([]reflect.StructField{{Name: "Body", Type: typ}}), nil, in, nil, true)
	if err != nil {
		t.Fatalf("n=%d plan: %v", n, err)
	}
	return plan.BodyPlan, typ
}

func wideJSON(n int, skip int, dupAt int, nullAt int) string {
	var parts []string
	for i := range n {
		if i == skip {
			continue
		}
		val := `"x"`
		if i == nullAt {
			val = "null"
		}
		parts = append(parts, fmt.Sprintf(`"f%03d":%s`, i, val))
		if i == dupAt {
			parts = append(parts, fmt.Sprintf(`"f%03d":"y"`, i))
		}
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func TestWideDTORequiredBoundaries(t *testing.T) {
	for _, n := range []int{1, 63, 64, 65, 128} {
		t.Run(fmt.Sprintf("n=%d", n), func(t *testing.T) {
			plan, typ := widePlan(t, n)
			decode := func(js string) *binding.BindError {
				v := reflect.New(typ)
				return binding.DecodeAndValidateJSON([]byte(js), v, plan)
			}
			if err := decode(wideJSON(n, -1, -1, -1)); err != nil {
				t.Fatalf("all present must pass: %+v", err)
			}
			skips := map[string]int{"first": 0, "last": n - 1}
			if n > 64 {
				skips["idx63"] = 63
				skips["idx64"] = 64
			} else if n > 1 {
				skips["middle"] = n / 2
			}
			for name, idx := range skips {
				if err := decode(wideJSON(n, idx, -1, -1)); err == nil || err.Rule != "required" {
					t.Errorf("missing %s (idx %d) must be rejected as required, got %+v", name, idx, err)
				}
			}
			if err := decode(wideJSON(n, -1, n-1, -1)); err == nil {
				t.Error("duplicate key must be rejected")
			}
			if err := decode(wideJSON(n, -1, -1, n-1)); err == nil {
				t.Error("null on non-pointer must be rejected")
			}
			if err := decode(`{"zzz":"x"}`); err == nil {
				t.Error("unknown field must be rejected")
			}
		})
	}
}
