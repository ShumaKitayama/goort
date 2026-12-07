package openapi_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

func resolveSchema(doc openapi.Document, s *openapi.Schema) *openapi.Schema {
	if s == nil {
		return nil
	}
	if name, ok := strings.CutPrefix(s.Ref, "#/components/schemas/"); ok && doc.Components != nil {
		return doc.Components.Schemas[name]
	}
	return s
}

func repoRootDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("locate repo root from %s: %v", wd, err)
	}
	return root
}

func compileOAS311Validator(t *testing.T) *jsonschema.Schema {
	t.Helper()
	schemaPath := filepath.Join("testdata", "oas311-schema.json")
	f, err := os.Open(schemaPath)
	if err != nil {
		t.Fatalf("open %s: %v", schemaPath, err)
	}
	defer f.Close()

	doc, err := jsonschema.UnmarshalJSON(f)
	if err != nil {
		t.Fatalf("unmarshal OAS 3.1.1 schema: %v", err)
	}
	c := jsonschema.NewCompiler()
	const oasID = "https://spec.openapis.org/oas/3.1/schema/2025-02-13"
	if err := c.AddResource(oasID, doc); err != nil {
		t.Fatalf("add OAS 3.1.1 resource: %v", err)
	}
	sch, err := c.Compile(oasID)
	if err != nil {
		t.Fatalf("compile OAS 3.1.1 schema: %v", err)
	}
	return sch
}

func assertValidOAS311(t *testing.T, oasValidator *jsonschema.Schema, raw []byte) map[string]any {
	t.Helper()
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("unmarshal projected OpenAPI JSON: %v", err)
	}
	if err := oasValidator.Validate(inst); err != nil {
		t.Fatalf("OAS 3.1.1 schema validation failed: %v\nJSON:\n%s", err, string(raw))
	}
	m, ok := inst.(map[string]any)
	if !ok {
		t.Fatalf("expected top-level JSON object, got %T", inst)
	}
	return m
}

func writeTempFixtureModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	root := repoRootDir(t)
	goMod := fmt.Sprintf("module example.com/p1a1fixture\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", full, err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatalf("write %s: %v", full, err)
		}
	}
	return dir
}

func runFreshAGC(t *testing.T, dir string) agc.AnalysisResult {
	t.Helper()
	svc := agc.NewService()
	chk := svc.Check(t.Context(), agc.CommonRequest{
		Dir:     dir,
		NoCache: true,
	})
	if chk.Analysis.LoadErr != nil {
		t.Fatalf("AGC load error in %s: %v", dir, chk.Analysis.LoadErr)
	}
	for _, d := range chk.Diagnostics {
		if d.Severity == agc.SeverityError {
			t.Fatalf("AGC error diagnostic: %s (%s/%s): %s", d.RuleID, d.EntrypointID, d.OperationID, d.Message)
		}
	}
	return chk.Analysis
}

func minimalGraph(eps []agc.ContractEntrypoint, ops []agc.ContractOperation) agc.AnalysisResult {
	g := agc.CanonicalGraph{
		GraphVersion:        agc.GraphVersion,
		SchemaIRVersion:     agc.SchemaIRVersion,
		ContractEntrypoints: eps,
		ContractOperations:  ops,
	}
	cp, sp, ep := g.Finalize()
	return agc.AnalysisResult{
		Graph:     g,
		Contract:  cp,
		Structure: sp,
		Evidence:  ep,
	}
}

func TestP1a1_A02_A03_A05_EntrypointSelectionAndFailClosed(t *testing.T) {
	oasVal := compileOAS311Validator(t)

	epA := agc.ContractEntrypoint{
		EntrypointID: "app:alpha",
		CSRFContract: agc.CSRFContract{Mechanism: "NONE", TrustedOriginsState: "STATIC_EMPTY"},
	}
	epB := agc.ContractEntrypoint{
		EntrypointID: "app:beta",
		CSRFContract: agc.CSRFContract{Mechanism: "NONE", TrustedOriginsState: "STATIC_EMPTY"},
	}
	opA := agc.ContractOperation{
		EntrypointID:  "app:alpha",
		OperationID:   "AlphaPing",
		Method:        "GET",
		RoutePattern:  "/alpha/ping",
		SuccessStatus: 200,
		Access:        agc.AccessContract{Level: "public"},
		OutputSchema:  []schema.FieldSchema{{Name: "ok", WireFormat: schema.WireBool, Privacy: schema.PrivacyNonSensitive}},
	}
	opB := agc.ContractOperation{
		EntrypointID:  "app:beta",
		OperationID:   "BetaPing",
		Method:        "GET",
		RoutePattern:  "/beta/ping",
		SuccessStatus: 200,
		Access:        agc.AccessContract{Level: "public"},
		OutputSchema:  []schema.FieldSchema{{Name: "ok", WireFormat: schema.WireBool, Privacy: schema.PrivacyNonSensitive}},
	}

	t.Run("P1a1-A02_SingleApp", func(t *testing.T) {
		res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{epA}, []agc.ContractOperation{opA}), openapi.Options{})
		if err != nil {
			t.Fatalf("Project failed: %v", err)
		}
		assertValidOAS311(t, oasVal, res.JSON)
		if res.EntrypointID != "app:alpha" || res.OperationCount != 1 {
			t.Fatalf("unexpected result metadata: %+v", res)
		}
		if res.Document.Paths["/alpha/ping"] == nil || res.Document.Paths["/alpha/ping"].Get == nil {
			t.Fatalf("missing GET /alpha/ping")
		}
	})

	t.Run("P1a1-A03_MultiAppSelectionAndIsolation", func(t *testing.T) {
		multi := minimalGraph([]agc.ContractEntrypoint{epA, epB}, []agc.ContractOperation{opA, opB})
		if _, err := openapi.Project(multi, openapi.Options{}); err == nil {
			t.Fatal("expected error when multiple entrypoints exist without --entrypoint")
		}
		if _, err := openapi.Project(multi, openapi.Options{Entrypoint: "app:missing"}); err == nil {
			t.Fatal("expected error for unknown --entrypoint")
		}
		res, err := openapi.Project(multi, openapi.Options{Entrypoint: "app:beta"})
		if err != nil {
			t.Fatalf("Project with explicit entrypoint failed: %v", err)
		}
		assertValidOAS311(t, oasVal, res.JSON)
		if res.Document.Paths["/alpha/ping"] != nil {
			t.Fatal("alpha path leaked into beta OpenAPI document")
		}
		if res.Document.Paths["/beta/ping"] == nil || res.OperationCount != 1 {
			t.Fatalf("expected only beta operation, got %+v", res)
		}
	})

	t.Run("P1a1-A05_FailClosedOnBadVersionsAndUnsupportedWire", func(t *testing.T) {
		badGraphVer := minimalGraph([]agc.ContractEntrypoint{epA}, []agc.ContractOperation{opA})
		badGraphVer.Contract.GraphVersion = "9.9"
		if _, err := openapi.Project(badGraphVer, openapi.Options{}); err == nil {
			t.Fatal("expected error for unknown graphVersion")
		}

		badIRVer := minimalGraph([]agc.ContractEntrypoint{epA}, []agc.ContractOperation{opA})
		badIRVer.Contract.SchemaIRVersion = "goort.schema/v999"
		if _, err := openapi.Project(badIRVer, openapi.Options{}); err == nil {
			t.Fatal("expected error for unknown schemaIRVersion")
		}

		badWireOp := opA
		badWireOp.OutputSchema = []schema.FieldSchema{{Name: "x", WireFormat: "unknown_wire_v99", Privacy: schema.PrivacyNonSensitive}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{epA}, []agc.ContractOperation{badWireOp}), openapi.Options{}); err == nil {
			t.Fatal("expected error for unsupported wire format")
		}
	})
}

