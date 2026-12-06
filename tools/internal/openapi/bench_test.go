package openapi_test

import (
	"fmt"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
)

func buildBenchGraph(numOps, fieldsPerOp int) agc.AnalysisResult {
	ep := agc.ContractEntrypoint{
		EntrypointID: "app:bench",
		CSRFContract: agc.CSRFContract{Mechanism: "NONE", TrustedOriginsState: "STATIC_EMPTY"},
	}
	ops := make([]agc.ContractOperation, 0, numOps)
	for i := range numOps {
		fields := make([]schema.FieldSchema, 0, fieldsPerOp)
		for j := range fieldsPerOp {
			fields = append(fields, schema.FieldSchema{
				Name:          fmt.Sprintf("field_%d", j),
				WireFormat:    schema.WireString,
				InputRequired: j%2 == 0,
				Privacy:       schema.PrivacyNonSensitive,
			})
		}
		ops = append(ops, agc.ContractOperation{
			EntrypointID:  ep.EntrypointID,
			OperationID:   fmt.Sprintf("Op%03d", i),
			Method:        "POST",
			RoutePattern:  fmt.Sprintf("/v1/res/%03d/{id}", i),
			SuccessStatus: 200,
			Access:        agc.AccessContract{Level: "public"},
			InputSchema: schema.InputSchema{
				Path: []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}},
				Body: fields,
			},
			OutputSchema: fields,
		})
	}
	return minimalGraph([]agc.ContractEntrypoint{ep}, ops)
}

func BenchmarkProjector_Small(b *testing.B) {
	g := buildBenchGraph(5, 4)
	for b.Loop() {
		if _, err := openapi.Project(g, openapi.Options{Title: "Bench", APIVersion: "1.0.0"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProjector_Medium(b *testing.B) {
	g := buildBenchGraph(25, 10)
	for b.Loop() {
		if _, err := openapi.Project(g, openapi.Options{Title: "Bench", APIVersion: "1.0.0"}); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkProjector_Large(b *testing.B) {
	g := buildBenchGraph(100, 16)
	for b.Loop() {
		if _, err := openapi.Project(g, openapi.Options{Title: "Bench", APIVersion: "1.0.0"}); err != nil {
			b.Fatal(err)
		}
	}
}