func TestP1a1_B01_to_B05_MethodsPathsCollisionsAndHead(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{EntrypointID: "app:main"}

	t.Run("P1a1-B01_B02_B04_MethodsRootPathVarsAndHead", func(t *testing.T) {
		ops := []agc.ContractOperation{
			{EntrypointID: ep.EntrypointID, OperationID: "RootGet", Method: "GET", RoutePattern: "/", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"}, OutputSchema: []schema.FieldSchema{}},
			{EntrypointID: ep.EntrypointID, OperationID: "ItemPost", Method: "POST", RoutePattern: "/items/{itemId}", SuccessStatus: 201, Access: agc.AccessContract{Level: "public"},
				InputSchema:  schema.InputSchema{Path: []schema.FieldSchema{{Name: "itemId", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}},
				OutputSchema: []schema.FieldSchema{}},
			{EntrypointID: ep.EntrypointID, OperationID: "ItemPut", Method: "PUT", RoutePattern: "/items/{itemId}", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"},
				InputSchema:  schema.InputSchema{Path: []schema.FieldSchema{{Name: "itemId", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}},
				OutputSchema: []schema.FieldSchema{}},
			{EntrypointID: ep.EntrypointID, OperationID: "ItemPatch", Method: "PATCH", RoutePattern: "/items/{itemId}", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"},
				InputSchema:  schema.InputSchema{Path: []schema.FieldSchema{{Name: "itemId", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}},
				OutputSchema: []schema.FieldSchema{}},
			{EntrypointID: ep.EntrypointID, OperationID: "ItemDelete", Method: "DELETE", RoutePattern: "/items/{itemId}", SuccessStatus: 204, Access: agc.AccessContract{Level: "public"},
				InputSchema: schema.InputSchema{Path: []schema.FieldSchema{{Name: "itemId", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}}},
		}
		res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, ops), openapi.Options{})
		if err != nil {
			t.Fatalf("Project failed: %v", err)
		}
		assertValidOAS311(t, oasVal, res.JSON)
		if res.OperationCount != 5 {
			t.Fatalf("expected 5 operations (HEAD is implicit extension, not extra operation), got %d", res.OperationCount)
		}
		rootGet := res.Document.Paths["/"].Get
		if rootGet == nil || !rootGet.ImplicitHead {
			t.Fatalf("expected GET / to carry x-goort-implicit-head=true")
		}
		pi := res.Document.Paths["/items/{itemId}"]
		if pi == nil || pi.Post == nil || pi.Put == nil || pi.Patch == nil || pi.Delete == nil {
			t.Fatalf("expected POST/PUT/PATCH/DELETE on /items/{itemId}")
		}
		if len(pi.Post.Parameters) != 1 || pi.Post.Parameters[0].In != "path" || !pi.Post.Parameters[0].Required {
			t.Fatalf("expected required path parameter itemId, got %+v", pi.Post.Parameters)
		}
	})

	t.Run("P1a1-B03_CollisionsAndIsomorphicPaths", func(t *testing.T) {
		dupID := []agc.ContractOperation{
			{EntrypointID: ep.EntrypointID, OperationID: "Same", Method: "GET", RoutePattern: "/a", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"}},
			{EntrypointID: ep.EntrypointID, OperationID: "Same", Method: "GET", RoutePattern: "/b", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"}},
		}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, dupID), openapi.Options{}); err == nil {
			t.Fatal("expected duplicate OperationID rejection")
		}

		isoPath := []agc.ContractOperation{
			{EntrypointID: ep.EntrypointID, OperationID: "Op1", Method: "GET", RoutePattern: "/users/{id}", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"},
				InputSchema: schema.InputSchema{Path: []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}}},
			{EntrypointID: ep.EntrypointID, OperationID: "Op2", Method: "GET", RoutePattern: "/users/{userId}", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"},
				InputSchema: schema.InputSchema{Path: []schema.FieldSchema{{Name: "userId", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}}},
		}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, isoPath), openapi.Options{}); err == nil {
			t.Fatal("expected isomorphic path collision rejection")
		}
	})

	t.Run("P1a1-B05_GETWithBodyRejected", func(t *testing.T) {
		getBody := []agc.ContractOperation{
			{EntrypointID: ep.EntrypointID, OperationID: "BadGet", Method: "GET", RoutePattern: "/bad", SuccessStatus: 200, Access: agc.AccessContract{Level: "public"},
				InputSchema: schema.InputSchema{Body: []schema.FieldSchema{{Name: "x", WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive}}}},
		}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, getBody), openapi.Options{}); err == nil {
			t.Fatal("expected GET with Body to be rejected")
		}
	})
}

func TestP1a1_C01_to_C10_WireTypesConstraintsAndPrivacy(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{EntrypointID: "app:types"}

	op := agc.ContractOperation{
		EntrypointID:  ep.EntrypointID,
		OperationID:   "ComplexTypes",
		Method:        "POST",
		RoutePattern:  "/complex",
		SuccessStatus: 200,
		Access:        agc.AccessContract{Level: "public"},
		InputSchema: schema.InputSchema{
			Query: []schema.FieldSchema{
				{Name: "q64", WireFormat: schema.WireInt64Text, InputRequired: false, Privacy: schema.PrivacyNonSensitive},
			},
			Body: []schema.FieldSchema{
				{Name: "str", WireFormat: schema.WireString, InputRequired: true, Constraints: schema.Constraints{MinLen: new(2), MaxLen: new(10), Email: true}, Privacy: schema.PrivacyNonSensitive},
				{Name: "secret", WireFormat: schema.WireSensitiveString, InputRequired: true, Privacy: schema.PrivacySensitive},
				{Name: "flag", WireFormat: schema.WireBool, InputRequired: true, Privacy: schema.PrivacyNonSensitive},
				{Name: "i32", WireFormat: schema.WireInt32, InputRequired: true, Constraints: schema.Constraints{MinInt: new(int64(1)), MaxInt: new(int64(100))}, Privacy: schema.PrivacyNonSensitive},
				{Name: "i64", WireFormat: schema.WireInt64String, InputRequired: true, Constraints: schema.Constraints{MinInt: new(int64(-10)), MaxInt: new(int64(9007199254740993))}, Privacy: schema.PrivacyNonSensitive},
				{Name: "f64", WireFormat: schema.WireFloat64, InputRequired: true, Privacy: schema.PrivacyNonSensitive},
				{Name: "ts", WireFormat: schema.WireRFC3339, InputRequired: true, Privacy: schema.PrivacyNonSensitive},
				{Name: "optNull", WireFormat: schema.WireString, InputRequired: false, InputNullable: true, Privacy: schema.PrivacyNonSensitive},
				{Name: "tags", WireFormat: schema.WireArray, InputRequired: false, Element: &schema.FieldSchema{WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive}, Privacy: schema.PrivacyNonSensitive},
				{Name: "nested", WireFormat: schema.WireObject, InputRequired: true, Children: []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, InputRequired: true, Constraints: schema.Constraints{UUID: true}, Privacy: schema.PrivacyNonSensitive}}, Privacy: schema.PrivacyNonSensitive},
				{Name: "unk", WireFormat: schema.WireString, InputRequired: false, Privacy: schema.PrivacyUnknown},
			},
		},
		OutputSchema: []schema.FieldSchema{
			{Name: "id64", WireFormat: schema.WireInt64String, OutputOmission: schema.OmitNever, Privacy: schema.PrivacyNonSensitive},
			{Name: "optOut", WireFormat: schema.WireString, OutputOmission: schema.OmitOmitzero, OutputNullable: true, Privacy: schema.PrivacyNonSensitive},
			{Name: "items", WireFormat: schema.WireArray, OutputNullable: true, Element: &schema.FieldSchema{WireFormat: schema.WireInt32, OutputNullable: true, Privacy: schema.PrivacyNonSensitive}, Privacy: schema.PrivacyNonSensitive},
		},
	}

	res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{op}), openapi.Options{})
	if err != nil {
		t.Fatalf("Project failed: %v", err)
	}
	assertValidOAS311(t, oasVal, res.JSON)

	inSch := resolveSchema(res.Document, res.Document.Paths["/complex"].Post.RequestBody.Content["application/json"].Schema)
	if inSch == nil {
		t.Fatal("missing ComplexTypesRequest")
	}
	if inSch.AdditionalProperties == nil || *inSch.AdditionalProperties {
		t.Fatalf("C06: input object must set additionalProperties=false, got %v", inSch.AdditionalProperties)
	}
	if !inSch.Properties["secret"].WriteOnly {
		t.Fatal("C09: sensitive_string input must set writeOnly=true")
	}
	if inSch.Properties["i32"].Format != "int32" || *inSch.Properties["i32"].Minimum != 1 || *inSch.Properties["i32"].Maximum != 100 {
		t.Fatalf("C02: unexpected int32 schema: %+v", inSch.Properties["i32"])
	}
	if inSch.Properties["i64"].Type != "string" || inSch.Properties["i64"].Pattern != "^-?[0-9]+$" || inSch.Properties["i64"].Int64Range.Maximum != "9007199254740993" {
		t.Fatalf("C03: unexpected int64 schema: %+v", inSch.Properties["i64"])
	}
	if inSch.Properties["unk"].Privacy != string(schema.PrivacyUnknown) {
		t.Fatalf("C09: expected unknown privacy preserved, got %q", inSch.Properties["unk"].Privacy)
	}
	if inSch.Properties["ts"].Format != "date-time" {
		t.Fatalf("C10: expected date-time format, got %q", inSch.Properties["ts"].Format)
	}

	outSch := resolveSchema(res.Document, res.Document.Paths["/complex"].Post.Responses["200"].Content["application/json"].Schema)
	if outSch == nil {
		t.Fatal("missing ComplexTypesResponse")
	}
	if outSch.AdditionalProperties != nil && !*outSch.AdditionalProperties {
		t.Fatalf("C07: output object must allow unknown future fields (additionalProperties must not be false)")
	}

	t.Run("C09_SensitiveInOutputRejected", func(t *testing.T) {
		badOut := op
		badOut.OutputSchema = []schema.FieldSchema{{Name: "leaked", WireFormat: schema.WireString, Privacy: schema.PrivacySensitive}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{badOut}), openapi.Options{}); err == nil {
			t.Fatal("expected Sensitive field in output to be rejected")
		}
	})

	t.Run("C02_ContradictoryInt32RangeRejected", func(t *testing.T) {
		badRange := op
		badRange.InputSchema.Body = []schema.FieldSchema{{Name: "bad", WireFormat: schema.WireInt32, Constraints: schema.Constraints{MinInt: new(int64(10)), MaxInt: new(int64(5))}, Privacy: schema.PrivacyNonSensitive}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{badRange}), openapi.Options{}); err == nil {
			t.Fatal("expected contradictory int32 range to be rejected")
		}
	})
}

func TestP1a1_D01_to_D05_BodyPresenceSectionsAndHeaders(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{EntrypointID: "app:body"}

	ops := []agc.ContractOperation{
		{
			EntrypointID:  ep.EntrypointID,
			OperationID:   "NoBodyPost",
			Method:        "POST",
			RoutePattern:  "/no-body/{id}",
			SuccessStatus: 204,
			Access:        agc.AccessContract{Level: "public"},
			InputSchema: schema.InputSchema{
				Path:    []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}},
				Query:   []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, InputRequired: false, Privacy: schema.PrivacyNonSensitive}},
				Headers: []schema.FieldSchema{{Name: "X-Custom-ID", WireFormat: schema.WireString, InputRequired: false, Privacy: schema.PrivacyNonSensitive}},
				Body:    nil, // D01: nil means no request body
			},
		},
		{
			EntrypointID:  ep.EntrypointID,
			OperationID:   "EmptyStructBodyPost",
			Method:        "POST",
			RoutePattern:  "/empty-struct-body",
			SuccessStatus: 200,
			Access:        agc.AccessContract{Level: "public"},
			InputSchema: schema.InputSchema{
				Body: []schema.FieldSchema{}, // D01: non-nil empty slice means Body struct{}
			},
			OutputSchema: []schema.FieldSchema{}, // E02: empty JSON {}
		},
		{
			EntrypointID:  ep.EntrypointID,
			OperationID:   "AllOptionalBodyPost",
			Method:        "POST",
			RoutePattern:  "/optional-body",
			SuccessStatus: 200,
			Access:        agc.AccessContract{Level: "public"},
			InputSchema: schema.InputSchema{
				Body: []schema.FieldSchema{{Name: "note", WireFormat: schema.WireString, InputRequired: false, Privacy: schema.PrivacyNonSensitive}},
			},
			OutputSchema: []schema.FieldSchema{},
		},
	}

	res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, ops), openapi.Options{})
	if err != nil {
		t.Fatalf("Project failed: %v", err)
	}
	assertValidOAS311(t, oasVal, res.JSON)

	if res.Document.Paths["/no-body/{id}"].Post.RequestBody != nil {
		t.Fatal("D01: POST with Body == nil must not have requestBody")
	}
	if len(res.Document.Paths["/no-body/{id}"].Post.Parameters) != 3 {
		t.Fatalf("D03: expected 3 separate parameters (path/query/header), got %d", len(res.Document.Paths["/no-body/{id}"].Post.Parameters))
	}
	if res.Document.Paths["/empty-struct-body"].Post.RequestBody == nil || !res.Document.Paths["/empty-struct-body"].Post.RequestBody.Required {
		t.Fatal("D01: POST with Body struct{} ([]FieldSchema{}) must have required requestBody")
	}
	if res.Document.Paths["/optional-body"].Post.RequestBody == nil || !res.Document.Paths["/optional-body"].Post.RequestBody.Required {
		t.Fatal("D02: all-optional Body must still mark requestBody.required=true")
	}

	t.Run("D05_ReservedHeaderRejected", func(t *testing.T) {
		for _, hdr := range []string{"Accept", "content-type", "Authorization"} {
			bad := ops[0]
			bad.InputSchema.Headers = []schema.FieldSchema{{Name: hdr, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive}}
			if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{bad}), openapi.Options{}); err == nil {
				t.Fatalf("expected reserved header %q to be rejected", hdr)
			}
		}
	})
}

func TestP1a1_E01_to_E06_ResponsesErrorsAndMasking(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{EntrypointID: "app:errs"}

	op := agc.ContractOperation{
		EntrypointID:  ep.EntrypointID,
		OperationID:   "CreateItem",
		Method:        "POST",
		RoutePattern:  "/items",
		SuccessStatus: 201,
		Access:        agc.AccessContract{Level: "authenticated", Permission: "admin"},
		InputSchema:   schema.InputSchema{Body: []schema.FieldSchema{{Name: "name", WireFormat: schema.WireString, InputRequired: true, Privacy: schema.PrivacyNonSensitive}}},
		OutputSchema:  []schema.FieldSchema{{Name: "id", WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive}},
		Reliability: agc.ReliabilityContract{
			Profile: "strict",
			EffectiveLimits: agc.LimitsContract{
				MaxBodyBytes:          new(int64(1024)),
				DeadlineMs:            new(int64(500)),
				MaxProfileConcurrency: new(10),
			},
		},
		ErrorSpecs: []agc.ErrorContract{
			{Status: 409, Code: "DUPLICATE_NAME", Type: "https://goort.dev/errors/duplicate", Title: "name exists"},
			{Status: 409, Code: "CONFLICT_STATE", Type: "https://goort.dev/errors/conflict", Title: "state conflict"},
		},
	}

	res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{op}), openapi.Options{AuthScheme: "bearer"})
	if err != nil {
		t.Fatalf("Project failed: %v", err)
	}
	assertValidOAS311(t, oasVal, res.JSON)

	post := res.Document.Paths["/items"].Post
	for _, code := range []string{"201", "400", "401", "403", "409", "413", "415", "500", "503", "504"} {
		if _, ok := post.Responses[code]; !ok {
			t.Fatalf("E01/E03/E04: missing expected response status %s", code)
		}
	}
	r409 := post.Responses["409"]
	if r409.Content["application/problem+json"].Schema == nil || len(r409.Content["application/problem+json"].Schema.OneOf) != 2 {
		t.Fatalf("E03: expected 2 distinct declared error branches in 409 oneOf without overwrite, got %+v", r409.Content["application/problem+json"].Schema)
	}

	t.Run("E06_ContradictionsAndNon2xxRejected", func(t *testing.T) {
		bad204 := op
		bad204.SuccessStatus = 204
		bad204.OutputSchema = []schema.FieldSchema{{Name: "x", WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{bad204}), openapi.Options{AuthScheme: "bearer"}); err == nil {
			t.Fatal("expected 204 with non-empty body to be rejected")
		}
		for _, badStatus := range []int{0, 205, 302, 400, 500} {
			badOp := op
			badOp.SuccessStatus = badStatus
			badOp.OutputSchema = nil
			if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{badOp}), openapi.Options{AuthScheme: "bearer"}); err == nil {
				t.Fatalf("expected invalid success status %d to be rejected", badStatus)
			}
		}

		// Real Fresh AGC -> Project must also reject a route whose Status is 500 (same as goort.New).
		badSrc := map[string]string{
			"main.go": `package main
import (
	"context"
	"net/http"
	"github.com/ShumaKitayama/goort"
)
type Out struct { OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + ` }
func h(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }
func main() {
	_, _ = goort.New(
		goort.Options{AppID: "badstatus"},
		goort.PublicGet(goort.PublicSpec{ID: "bad.status", Path: "/bad", Status: http.StatusInternalServerError}, h),
	)
}
`,
		}
		badDir := writeTempFixtureModule(t, badSrc)
		if _, err := openapi.Project(runFreshAGC(t, badDir), openapi.Options{}); err == nil {
			t.Fatal("expected Fresh AGC route with Status=500 to be rejected by openapi.Project")
		}

		// Declared ErrorSpec validation parity with error.go validateErrorSpecs.
		for _, badErrStatus := range []int{0, 200, 201, 204, 302, 399, 500, 600} {
			badErrOp := op
			badErrOp.ErrorSpecs = []agc.ErrorContract{{Code: "BAD_STATUS", Status: badErrStatus, Type: "https://goort.dev/problems/BAD_STATUS", Title: "Bad"}}
			if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{badErrOp}), openapi.Options{AuthScheme: "bearer"}); err == nil {
				t.Fatalf("expected ErrorSpec with status %d to be rejected", badErrStatus)
			}
		}
		emptyCodeOp := op
		emptyCodeOp.ErrorSpecs = []agc.ErrorContract{{Code: "", Status: 400, Type: "https://goort.dev/problems/empty", Title: "Bad"}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{emptyCodeOp}), openapi.Options{AuthScheme: "bearer"}); err == nil {
			t.Fatal("expected ErrorSpec with empty Code to be rejected")
		}
		reservedCodeOp := op
		reservedCodeOp.ErrorSpecs = []agc.ErrorContract{{Code: "INVALID_JSON", Status: 400, Type: "https://goort.dev/problems/INVALID_JSON", Title: "Bad"}}
		if _, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{reservedCodeOp}), openapi.Options{AuthScheme: "bearer"}); err == nil {
			t.Fatal("expected ErrorSpec with reserved Code to be rejected")
		}

		// Standard-less 4xx/5xx status (499) with Title must succeed with non-empty Description.
		op499 := op
		op499.ErrorSpecs = []agc.ErrorContract{{Code: "CLIENT_CLOSED", Status: 499, Type: "https://goort.dev/problems/CLIENT_CLOSED", Title: "Client Closed Request"}}
		res499, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{op499}), openapi.Options{AuthScheme: "bearer"})
		if err != nil {
			t.Fatalf("expected ErrorSpec with status 499 to succeed, got: %v", err)
		}
		assertValidOAS311(t, oasVal, res499.JSON)
		if res499.Document.Paths["/items"].Post.Responses["499"].Description != "Client Closed Request" {
			t.Fatalf("expected 499 Description fallback to Title, got %q", res499.Document.Paths["/items"].Post.Responses["499"].Description)
		}
	})

	t.Run("E06_ErrorSpecRuntimeAndOpenAPIParity", func(t *testing.T) {
		type parityCase struct {
			name     string
			specs    []goort.ErrorSpec
			wantPass bool
		}
		cases := []parityCase{
			{
				name:     "valid_409",
				specs:    []goort.ErrorSpec{{Code: "DUPLICATE", Status: 409, Title: "Duplicate"}},
				wantPass: true,
			},
			{
				name:     "valid_499_with_title",
				specs:    []goort.ErrorSpec{{Code: "CLIENT_CLOSED", Status: 499, Title: "Client Closed Request"}},
				wantPass: true,
			},
			{
				name: "duplicate_identical",
				specs: []goort.ErrorSpec{
					{Code: "DUP", Status: 409, Type: "https://goort.dev/problems/DUP", Title: "Dup"},
					{Code: "DUP", Status: 409, Type: "https://goort.dev/problems/DUP", Title: "Dup"},
				},
				wantPass: false,
			},
			{
				name: "duplicate_differing",
				specs: []goort.ErrorSpec{
					{Code: "DUP", Status: 409, Title: "Dup1"},
					{Code: "DUP", Status: 422, Title: "Dup2"},
				},
				wantPass: false,
			},
			{
				name:     "reserved_csrf_rejected",
				specs:    []goort.ErrorSpec{{Code: "CSRF_REJECTED", Status: 403, Title: "Forbidden"}},
				wantPass: false,
			},
			{
				name:     "reserved_invalid_json",
				specs:    []goort.ErrorSpec{{Code: "INVALID_JSON", Status: 400, Title: "Bad"}},
				wantPass: false,
			},
			{
				name:     "reserved_internal_error",
				specs:    []goort.ErrorSpec{{Code: "INTERNAL_ERROR", Status: 502, Title: "Bad"}},
				wantPass: false,
			},
			{
				name:     "empty_code",
				specs:    []goort.ErrorSpec{{Code: "", Status: 400, Title: "Bad"}},
				wantPass: false,
			},
			{
				name:     "invalid_status_201",
				specs:    []goort.ErrorSpec{{Code: "CREATED", Status: 201, Title: "Created"}},
				wantPass: false,
			},
			{
				name:     "invalid_status_500",
				specs:    []goort.ErrorSpec{{Code: "ERR500", Status: 500, Title: "Err"}},
				wantPass: false,
			},
			{
				name:     "invalid_status_399",
				specs:    []goort.ErrorSpec{{Code: "ERR399", Status: 399, Title: "Err"}},
				wantPass: false,
			},
			{
				name:     "invalid_status_600",
				specs:    []goort.ErrorSpec{{Code: "ERR600", Status: 600, Title: "Err"}},
				wantPass: false,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				_, rtErr := goort.New(
					goort.Options{AppID: "parity"},
					goort.PublicPost(goort.PublicSpec{ID: "parity.post", Path: "/parity", Errors: tc.specs}, func(context.Context, goort.NoInput) (struct{}, error) {
						return struct{}{}, nil
					}),
				)
				agcSpecs := make([]agc.ErrorContract, len(tc.specs))
				for i, s := range tc.specs {
					typ := s.Type
					if typ == "" {
						typ = "https://goort.dev/problems/" + string(s.Code)
					}
					agcSpecs[i] = agc.ErrorContract{Code: string(s.Code), Status: s.Status, Type: typ, Title: s.Title}
				}
				opCase := agc.ContractOperation{
					EntrypointID:  ep.EntrypointID,
					OperationID:   "parity.post",
					Method:        "POST",
					RoutePattern:  "/parity",
					SuccessStatus: 200,
					Access:        agc.AccessContract{Level: "public"},
					ErrorSpecs:    agcSpecs,
				}
				_, oaErr := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{opCase}), openapi.Options{})
				if (rtErr == nil) != tc.wantPass {
					t.Fatalf("runtime goort.New err=%v, wantPass=%v", rtErr, tc.wantPass)
				}
				if (oaErr == nil) != tc.wantPass {
					t.Fatalf("openapi.Project err=%v, wantPass=%v", oaErr, tc.wantPass)
				}
				if (rtErr == nil) != (oaErr == nil) {
					t.Fatalf("runtime vs OpenAPI parity mismatch: rtErr=%v oaErr=%v", rtErr, oaErr)
				}
			})
		}
	})
}

func TestP1a1_F01_to_F05_SecurityAuthAndDynamicContracts(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{
		EntrypointID: "app:sec",
		CSRFContract: agc.CSRFContract{Mechanism: "ORIGIN", TrustedOriginsState: "UNKNOWN"},
	}
	pubOp := agc.ContractOperation{
		EntrypointID: ep.EntrypointID, OperationID: "Pub", Method: "GET", RoutePattern: "/pub", SuccessStatus: 200,
		Access: agc.AccessContract{Level: "public"},
	}
	privOp := agc.ContractOperation{
		EntrypointID: ep.EntrypointID, OperationID: "Priv", Method: "GET", RoutePattern: "/priv", SuccessStatus: 200,
		Access: agc.AccessContract{Level: "tenant", Permission: "tenant_member"},
	}

	t.Run("F02_MissingOrInvalidAuthSchemeRejected", func(t *testing.T) {
		g := minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{pubOp, privOp})
		if _, err := openapi.Project(g, openapi.Options{}); err == nil {
			t.Fatal("expected error when protected operation exists without --auth-scheme")
		}
		if _, err := openapi.Project(g, openapi.Options{AuthScheme: "oauth2-magic"}); err == nil {
			t.Fatal("expected error for invalid --auth-scheme")
		}
	})

	t.Run("F01_F03_F04_BearerCookieAndDynamicUnknown", func(t *testing.T) {
		g := minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{pubOp, privOp})
		res, err := openapi.Project(g, openapi.Options{AuthScheme: "cookie", AuthCookieName: "sid"})
		if err != nil {
			t.Fatalf("Project failed: %v", err)
		}
		assertValidOAS311(t, oasVal, res.JSON)
		if res.Document.AuthAssumption == nil || res.Document.AuthAssumption.Status != "DECLARED_UNVERIFIED" {
			t.Fatalf("F03: expected DECLARED_UNVERIFIED auth assumption, got %+v", res.Document.AuthAssumption)
		}
		if res.Document.Components.SecuritySchemes["cookieAuth"] == nil || res.Document.Components.SecuritySchemes["cookieAuth"].Name != "sid" {
			t.Fatalf("F03: expected cookieAuth security scheme named sid")
		}
		if len(res.Document.Paths["/pub"].Get.Security) != 0 {
			t.Fatal("F01: public op must not require security")
		}
		if len(res.Document.Paths["/priv"].Get.Security) == 0 {
			t.Fatal("F01: protected op must declare security")
		}
		if res.Document.Entrypoint == nil || res.Document.Entrypoint.CSRF.TrustedOriginsState != "UNKNOWN" {
			t.Fatalf("F04: dynamic CSRF TrustedOriginsState=UNKNOWN must be preserved: %+v", res.Document.Entrypoint)
		}
	})
}

func TestP1a1_G01_to_G03_G06_DeterminismIsolationRefsAndOAS311(t *testing.T) {
	oasVal := compileOAS311Validator(t)

	srcA := map[string]string{
		"main.go": `package main
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
type Req struct {
	Path struct {
		ID string ` + "`path:\"id\" goort:\"required,non_sensitive\"`" + `
	}
	Body struct {
		Name string ` + "`json:\"name\" goort:\"required,minLen=2,maxLen=20,non_sensitive\"`" + `
	}
}
type Resp struct {
	ID int64 ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
}
func handle(_ context.Context, _ Req) (Resp, error) {
	return Resp{ID: 9007199254740993}, nil
}
func buildApp() (*goort.App, error) {
	return goort.New(
		goort.Options{AppID: "svc"},
		goort.PublicPost(goort.PublicSpec{ID: "svc.create_item", Path: "/items/{id}"}, handle),
	)
}
func main() { _, _ = buildApp() }
`,
	}
	srcB := map[string]string{
		"main.go": srcA["main.go"] + "\n// trailing comment\nfunc helperUnused() {}\n",
	}

	dir1 := writeTempFixtureModule(t, srcA)
	dir2 := writeTempFixtureModule(t, srcB)

	res1, err := openapi.Project(runFreshAGC(t, dir1), openapi.Options{Title: "Svc", APIVersion: "1.0.0"})
	if err != nil {
		t.Fatalf("Project 1: %v", err)
	}
	res2, err := openapi.Project(runFreshAGC(t, dir2), openapi.Options{Title: "Svc", APIVersion: "1.0.0"})
	if err != nil {
		t.Fatalf("Project 2: %v", err)
	}
	if !bytes.Equal(res1.JSON, res2.JSON) || res1.SHA256 != res2.SHA256 {
		t.Fatalf("G01: expected byte-identical deterministic output across directories/comments; sha1=%s sha2=%s", res1.SHA256, res2.SHA256)
	}
	assertValidOAS311(t, oasVal, res1.JSON)

	t.Run("G03_ExternalRefRejected", func(t *testing.T) {
		doc := res1.Document
		doc.Paths["/items/{id}"].Post.Responses["200"] = openapi.Response{
			Description: "OK",
			Content: map[string]openapi.MediaType{
				"application/json": {Schema: &openapi.Schema{Ref: "https://evil.example.com/schema.json"}},
			},
		}
		if err := openapi.ValidateDocument(doc); err == nil {
			t.Fatal("G03: expected external $ref to be rejected")
		}
	})
}

func TestP1a1_H01_RealWireParityLoopback(t *testing.T) {
	oasVal := compileOAS311Validator(t)

	fixtureCode := `package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ShumaKitayama/goort"
)

type CreateReq struct {
	Path struct {
		Tenant string ` + "`path:\"tenant\" goort:\"required,non_sensitive\"`" + `
	}
	Body struct {
		Count  int64                   ` + "`json:\"count,string\" goort:\"required,min=1,max=9007199254740993,non_sensitive\"`" + `
		Action string                  ` + "`json:\"action\" goort:\"required,non_sensitive\"`" + `
		Secret goort.Sensitive[string] ` + "`json:\"secret\"`" + `
	}
}
type CreateResp struct {
	ID    int64 ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Count int64 ` + "`json:\"count,string\" goort:\"non_sensitive\"`" + `
}
type EmptyBody struct{}
type EmptyBodyIn struct {
	Body struct{}
}
type DeleteReq struct {
	Path struct {
		ID string ` + "`path:\"id\" goort:\"required,non_sensitive\"`" + `
	}
}

type authProvider struct{}

func (authProvider) Authenticate(r *http.Request) (goort.Identity, error) {
	tok := r.Header.Get("Authorization")
	if tok == "" {
		return goort.Identity{}, errors.New("missing token")
	}
	if tok == "Bearer forbidden" {
		return goort.Identity{Principal: "guest"}, nil
	}
	return goort.Identity{Principal: "u1"}, nil
}
func (authProvider) AuthorizeAuth(context.Context, goort.Identity, string) error { return nil }
func (authProvider) AuthorizeTenant(_ context.Context, id goort.Identity, _ string, perm string) error {
	if id.Principal == "u1" && perm == "admin" {
		return nil
	}
	return errors.New("forbidden")
}

func createItem(ctx goort.TenantContext, req CreateReq) (CreateResp, error) {
	act := req.Body.Action
	if act == "dup" {
		return CreateResp{}, goort.Fail("DUPLICATE")
	}
	if act == "conflict" {
		return CreateResp{}, goort.Fail("CONFLICT")
	}
	if act == "closed499" {
		return CreateResp{}, goort.Fail("CLIENT_CLOSED")
	}
	if act == "panic" {
		panic("secret-leak-should-be-masked")
	}
	if act == "slow" {
		select {
		case <-ctx.Done():
			return CreateResp{}, ctx.Err()
		case <-time.After(300 * time.Millisecond):
		}
	}
	return CreateResp{ID: 9007199254740993, Count: req.Body.Count}, nil
}

func health(_ context.Context, _ goort.NoInput) (EmptyBody, error) {
	return EmptyBody{}, nil
}

func deleteItem(_ context.Context, _ DeleteReq) (goort.NoContent, error) {
	return goort.NoContent{}, nil
}

func emptyPost(_ context.Context, _ EmptyBodyIn) (EmptyBody, error) {
	return EmptyBody{}, nil
}

func buildHandler() http.Handler {
	p := authProvider{}
	app, err := goort.New(
		goort.Options{
			AppID:          "wirefixture",
			Authenticator:  p,
			Authorizer:     p,
			MaxBodyBytes:   512,
			Deadline:       80 * time.Millisecond,
			MaxConcurrency: 1,
		},
		goort.PublicGet(goort.PublicSpec{ID: "wire.health", Path: "/health"}, health),
		goort.TenantPost(goort.TenantSpec{
			ID:         "wire.create_item",
			Path:       "/tenants/{tenant}/items",
			Permission: "admin",
			Errors: []goort.ErrorSpec{
				{Code: "DUPLICATE", Status: http.StatusConflict, Title: "duplicate item"},
				{Code: "CONFLICT", Status: http.StatusConflict, Title: "conflict state"},
				{Code: "CLIENT_CLOSED", Status: 499, Title: "Client Closed Request"},
			},
		}, createItem),
		goort.PublicDelete(goort.PublicSpec{ID: "wire.delete_item", Path: "/items/{id}", Status: http.StatusNoContent}, deleteItem),
		goort.PublicPost(goort.PublicSpec{ID: "wire.empty_post", Path: "/empty"}, emptyPost),
	)
	if err != nil {
		panic(err)
	}
	return app
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		fmt.Printf("ADDR=%s\n", ln.Addr().String())
		srv := &http.Server{Handler: buildHandler()}
		go func() {
			_ = srv.Serve(ln)
		}()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
		return
	}
}
`

	dir := writeTempFixtureModule(t, map[string]string{"main.go": fixtureCode})
	analysis := runFreshAGC(t, dir)
	projected, err := openapi.Project(analysis, openapi.Options{
		Title:      "WireFixture",
		APIVersion: "1.0.0",
		AuthScheme: "bearer",
	})
	if err != nil {
		t.Fatalf("Project failed: %v", err)
	}
	assertValidOAS311(t, oasVal, projected.JSON)

	binPath := filepath.Join(t.TempDir(), "wirefixture")
	buildCmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, ".")
	buildCmd.Dir = dir
	buildCmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("build wirefixture: %v\n%s", err, string(out))
	}

	srvCtx, cancelSrv := context.WithCancel(t.Context())
	defer cancelSrv()
	cmd := exec.CommandContext(srvCtx, binPath, "serve")
	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start wirefixture: %v", err)
	}
	defer func() {
		cancelSrv()
		_ = cmd.Wait()
	}()

	addrBuf := make([]byte, 256)
	n, err := stdoutPipe.Read(addrBuf)
	if err != nil {
		t.Fatalf("read server addr: %v", err)
	}
	line := strings.TrimSpace(string(addrBuf[:n]))
	addr := strings.TrimPrefix(line, "ADDR=")
	baseURL := "http://" + addr

	client := &http.Client{Timeout: 3 * time.Second}
	type wireCheck struct {
		Name        string `json:"name"`
		Status      int    `json:"status"`
		Code        string `json:"code,omitempty"`
		SchemaValid bool   `json:"schemaValid"`
		Body        string `json:"body,omitempty"`
	}
	var results []wireCheck

	validateResponseBody := func(name, routePath, method string, status int, mediaType, body string) {
		t.Helper()
		pi := projected.Document.Paths[routePath]
		if pi == nil {
			t.Fatalf("%s: missing path %s in projected OpenAPI", name, routePath)
		}
		var oaOp *openapi.Operation
		switch method {
		case http.MethodGet:
			oaOp = pi.Get
		case http.MethodPost:
			oaOp = pi.Post
		case http.MethodDelete:
			oaOp = pi.Delete
		}
		if oaOp == nil {
			t.Fatalf("%s: missing operation %s %s", name, method, routePath)
		}
		respSpec, ok := oaOp.Responses[fmt.Sprintf("%d", status)]
		if !ok {
			t.Fatalf("%s: missing response status %d in projected OpenAPI", name, status)
		}
		mc, ok := respSpec.Content[mediaType]
		if !ok || mc.Schema == nil {
			t.Fatalf("%s: missing response content %s for status %d", name, mediaType, status)
		}
		wrapper := map[string]any{
			"$schema":    "https://json-schema.org/draft/2020-12/schema",
			"components": projected.Document.Components,
		}
		// Copy schema fields into wrapper root via JSON round-trip.
		schBytes, err := jsonv2.Marshal(mc.Schema, jsonv2.Deterministic(true))
		if err != nil {
			t.Fatalf("%s: marshal response schema: %v", name, err)
		}
		var schMap map[string]any
		if err := jsonv2.Unmarshal(schBytes, &schMap); err != nil {
			t.Fatalf("%s: unmarshal response schema map: %v", name, err)
		}
		for k, v := range schMap {
			wrapper[k] = v
		}
		wrapperBytes, err := jsonv2.Marshal(wrapper, jsonv2.Deterministic(true))
		if err != nil {
			t.Fatalf("%s: marshal schema wrapper: %v", name, err)
		}
		schDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(wrapperBytes))
		if err != nil {
			t.Fatalf("%s: unmarshal wrapper for jsonschema: %v", name, err)
		}
		c := jsonschema.NewCompiler()
		const schURI = "https://goort.local/response.json"
		if err := c.AddResource(schURI, schDoc); err != nil {
			t.Fatalf("%s: AddResource: %v", name, err)
		}
		compiled, err := c.Compile(schURI)
		if err != nil {
			t.Fatalf("%s: Compile response schema: %v", name, err)
		}
		inst, err := jsonschema.UnmarshalJSON(strings.NewReader(body))
		if err != nil {
			t.Fatalf("%s: unmarshal actual HTTP body %q: %v", name, body, err)
		}
		if err := compiled.Validate(inst); err != nil {
			t.Fatalf("%s: actual HTTP response body failed projected OpenAPI schema!\nerr: %v\nbody: %s", name, err, body)
		}
	}

	doReq := func(name, method, path, routePath, expectedMediaType, contentType, auth, body string) (int, string) {
		t.Helper()
		var r io.Reader
		if body != "" || method == http.MethodPost {
			r = strings.NewReader(body)
		}
		req, err := http.NewRequestWithContext(t.Context(), method, baseURL+path, r)
		if err != nil {
			t.Fatalf("%s NewRequest: %v", name, err)
		}
		if contentType != "" {
			req.Header.Set("Content-Type", contentType)
		}
		if auth != "" {
			req.Header.Set("Authorization", auth)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s Do: %v", name, err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		schemaValid := false
		if expectedMediaType != "" {
			validateResponseBody(name, routePath, method, resp.StatusCode, expectedMediaType, string(b))
			schemaValid = true
		}
		results = append(results, wireCheck{Name: name, Status: resp.StatusCode, SchemaValid: schemaValid, Body: string(b)})
		return resp.StatusCode, string(b)
	}

	if st, b := doReq("health_get_200", http.MethodGet, "/health", "/health", "application/json", "", "", ""); st != 200 || strings.TrimSpace(b) != "{}" {
		t.Fatalf("health GET: got %d %q", st, b)
	}
	if st, b := doReq("health_head_200", http.MethodHead, "/health", "/health", "", "", "", ""); st != 200 || b != "" {
		t.Fatalf("health HEAD: got %d %q", st, b)
	}
	if st, b := doReq("delete_204", http.MethodDelete, "/items/123", "/items/{id}", "", "", "", ""); st != 204 || b != "" {
		t.Fatalf("delete 204: got %d %q", st, b)
	}
	if st, b := doReq("empty_post_200", http.MethodPost, "/empty", "/empty", "application/json", "application/json", "", "{}"); st != 200 || strings.TrimSpace(b) != "{}" {
		t.Fatalf("empty POST: got %d %q", st, b)
	}
	if st, b := doReq("create_201_int64", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/json", "application/json", "Bearer ok", `{"count":"9007199254740993","action":"ok","secret":"top-secret"}`); st != 201 || !strings.Contains(b, `"9007199254740993"`) {
		t.Fatalf("create 201 int64: got %d %q", st, b)
	}
	if st, _ := doReq("create_400_invalid_json", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{bad`); st != 400 {
		t.Fatalf("expected 400 INVALID_JSON, got %d", st)
	}
	if st, _ := doReq("create_400_invalid_type", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":1,"action":"ok"}`); st != 400 {
		t.Fatalf("expected 400 INVALID_TYPE, got %d", st)
	}
	if st, _ := doReq("create_400_validation", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"0","action":"ok"}`); st != 400 {
		t.Fatalf("expected 400 VALIDATION_FAILED, got %d", st)
	}
	if st, _ := doReq("create_401", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "", `{"count":"1","action":"ok"}`); st != 401 {
		t.Fatalf("expected 401, got %d", st)
	}
	if st, _ := doReq("create_403", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer forbidden", `{"count":"1","action":"ok"}`); st != 403 {
		t.Fatalf("expected 403, got %d", st)
	}
	if st, b := doReq("create_409_dup", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"dup"}`); st != 409 || !strings.Contains(b, "DUPLICATE") {
		t.Fatalf("expected 409 DUPLICATE, got %d %q", st, b)
	}
	if st, b := doReq("create_409_conflict", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"conflict"}`); st != 409 || !strings.Contains(b, "CONFLICT") {
		t.Fatalf("expected 409 CONFLICT, got %d %q", st, b)
	}
	if st, b := doReq("create_499_client_closed", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"closed499"}`); st != 499 || !strings.Contains(b, "CLIENT_CLOSED") {
		t.Fatalf("expected 499 CLIENT_CLOSED, got %d %q", st, b)
	}
	if st, _ := doReq("create_413", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"`+strings.Repeat("a", 700)+`"}`); st != 413 {
		t.Fatalf("expected 413, got %d", st)
	}
	if st, _ := doReq("create_415", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "text/plain", "Bearer ok", `{"count":"1","action":"ok"}`); st != 415 {
		t.Fatalf("expected 415, got %d", st)
	}
	if st, b := doReq("create_500_masked", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"panic"}`); st != 500 || strings.Contains(b, "secret-leak") {
		t.Fatalf("expected masked 500, got %d %q", st, b)
	}
	if st, _ := doReq("create_504_timeout", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"slow"}`); st != 504 {
		t.Fatalf("expected 504, got %d", st)
	}

	var wg sync.WaitGroup
	var got503 atomic.Bool
	var body503 string
	wg.Go(func() {
		_, _ = doReq("concurrent_holder", http.MethodPost, "/tenants/t1/items", "/tenants/{tenant}/items", "application/problem+json", "application/json", "Bearer ok", `{"count":"1","action":"slow"}`)
	})
	time.Sleep(15 * time.Millisecond)
	wg.Go(func() {
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, baseURL+"/tenants/t1/items", strings.NewReader(`{"count":"1","action":"ok"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer ok")
		resp, err := client.Do(req)
		if err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			if resp.StatusCode == 503 {
				body503 = string(b)
				got503.Store(true)
			}
		}
	})
	wg.Wait()
	if !got503.Load() {
		t.Fatal("expected 503 OVERLOADED under concurrent saturation")
	}
	validateResponseBody("create_503_overloaded", "/tenants/{tenant}/items", http.MethodPost, 503, "application/problem+json", body503)
	results = append(results, wireCheck{Name: "create_503_overloaded", Status: 503, Code: "OVERLOADED", SchemaValid: true, Body: body503})

	if dumpDir := os.Getenv("GOORT_P1A1_DUMP_DIR"); dumpDir != "" {
		if err := os.MkdirAll(dumpDir, 0o755); err != nil {
			t.Fatalf("mkdir dumpDir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dumpDir, "openapi-example.json"), projected.JSON, 0o644); err != nil {
			t.Fatalf("write openapi-example.json: %v", err)
		}
		b, err := jsonv2.Marshal(map[string]any{
			"entrypointId":     projected.EntrypointID,
			"entrypointDigest": projected.EntrypointDigest,
			"openapiSha256":    projected.SHA256,
			"checks":           results,
		}, jsonv2.Deterministic(true))
		if err != nil {
			t.Fatalf("marshal wire-parity-results.json: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dumpDir, "wire-parity-results.json"), append(b, '\n'), 0o644); err != nil {
			t.Fatalf("write wire-parity-results.json: %v", err)
		}
	}
}

func TestP1a1_H02_NegativeSchemaValidation(t *testing.T) {
	oasVal := compileOAS311Validator(t)
	ep := agc.ContractEntrypoint{EntrypointID: "app:neg"}
	op := agc.ContractOperation{
		EntrypointID:  ep.EntrypointID,
		OperationID:   "NegOp",
		Method:        "POST",
		RoutePattern:  "/neg",
		SuccessStatus: 200,
		Access:        agc.AccessContract{Level: "public"},
		InputSchema: schema.InputSchema{
			Body: []schema.FieldSchema{
				{Name: "count", WireFormat: schema.WireInt32, InputRequired: true, Constraints: schema.Constraints{MinInt: new(int64(1)), MaxInt: new(int64(10))}, Privacy: schema.PrivacyNonSensitive},
				{Name: "id64", WireFormat: schema.WireInt64String, InputRequired: true, Privacy: schema.PrivacyNonSensitive},
			},
		},
		OutputSchema: []schema.FieldSchema{},
	}

	res, err := openapi.Project(minimalGraph([]agc.ContractEntrypoint{ep}, []agc.ContractOperation{op}), openapi.Options{})
	if err != nil {
		t.Fatalf("Project failed: %v", err)
	}
	assertValidOAS311(t, oasVal, res.JSON)

	mutated := bytes.Replace(res.JSON, []byte(`"openapi": "3.1.1"`), []byte(`"openapi": "2.0.0"`), 1)
	if bytes.Equal(mutated, res.JSON) {
		t.Fatal("H02: failed to mutate openapi version in JSON")
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(mutated))
	if err != nil {
		t.Fatalf("unmarshal mutated: %v", err)
	}
	if err := oasVal.Validate(inst); err == nil {
		t.Fatal("H02: mutated openapi=2.0.0 should fail OAS 3.1.1 validation")
	}

	inSch := resolveSchema(res.Document, res.Document.Paths["/neg"].Post.RequestBody.Content["application/json"].Schema)
	compBytes, err := jsonv2.Marshal(inSch, jsonv2.Deterministic(true))
	if err != nil {
		t.Fatalf("marshal component schema: %v", err)
	}
	compDoc, err := jsonschema.UnmarshalJSON(bytes.NewReader(compBytes))
	if err != nil {
		t.Fatalf("unmarshal component schema: %v", err)
	}
	c := jsonschema.NewCompiler()
	if err := c.AddResource("https://goort.local/NegOpRequest.json", compDoc); err != nil {
		t.Fatalf("add component resource: %v", err)
	}
	compSch, err := c.Compile("https://goort.local/NegOpRequest.json")
	if err != nil {
		t.Fatalf("compile component schema: %v", err)
	}
	badPayload, _ := jsonschema.UnmarshalJSON(strings.NewReader(`{"count":999,"id64":"not-an-int","extra":true}`))
	if err := compSch.Validate(badPayload); err == nil {
		t.Fatal("H02: invalid payload should fail generated JSON Schema validation")
	}
	goodPayload, _ := jsonschema.UnmarshalJSON(strings.NewReader(`{"count":5,"id64":"9007199254740993"}`))
	if err := compSch.Validate(goodPayload); err != nil {
		t.Fatalf("H02: valid payload unexpectedly failed: %v", err)
	}
}
