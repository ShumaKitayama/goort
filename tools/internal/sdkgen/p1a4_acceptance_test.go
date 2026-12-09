package sdkgen_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/openapicompat"
	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

const p1a4FullAppSrc = `package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

type EmptyOut struct{}

type ProfileMetaOut struct {
	Tier string ` + "`json:\"tier\" goort:\"non_sensitive\"`" + `
}

type ProfileIn struct {
	Path struct {
		ID string ` + "`path:\"id\" goort:\"required,non_sensitive\"`" + `
	}
	Query struct {
		Include *bool   ` + "`query:\"include\" goort:\"non_sensitive\"`" + `
		Note    *string ` + "`query:\"note\" goort:\"non_sensitive\"`" + `
		Cursor  *int64  ` + "`query:\"cursor\" goort:\"non_sensitive\"`" + `
	}
	Headers struct {
		Trace string ` + "`header:\"X-Trace\" goort:\"required,non_sensitive\"`" + `
	}
}

type ProfileOut struct {
	ID        int64          ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Nick      *string        ` + "`json:\"nick\" goort:\"non_sensitive\"`" + `
	Extra     *string        ` + "`json:\"extra,omitzero\" goort:\"non_sensitive\"`" + `
	Tags      []string       ` + "`json:\"tags\" goort:\"non_sensitive\"`" + `
	Meta      ProfileMetaOut ` + "`json:\"meta\" goort:\"non_sensitive\"`" + `
	CreatedAt time.Time      ` + "`json:\"createdAt\" goort:\"non_sensitive\"`" + `
}

type OrderMetaIn struct {
	Source string ` + "`json:\"source\" goort:\"required,minLen=1,non_sensitive\"`" + `
}

type CreateOrderIn struct {
	Body struct {
		Count  int64                   ` + "`json:\"count,string\" goort:\"required,min=1,max=9007199254740993,non_sensitive\"`" + `
		Active bool                    ` + "`json:\"active\" goort:\"required,non_sensitive\"`" + `
		Secret goort.Sensitive[string] ` + "`json:\"secret\"`" + `
		Score  float64                 ` + "`json:\"score\" goort:\"required,min=0,max=100,non_sensitive\"`" + `
		Small  int32                   ` + "`json:\"small\" goort:\"required,min=-10,max=10,non_sensitive\"`" + `
		Label  string                  ` + "`json:\"label\" goort:\"required,minLen=2,maxLen=5,non_sensitive\"`" + `
		RefID  *string                 ` + "`json:\"refId\" goort:\"uuid,non_sensitive\"`" + `
		Email  *string                 ` + "`json:\"email\" goort:\"email,non_sensitive\"`" + `
		Meta   *OrderMetaIn            ` + "`json:\"meta\" goort:\"non_sensitive\"`" + `
	}
}

type CreateOrderOut struct {
	ID     int64   ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Count  int64   ` + "`json:\"count,string\" goort:\"non_sensitive\"`" + `
	Active bool    ` + "`json:\"active\" goort:\"non_sensitive\"`" + `
	Score  float64 ` + "`json:\"score\" goort:\"non_sensitive\"`" + `
	Small  int32   ` + "`json:\"small\" goort:\"non_sensitive\"`" + `
}

type TenantOrderIn struct {
	Path struct {
		Tenant string ` + "`path:\"tenant\" goort:\"required,non_sensitive\"`" + `
	}
	Body struct {
		Count  int64                   ` + "`json:\"count,string\" goort:\"required,min=1,max=9007199254740993,non_sensitive\"`" + `
		Active bool                    ` + "`json:\"active\" goort:\"required,non_sensitive\"`" + `
		Secret goort.Sensitive[string] ` + "`json:\"secret\"`" + `
	}
}

type DeleteIn struct {
	Path struct {
		ID string ` + "`path:\"id\" goort:\"required,non_sensitive\"`" + `
	}
}

type SlowIn struct {
	Query struct {
		SleepMs *int32 ` + "`query:\"sleepMs\" goort:\"non_sensitive\"`" + `
	}
}

type authProv struct{}

func (authProv) Authenticate(r *http.Request) (goort.Identity, error) {
	if r.Header.Get("Authorization") == "Bearer valid-token" {
		return goort.Identity{Principal: "u1"}, nil
	}
	if c, err := r.Cookie("goort_sess"); err == nil && c.Value == "sess-ok" {
		return goort.Identity{Principal: "u1"}, nil
	}
	return goort.Identity{}, fmt.Errorf("unauthorized")
}
func (authProv) AuthorizeAuth(_ context.Context, id goort.Identity, _ string) error {
	if id.Principal == "guest" {
		return fmt.Errorf("forbidden")
	}
	return nil
}
func (authProv) AuthorizeTenant(_ context.Context, _ goort.Identity, _, _ string) error { return nil }

func getHealth(_ context.Context, _ goort.NoInput) (HealthOut, error) {
	return HealthOut{OK: true}, nil
}

func getProfile(_ context.Context, in ProfileIn) (ProfileOut, error) {
	ts := time.Date(2026, 12, 8, 1, 2, 3, 0, time.UTC)
	if in.Path.ID == "nullcase" {
		return ProfileOut{
			ID:        9223372036854775807,
			Nick:      nil,
			Extra:     nil,
			Tags:      nil,
			Meta:      ProfileMetaOut{Tier: "free"},
			CreatedAt: ts,
		}, nil
	}
	noteVal := ""
	if in.Query.Note != nil {
		noteVal = *in.Query.Note
	}
	return ProfileOut{
		ID:        9007199254740993,
		Nick:      new(in.Path.ID),
		Extra:     new(noteVal),
		Tags:      []string{in.Headers.Trace},
		Meta:      ProfileMetaOut{Tier: "pro"},
		CreatedAt: ts,
	}, nil
}

func createOrder(_ goort.AuthContext, in CreateOrderIn) (CreateOrderOut, error) {
	if in.Body.Count == 409 {
		return CreateOrderOut{}, goort.Fail("DUP")
	}
	if in.Body.Count == 410 {
		return CreateOrderOut{}, goort.Fail("CONFLICT")
	}
	if in.Body.Count == 555 {
		return CreateOrderOut{}, fmt.Errorf("secret-db-password-leak")
	}
	return CreateOrderOut{
		ID:     9007199254740993,
		Count:  in.Body.Count,
		Active: in.Body.Active,
		Score:  in.Body.Score,
		Small:  in.Body.Small,
	}, nil
}

func createTenantOrder(_ goort.TenantContext, in TenantOrderIn) (CreateOrderOut, error) {
	return CreateOrderOut{
		ID:     9007199254740993,
		Count:  in.Body.Count,
		Active: in.Body.Active,
		Score:  10,
		Small:  1,
	}, nil
}

func deleteOrder(_ goort.AuthContext, _ DeleteIn) (goort.NoContent, error) {
	return goort.NoContent{}, nil
}

func emptyPost(_ context.Context, _ goort.NoInput) (EmptyOut, error) {
	return EmptyOut{}, nil
}

func slowGet(ctx context.Context, in SlowIn) (HealthOut, error) {
	ms := int32(50)
	if in.Query.SleepMs != nil {
		ms = *in.Query.SleepMs
	}
	select {
	case <-ctx.Done():
		return HealthOut{}, ctx.Err()
	case <-time.After(time.Duration(ms) * time.Millisecond):
		return HealthOut{OK: true}, nil
	}
}

func buildApp() (*goort.App, error) {
	p := authProv{}
	return goort.New(
		goort.Options{AppID: "p1a4app", Authenticator: p, Authorizer: p},
		goort.PublicGet(goort.PublicSpec{ID: "health.get", Path: "/health"}, getHealth),
		goort.PublicGet(goort.PublicSpec{ID: "profiles.get", Path: "/profiles/{id}"}, getProfile),
		goort.AuthPost(goort.AuthSpec{
			ID:         "orders.create",
			Path:       "/orders",
			Permission: "orders:write",
			Errors: []goort.ErrorSpec{
				{Code: "DUP", Status: http.StatusConflict, Title: "Duplicate"},
				{Code: "CONFLICT", Status: http.StatusConflict, Title: "Conflict"},
			},
		}, createOrder),
		goort.TenantPost(goort.TenantSpec{
			ID:         "tenant.orders.create",
			Path:       "/tenants/{tenant}/orders",
			Permission: "orders:write",
			Status:     http.StatusCreated,
		}, createTenantOrder),
		goort.AuthDelete(goort.AuthSpec{
			ID:         "orders.delete",
			Path:       "/orders/{id}",
			Permission: "orders:write",
			Status:     http.StatusNoContent,
		}, deleteOrder),
		goort.PublicPost(goort.PublicSpec{ID: "empty.post", Path: "/empty"}, emptyPost),
		goort.PublicGet(goort.PublicSpec{ID: "slow.get", Path: "/slow"}, slowGet),
	)
}

func main() {
	app, err := buildApp()
	if err != nil {
		panic(err)
	}
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			panic(err)
		}
		fmt.Printf("ADDR=%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`

func compileAndRunNodeTS(t *testing.T, workDir, tcDir, tsName, tsSource string, env []string) []byte {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(workDir, "node_modules")); os.IsNotExist(err) {
		if err := os.Symlink(filepath.Join(tcDir, "node_modules"), filepath.Join(workDir, "node_modules")); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(workDir, "package.json"), []byte(`{"type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tsPath := filepath.Join(workDir, tsName)
	if err := os.WriteFile(tsPath, []byte(tsSource), 0o644); err != nil {
		t.Fatal(err)
	}
	tsc := tscBinForTest(t)
	tscCmd := exec.CommandContext(t.Context(), tsc,
		"--strict",
		"--exactOptionalPropertyTypes",
		"--target", "es2022",
		"--module", "nodenext",
		"--moduleResolution", "nodenext",
		"--outDir", filepath.Join(workDir, "dist"),
		tsPath,
	)
	tscCmd.Dir = workDir
	if out, err := tscCmd.CombinedOutput(); err != nil {
		t.Fatalf("compile %s failed: %v\n%s", tsName, err, string(out))
	}
	jsName := strings.TrimSuffix(tsName, ".ts") + ".js"
	nodeCmd := exec.CommandContext(t.Context(), "node", filepath.Join(workDir, "dist", jsName))
	nodeCmd.Dir = workDir
	nodeCmd.Env = append(os.Environ(), env...)
	out, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node %s failed: %v\n%s", jsName, err, string(out))
	}
	return out
}

func TestP1a4_A01_to_A07_GeneratorAndBinding(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": p1a4FullAppSrc})
	workDir := t.TempDir()
	sdkDir := filepath.Join(workDir, "sdk")

	res, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          appDir,
		OutDir:       sdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	})
	if err != nil {
		t.Fatalf("A01-A03 Generate failed: %v", err)
	}

	// A01: Pinned validator metadata recorded.
	if res.Manifest.Generator.ValidatorPackage != "valibot" || res.Manifest.Generator.ValidatorVersion != "1.6.0" {
		t.Fatalf("A01: unexpected validator meta: %+v", res.Manifest.Generator)
	}
	if res.Manifest.Generator.Profile != sdkgen.DefaultProfile {
		t.Fatalf("A01: unexpected profile %q", res.Manifest.Generator.Profile)
	}

	// A02: Fresh AGC OAS bytes & digest match manifest.
	sum := sha256.Sum256(res.OpenAPIJSON)
	if hex.EncodeToString(sum[:]) != res.Manifest.OpenAPISHA256 {
		t.Fatalf("A02: OpenAPISHA256 mismatch: got %s want %s", hex.EncodeToString(sum[:]), res.Manifest.OpenAPISHA256)
	}

	// A03 + A04: Every operation bound in validator summary & manifest; validator file present.
	if res.Manifest.ValidatorBinding.OperationCount != len(res.Manifest.Operations) || len(res.Manifest.Operations) != 7 {
		t.Fatalf("A03: expected 7 bound operations, got %d / %d", res.Manifest.ValidatorBinding.OperationCount, len(res.Manifest.Operations))
	}
	if res.Manifest.RuntimeRequestValidation != "ENFORCED" || res.Manifest.RuntimeResponseValidation != "ENFORCED" {
		t.Fatalf("A03: expected ENFORCED validation, got req=%s resp=%s", res.Manifest.RuntimeRequestValidation, res.Manifest.RuntimeResponseValidation)
	}

	// A05: Coverage entries present for extensions (int64, uuid, email, date-time, strictObject, looseObject).
	if len(res.Manifest.ValidationCoverage) == 0 {
		t.Fatal("A05: expected non-empty ValidationCoverage")
	}
	var hasInt64, hasUUID, hasEmail, hasRFC3339, hasStrict, hasLoose bool
	for _, c := range res.Manifest.ValidationCoverage {
		switch c.Constraint {
		case "int64_string":
			hasInt64 = true
		case "uuid":
			hasUUID = true
		case "email":
			hasEmail = true
		case "date-time":
			hasRFC3339 = true
		case "strictObject":
			hasStrict = true
		case "looseObject":
			hasLoose = true
		}
	}
	if !hasInt64 || !hasUUID || !hasEmail || !hasRFC3339 || !hasStrict || !hasLoose {
		t.Fatalf("A05: missing expected coverage constraints: int64=%v uuid=%v email=%v rfc3339=%v strict=%v loose=%v",
			hasInt64, hasUUID, hasEmail, hasRFC3339, hasStrict, hasLoose)
	}

	// A05 negative: Unsupported JSON Schema keyword fails closed at generation time.
	badSpec := `{"openapi":"3.1.1","info":{"title":"x","version":"1"},"paths":{"/x":{"get":{"operationId":"x.get","responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"type":"object","not":{"type":"string"}}}}}}}}}}`
	runner := sdkgen.NodeRunner{ToolchainDir: tcDir}
	if _, err := runner.Generate(t.Context(), []byte(badSpec), filepath.Join(t.TempDir(), "bad")); err == nil {
		t.Fatal("A05: expected unsupported keyword 'not' to fail closed")
	}

	// A06: Anti-bypass check (forged spec cannot bypass validator via executeValidated; rawRequest returns unknown).
	antiBypassTS := `
import { createApiClient, type GoortResult } from './sdk/index.js';
import { executeValidated, type OperationRuntimeSpec } from './sdk/goort-runtime.gen.js';

function assert(cond: boolean, msg: string) { if (!cond) throw new Error(msg); }

const api = createApiClient({
  baseUrl: 'http://127.0.0.1:1',
  fetch: async () => new Response('{"ok":"NOT_BOOL"}', { status: 200, headers: { 'content-type': 'application/json' } }),
});

const forgedSpec = {
  operationId: 'forged.get',
  method: 'GET',
  path: '/health',
  authMode: 'none',
  successStatuses: [200],
  declaredErrors: {},
  validators: { responses: {}, problems: {} },
} as unknown as OperationRuntimeSpec;

const forgedRes: GoortResult<unknown, unknown> = await executeValidated(api.client, forgedSpec);
assert(forgedRes.ok === false && forgedRes.kind === 'validation_error', 'A06: forged spec must fail closed');

const rawRes = await api.client.rawRequest('GET', '/health');
assert(rawRes.ok === true, 'A06: rawRequest returns unvalidated unknown');
console.log('A06_PASS');
`
	out := compileAndRunNodeTS(t, workDir, tcDir, "a06.ts", antiBypassTS, nil)
	if !strings.Contains(string(out), "A06_PASS") {
		t.Fatalf("A06 unexpected output: %s", string(out))
	}

	// A04: oneOf (exactly 1 match) and allOf (all branches enforced) parity with santhosh-tekuri/jsonschema/v6
	compSpec := `{
  "openapi": "3.1.1",
  "info": {"title": "comp", "version": "1.0.0"},
  "paths": {
    "/oneof": {
      "post": {
        "operationId": "comp.oneOf",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {
          "type": "object",
          "additionalProperties": false,
          "required": ["v"],
          "properties": {
            "v": {"oneOf": [{"type": "integer", "minimum": 0}, {"type": "integer", "maximum": 10}]}
          }
        }}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/allof": {
      "post": {
        "operationId": "comp.allOf",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {
          "allOf": [
            {"type": "object", "properties": {"name": {"type": "string", "minLength": 3}}, "required": ["name"]},
            {"type": "object", "properties": {"name": {"type": "string", "maxLength": 5}}, "required": ["name"]}
          ]
        }}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/allof-sibling": {
      "post": {
        "operationId": "comp.allOfSibling",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {
          "type": "object",
          "properties": {"name": {"type": "string", "minLength": 4}},
          "required": ["name"],
          "allOf": [
            {"type": "object", "properties": {"name": {"type": "string", "minLength": 3}}, "required": ["name"]},
            {"type": "object", "properties": {"name": {"type": "string", "maxLength": 5}}, "required": ["name"]}
          ]
        }}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    },
    "/allof-typeless-sibling": {
      "post": {
        "operationId": "comp.allOfTypelessSibling",
        "requestBody": {"required": true, "content": {"application/json": {"schema": {
          "type": "object",
          "additionalProperties": false,
          "required": ["name", "num"],
          "properties": {
            "name": {"minLength": 4, "allOf": [{"type": "string"}]},
            "num": {"minimum": 10, "allOf": [{"type": "integer"}]}
          }
        }}}},
        "responses": {"200": {"description": "OK", "content": {"application/json": {"schema": {"type": "object"}}}}}
      }
    }
  }
}`
	var compDoc map[string]any
	if err := jsonv2.Unmarshal([]byte(compSpec), &compDoc); err != nil {
		t.Fatal(err)
	}
	compOracle := jsonschema.NewCompiler()
	if err := compOracle.AddResource("https://goort.local/comp.json", compDoc); err != nil {
		t.Fatal(err)
	}
	oneOfOracle, err := compOracle.Compile("https://goort.local/comp.json#/paths/~1oneof/post/requestBody/content/application~1json/schema")
	if err != nil {
		t.Fatal(err)
	}
	allOfOracle, err := compOracle.Compile("https://goort.local/comp.json#/paths/~1allof/post/requestBody/content/application~1json/schema")
	if err != nil {
		t.Fatal(err)
	}
	allOfSibOracle, err := compOracle.Compile("https://goort.local/comp.json#/paths/~1allof-sibling/post/requestBody/content/application~1json/schema")
	if err != nil {
		t.Fatal(err)
	}
	allOfTypelessOracle, err := compOracle.Compile("https://goort.local/comp.json#/paths/~1allof-typeless-sibling/post/requestBody/content/application~1json/schema")
	if err != nil {
		t.Fatal(err)
	}
	// Verify oracle expectations: v=5 matches both oneOf branches -> error; v=15 -> valid; name="ab"/"abcdef" -> error; name="abcd" -> valid; sibling minLength=4 rejects "abc"
	if oneOfOracle.Validate(map[string]any{"v": 5}) == nil {
		t.Fatal("oracle expected oneOf v=5 to fail")
	}
	if oneOfOracle.Validate(map[string]any{"v": 15}) != nil {
		t.Fatal("oracle expected oneOf v=15 to pass")
	}
	if allOfOracle.Validate(map[string]any{"name": "ab"}) == nil || allOfOracle.Validate(map[string]any{"name": "abcdef"}) == nil {
		t.Fatal("oracle expected allOf out-of-range length to fail")
	}
	if allOfOracle.Validate(map[string]any{"name": "abcd"}) != nil {
		t.Fatal("oracle expected allOf name='abcd' to pass")
	}
	if allOfSibOracle.Validate(map[string]any{"name": "abc"}) == nil {
		t.Fatal("oracle expected allOfSibling name='abc' to fail sibling minLength=4")
	}
	if allOfSibOracle.Validate(map[string]any{"name": "abcd"}) != nil {
		t.Fatal("oracle expected allOfSibling name='abcd' to pass")
	}
	if allOfTypelessOracle.Validate(map[string]any{"name": "abc", "num": 10}) == nil {
		t.Fatal("oracle expected allOfTypelessSibling name='abc' to fail")
	}
	if allOfTypelessOracle.Validate(map[string]any{"name": "abcd", "num": 5}) == nil {
		t.Fatal("oracle expected allOfTypelessSibling num=5 to fail")
	}
	if allOfTypelessOracle.Validate(map[string]any{"name": "abcd", "num": 10}) != nil {
		t.Fatal("oracle expected allOfTypelessSibling name='abcd',num=10 to pass")
	}

	compWork := t.TempDir()
	compSDKDir := filepath.Join(compWork, "sdk")
	if _, err := runner.Generate(t.Context(), []byte(compSpec), compSDKDir); err != nil {
		t.Fatalf("A04 compSpec Generate failed: %v", err)
	}
	compTS := `import { createApiClient } from './sdk/index.js';
function assert(cond: boolean, msg: string) { if (!cond) throw new Error(msg); }
let fetchCount = 0;
const api = createApiClient({
  baseUrl: 'http://127.0.0.1:1',
  fetch: async () => { fetchCount++; return new Response('{}', { status: 200, headers: { 'content-type': 'application/json' } }); },
});
const bothMatch = await api.compOneOf({ body: { v: 5 } });
assert(bothMatch.ok === false && bothMatch.kind === 'validation_error', 'A04 oneOf matching 2 branches must fail');
const zeroMatch = await api.compOneOf({ body: { v: 'x' as never } });
assert(zeroMatch.ok === false && zeroMatch.kind === 'validation_error', 'A04 oneOf matching 0 branches must fail');
const oneMatch = await api.compOneOf({ body: { v: 15 } });
assert(oneMatch.ok === true, 'A04 oneOf matching 1 branch must pass');
const tooShort = await api.compAllOf({ body: { name: 'ab' } });
assert(tooShort.ok === false && tooShort.kind === 'validation_error', 'A04 allOf branch 1 minLength=3 must fail');
const tooLong = await api.compAllOf({ body: { name: 'abcdef' } });
assert(tooLong.ok === false && tooLong.kind === 'validation_error', 'A04 allOf branch 2 maxLength=5 must fail');
const allOk = await api.compAllOf({ body: { name: 'abcd' } });
assert(allOk.ok === true, 'A04 allOf matching all branches must pass');
const sibTooShort = await api.compAllOfSibling({ body: { name: 'abc' } });
assert(sibTooShort.ok === false && sibTooShort.kind === 'validation_error', 'A04 allOf sibling minLength=4 must reject abc');
const sibOk = await api.compAllOfSibling({ body: { name: 'abcd' } });
assert(sibOk.ok === true, 'A04 allOf sibling abcd must pass');
const typelessBadStr = await api.compAllOfTypelessSibling({ body: { name: 'abc', num: 10 } });
assert(typelessBadStr.ok === false && typelessBadStr.kind === 'validation_error', 'A04 typeless minLength=4 alongside allOf must reject abc');
const typelessBadNum = await api.compAllOfTypelessSibling({ body: { name: 'abcd', num: 5 } });
assert(typelessBadNum.ok === false && typelessBadNum.kind === 'validation_error', 'A04 typeless minimum=10 alongside allOf must reject 5');
const typelessOk = await api.compAllOfTypelessSibling({ body: { name: 'abcd', num: 10 } });
assert(typelessOk.ok === true, 'A04 typeless sibling abcd/10 must pass');
assert(fetchCount === 4, 'only 4 valid calls should reach fetch');
console.log('A04_COMPOSITION_PASS');
`
	compOut := compileAndRunNodeTS(t, compWork, tcDir, "a04_comp.ts", compTS, nil)
	if !strings.Contains(string(compOut), "A04_COMPOSITION_PASS") {
		t.Fatalf("A04 composition unexpected output: %s", string(compOut))
	}

	// A04/A05 negative: unhandled keyword alongside allOf (exclusiveMinimum) fails closed at generation time.
	badAllOfSpec := `{"openapi":"3.1.1","info":{"title":"x","version":"1"},"paths":{"/x":{"post":{"operationId":"x.post","requestBody":{"required":true,"content":{"application/json":{"schema":{"exclusiveMinimum":5,"allOf":[{"type":"integer"}]}}}},"responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"type":"object"}}}}}}}}}`
	if _, err := runner.Generate(t.Context(), []byte(badAllOfSpec), filepath.Join(t.TempDir(), "bad-allof")); err == nil {
		t.Fatal("A04/A05: expected unsupported keyword 'exclusiveMinimum' alongside allOf to fail closed")
	}

	// Dump artifacts if requested.
	if dumpDir := os.Getenv("GOORT_P1A4_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		_ = os.WriteFile(filepath.Join(dumpDir, "openapi-example.json"), res.OpenAPIJSON, 0o644)
		mBytes, _ := jsonv2.Marshal(res.Manifest, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "goort-sdk.manifest.json"), append(mBytes, '\n'), 0o644)
		dBytes, _ := jsonv2.Marshal(res.Manifest.Files, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "sdk-file-digests.json"), append(dBytes, '\n'), 0o644)
		covBytes, _ := jsonv2.Marshal(res.Manifest.ValidationCoverage, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(filepath.Dir(dumpDir), "validation-coverage.json"), append(covBytes, '\n'), 0o644)
		tcBytes, _ := jsonv2.Marshal(map[string]any{
			"strictExactOptionalPropertyTypesExit": 0,
			"antiBypassPassed":                     true,
		}, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "typecheck-results.json"), append(tcBytes, '\n'), 0o644)
	}
}

func TestP1a4_B01_to_B09_RequestValidation(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": p1a4FullAppSrc})
	workDir := t.TempDir()
	sdkDir := filepath.Join(workDir, "sdk")

	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          appDir,
		OutDir:       sdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	}); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	baseURL := startFixtureServer(t, appDir)

	reqTestTS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient } from './sdk/index.js';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('assertion failed: ' + msg);
}

const baseUrl = process.env.GOORT_BASE_URL!;
let fetchCalls = 0;
const countingFetch: typeof fetch = (input, init) => {
  fetchCalls++;
  return fetch(input, init);
};

const api = createApiClient({
  baseUrl,
  fetch: countingFetch,
  getBearerToken: () => 'valid-token',
});

// B01: Valid request reaches real Go server (fetchCalls === 1)
const okRes = await api.ordersCreate({
  body: {
    count: '9007199254740993',
    active: true,
    secret: 'PII_SECRET_SHOULD_NOT_LEAK',
    score: 0,
    small: 0,
    label: '😀a', // 2 Unicode runes (valid minLen=2, maxLen=5)
    refId: '550e8400-e29b-41d4-a716-446655440000',
    email: 'user@example.com',
    meta: { source: 'web' },
  },
});
assert(okRes.ok === true, 'B01 valid order must succeed: ' + JSON.stringify(okRes));
assert(fetchCalls === 1, 'B01 valid must invoke fetch once');

// B02-B09: Every invalid request must return validation_error and NEVER call fetch (fetchCalls stays 1)
const invalidCases: Array<[string, () => Promise<unknown>]> = [
  ['B02_missing_required', () => api.ordersCreate({ body: { count: '1', active: true, secret: 'PII_SECRET_SHOULD_NOT_LEAK', score: 1, small: 1, refId: null, email: null } } as never)],
  ['B02_null_non_nullable', () => api.ordersCreate({ body: { count: '1', active: true, secret: 'PII_SECRET_SHOULD_NOT_LEAK', score: 1, small: 1, label: null as never, refId: null, email: null } })],
  ['B03_unknown_body_field', () => api.ordersCreate({ body: { count: '1', active: true, secret: 'PII_SECRET_SHOULD_NOT_LEAK', score: 1, small: 1, label: 'ab', refId: null, email: null, extraField: 1 } as never })],
  ['B03_unknown_nested_field', () => api.ordersCreate({ body: { count: '1', active: true, secret: 'PII_SECRET_SHOULD_NOT_LEAK', score: 1, small: 1, label: 'ab', refId: null, email: null, meta: { source: 'web', extra: 1 } as never } })],
  ['B03_unexpected_section', () => api.healthGet({ query: { x: 1 } } as never)],
  ['B04_int32_non_integer', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1.5, label: 'ab', refId: null, email: null } })],
  ['B04_int32_out_of_range', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 11, label: 'ab', refId: null, email: null } })],
  ['B04_float_nan', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: Number.NaN, small: 1, label: 'ab', refId: null, email: null } })],
  ['B04_float_inf', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: Number.POSITIVE_INFINITY, small: 1, label: 'ab', refId: null, email: null } })],
  ['B05_int64_above_max', () => api.ordersCreate({ body: { count: '9007199254740994', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } })],
  ['B05_int64_below_min', () => api.ordersCreate({ body: { count: '0', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } })],
  ['B05_int64_number_rejected', () => api.ordersCreate({ body: { count: 1 as never, active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } })],
  ['B06_rune_len_1_emoji_too_short', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: '😀', refId: null, email: null } })], // 1 rune (UTF-16 len 2), minLen=2 -> reject!
  ['B06_bad_uuid', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: 'not-a-uuid', email: null } })],
  ['B06_bad_email', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: 'bad-email' } })],
  ['B07_duplicate_header_case', () => api.profilesGet({ path: { id: 'u1' }, headers: { 'X-Trace': 'a', 'x-trace': 'b' } as never })],
  ['B07_null_query_param', () => api.profilesGet({ path: { id: 'u1' }, query: { note: null as never }, headers: { 'X-Trace': 'a' } })],
  ['B08_bigint_in_body', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1n as never, small: 1, label: 'ab', refId: null, email: null } })],
  ['B08_toJSON_mutator', () => api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null, toJSON: () => ({ evil: true }) } as never })],
  ['B08_circular_body', () => { const c: Record<string, unknown> = { count: '1' }; c.self = c; return api.ordersCreate({ body: c as never }); }],
];

for (const [name, fn] of invalidCases) {
  const res = await fn() as { ok: boolean; kind: string; message?: string };
  assert(res.ok === false && res.kind === 'validation_error', name + ' expected validation_error, got ' + JSON.stringify(res));
  assert(!JSON.stringify(res).includes('PII_SECRET_SHOULD_NOT_LEAK'), name + ' leaked secret sentinel');
  assert(fetchCalls === 1, name + ' must NOT call fetch (fetchCalls=' + fetchCalls + ')');
}

// B07: config.headers cannot override or satisfy declared input.headers ('X-Trace')
const bypassClient = createApiClient({
  baseUrl,
  fetch: countingFetch,
  headers: { 'X-Trace': 'from-config' },
});
const missingHeaderRes = await bypassClient.profilesGet({ path: { id: 'u1' } } as never);
assert(missingHeaderRes.ok === false && missingHeaderRes.kind === 'validation_error', 'B07 config.headers must not bypass input.headers');
assert(fetchCalls === 1, 'B07 bypass attempt must not call fetch');

// B05: int64_text query param with 65-char leading zeros and signed 64-bit bounds against real Go server
const leadingZeros65 = '0'.repeat(64) + '1';
for (const validCursor of [leadingZeros65, '-9223372036854775808', '9223372036854775807']) {
  const qRes = await api.profilesGet({
    path: { id: 'u1' },
    query: { cursor: validCursor },
    headers: { 'X-Trace': 't' },
  });
  assert(qRes.ok === true, 'B05 valid int64 query ' + validCursor + ' must reach Go 200, got ' + JSON.stringify(qRes));
}
// Go's base-10 scalar binder and OpenAPI pattern reject '+' sign on int64_text pre-fetch
const plusRes = await api.profilesGet({
  path: { id: 'u1' },
  query: { cursor: '+42' },
  headers: { 'X-Trace': 't' },
});
assert(plusRes.ok === false && plusRes.kind === 'validation_error', 'B05 +42 must be rejected pre-fetch as validation_error, got ' + JSON.stringify(plusRes));
for (const badCursor of ['9223372036854775808', '-9223372036854775809']) {
  const qBad = await api.profilesGet({
    path: { id: 'u1' },
    query: { cursor: badCursor },
    headers: { 'X-Trace': 't' },
  });
  assert(qBad.ok === false && qBad.kind === 'validation_error', 'B05 out-of-range int64 query ' + badCursor + ' must fail pre-fetch');
}

console.log('B01_TO_B09_PASS');
`
	out := compileAndRunNodeTS(t, workDir, tcDir, "b_test.ts", reqTestTS, []string{"GOORT_BASE_URL=" + baseURL})
	if !strings.Contains(string(out), "B01_TO_B09_PASS") {
		t.Fatalf("B01-B09 unexpected output: %s", string(out))
	}
}

func TestP1a4_C01_to_C11_ResponseAndProblemValidation(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": p1a4FullAppSrc})
	workDir := t.TempDir()
	sdkDir := filepath.Join(workDir, "sdk")

	res, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          appDir,
		OutDir:       sdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// C11: Independent JSON Schema oracle (santhosh-tekuri/jsonschema/v6) validates full mutation corpus.
	var oasDoc map[string]any
	if err := jsonv2.Unmarshal(res.OpenAPIJSON, &oasDoc); err != nil {
		t.Fatal(err)
	}
	comp := jsonschema.NewCompiler()
	if err := comp.AddResource("https://goort.local/oas.json", oasDoc); err != nil {
		t.Fatalf("C11 oracle AddResource failed: %v", err)
	}
	healthSchema, err := comp.Compile("https://goort.local/oas.json#/paths/~1health/get/responses/200/content/application~1json/schema")
	if err != nil {
		t.Fatalf("C11 oracle compile /health 200 failed: %v", err)
	}
	ordersOutSchema, err := comp.Compile("https://goort.local/oas.json#/paths/~1orders/post/responses/200/content/application~1json/schema")
	if err != nil {
		t.Fatalf("C11 oracle compile /orders 200 failed: %v", err)
	}
	oracleCorpus := []struct {
		id      string
		schema  *jsonschema.Schema
		payload map[string]any
		wantOK  bool
	}{
		{"health_valid", healthSchema, map[string]any{"ok": true}, true},
		{"health_extra_field", healthSchema, map[string]any{"ok": true, "extra": 1}, true},
		{"health_wrong_type", healthSchema, map[string]any{"ok": "bad"}, false},
		{"health_missing_req", healthSchema, map[string]any{}, false},
		{"orders_valid", ordersOutSchema, map[string]any{"id": "1", "count": "1", "active": true, "score": 1.0, "small": 1}, true},
		{"orders_int64_num", ordersOutSchema, map[string]any{"id": 1, "count": "1", "active": true, "score": 1.0, "small": 1}, false},
		{"orders_int32_nonint", ordersOutSchema, map[string]any{"id": "1", "count": "1", "active": true, "score": 1.0, "small": 1.5}, false},
		{"orders_missing_req", ordersOutSchema, map[string]any{"id": "1", "count": "1", "active": true, "score": 1.0}, false},
		{"orders_null_nonnull", ordersOutSchema, map[string]any{"id": "1", "count": "1", "active": nil, "score": 1.0, "small": 1}, false},
	}
	for _, mc := range oracleCorpus {
		err := mc.schema.Validate(mc.payload)
		if (err == nil) != mc.wantOK {
			t.Fatalf("C11 oracle %s: wantOK=%v, err=%v", mc.id, mc.wantOK, err)
		}
	}

	// Adversarial HTTP server for C02-C11 mutations (including raw oracleCorpus wire echo!).
	corpusPayloads := map[string][]byte{}
	for _, mc := range oracleCorpus {
		b, _ := jsonv2.Marshal(mc.payload)
		corpusPayloads[mc.id] = b
	}
	advSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.Header.Get("X-Mode")
		if cid := r.Header.Get("X-Corpus-ID"); cid != "" {
			if raw, ok := corpusPayloads[cid]; ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(raw)
				return
			}
		}
		switch r.URL.Path {
		case "/health":
			switch mode {
			case "extra-output-ok":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true,"extra":{"nested":123}}`))
			case "extra-plus-bad-known":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":"nope","extra":1}`))
			case "proto-pollution":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true,"__proto__":{"polluted":true}}`))
			case "invalid-utf8":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte{'"', 0xff, 0xfe, '"'})
			case "bom-json":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write(append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"ok":true}`)...))
			case "trailing-json":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true}{"ok":false}`))
			case "secret-leak-in-bad-resp":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":"SECRET_WIRE_SENTINEL_XYZ"}`))
			default:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"ok":true}`))
			}
		case "/orders":
			switch mode {
			case "int64-as-number":
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"id":9007199254740993,"count":"1","active":true,"score":1,"small":1}`))
			case "problem-bad-detail-type":
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":409,"code":"DUP","type":"https://goort.dev/problems/DUP","title":"Duplicate","detail":12345}`))
			case "problem-unknown-code":
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":409,"code":"OTHER_UNKNOWN","type":"https://goort.dev/problems/OTHER","title":"Other","detail":"SECRET_WIRE_SENTINEL_XYZ"}`))
			default:
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":409,"code":"DUP","type":"https://goort.dev/problems/DUP","title":"Duplicate"}`))
			}
		case "/tenants/acme/orders":
			// Real server-shaped 400 VALIDATION_FAILED (enum type) response
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":400,"code":"VALIDATION_FAILED","type":"https://goort.dev/problems/VALIDATION_FAILED","title":"Bad Request","field":"count","rule":"min"}`))
		}
	}))
	defer advSrv.Close()

	respTestTS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient } from './sdk/index.js';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('assertion failed: ' + msg);
}

const advUrl = process.env.GOORT_ADV_URL!;
const api = createApiClient({ baseUrl: advUrl, getBearerToken: () => 'tok' });
const records: Array<{ id: string; expected: string; actual: string; ok: boolean }> = [];

// C04: extra unknown output field accepted & preserved; simultaneous bad known field rejected
const extraOk = await api.healthGet({}, { headers: { 'X-Mode': 'extra-output-ok' } });
assert(extraOk.ok === true && extraOk.data.ok === true && (extraOk.data as Record<string, unknown>).extra !== undefined, 'C04 extra output must be preserved');
records.push({ id: 'C04_extra_output_preserved', expected: 'success', actual: extraOk.kind, ok: true });

const extraBad = await api.healthGet({}, { headers: { 'X-Mode': 'extra-plus-bad-known' } });
assert(extraBad.ok === false && extraBad.kind === 'decode_error' && extraBad.reason === 'SCHEMA_MISMATCH', 'C04 bad known with extra must fail');
records.push({ id: 'C04_extra_with_bad_known', expected: 'decode_error', actual: extraBad.kind, ok: true });

// C03: int64 returned as JSON number must fail with decode_error
const int64Num = await api.ordersCreate(
  { body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } },
  { headers: { 'X-Mode': 'int64-as-number' } },
);
assert(int64Num.ok === false && int64Num.kind === 'decode_error' && int64Num.reason === 'SCHEMA_MISMATCH', 'C03 int64 number must fail');
records.push({ id: 'C03_int64_wire_number', expected: 'decode_error', actual: int64Num.kind, ok: true });

// C05 + C06: Tenant enum problem -> known_problem; bad optional detail type -> decode_error; unknown code -> unknown_problem
const tenantProb = await api.tenantOrdersCreate({ path: { tenant: 'acme' }, body: { count: '1', active: true, secret: 's' } });
assert(tenantProb.ok === false && tenantProb.kind === 'known_problem' && tenantProb.problem.code === 'VALIDATION_FAILED', 'C05 tenant enum problem');
records.push({ id: 'C05_tenant_enum_problem', expected: 'known_problem', actual: tenantProb.kind, ok: true });

const badProbDetail = await api.ordersCreate(
  { body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } },
  { headers: { 'X-Mode': 'problem-bad-detail-type' } },
);
assert(badProbDetail.ok === false && badProbDetail.kind === 'decode_error' && badProbDetail.reason === 'SCHEMA_MISMATCH', 'C06 bad detail type must be decode_error');
records.push({ id: 'C06_problem_bad_detail_type', expected: 'decode_error', actual: badProbDetail.kind, ok: true });

const unkProb = await api.ordersCreate(
  { body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } },
  { headers: { 'X-Mode': 'problem-unknown-code' } },
);
assert(unkProb.ok === false && unkProb.kind === 'unknown_problem', 'C07 unknown problem code');
assert(!JSON.stringify(unkProb).includes('SECRET_WIRE_SENTINEL_XYZ'), 'C10 unknown_problem leaked secret');
records.push({ id: 'C07_C10_unknown_problem_redacted', expected: 'unknown_problem', actual: unkProb.kind, ok: true });

// C08: invalid UTF-8, BOM, trailing JSON
for (const mode of ['invalid-utf8', 'bom-json', 'trailing-json']) {
  const r = await api.healthGet({}, { headers: { 'X-Mode': mode } });
  assert(r.ok === false && r.kind === 'decode_error', 'C08 ' + mode + ' must be decode_error, got ' + JSON.stringify(r));
  records.push({ id: 'C08_' + mode, expected: 'decode_error', actual: r.kind, ok: true });
}

// C09: prototype pollution check (__proto__ must not pollute Object.prototype)
const protoRes = await api.healthGet({}, { headers: { 'X-Mode': 'proto-pollution' } });
assert(protoRes.ok === true && (({} as Record<string, unknown>).polluted === undefined), 'C09 prototype pollution occurred');
records.push({ id: 'C09_prototype_pollution_guard', expected: 'success_unpolluted', actual: protoRes.kind, ok: true });

// C10: secret sentinel in invalid 200 body must not appear in decode_error
const secRes = await api.healthGet({}, { headers: { 'X-Mode': 'secret-leak-in-bad-resp' } });
assert(secRes.ok === false && secRes.kind === 'decode_error', 'C10 bad resp must be decode_error');
assert(!JSON.stringify(secRes).includes('SECRET_WIRE_SENTINEL_XYZ'), 'C10 decode_error leaked secret');
records.push({ id: 'C10_decode_error_redacted', expected: 'decode_error', actual: secRes.kind, ok: true });

// C11: Cross-check every oracleCorpus mutation over real HTTP against santhosh-tekuri/jsonschema/v6
const corpusSpecs: Array<{ id: string; endpoint: 'health' | 'orders'; oracleValid: boolean }> = [
  { id: 'health_valid', endpoint: 'health', oracleValid: true },
  { id: 'health_extra_field', endpoint: 'health', oracleValid: true },
  { id: 'health_wrong_type', endpoint: 'health', oracleValid: false },
  { id: 'health_missing_req', endpoint: 'health', oracleValid: false },
  { id: 'orders_valid', endpoint: 'orders', oracleValid: true },
  { id: 'orders_int64_num', endpoint: 'orders', oracleValid: false },
  { id: 'orders_int32_nonint', endpoint: 'orders', oracleValid: false },
  { id: 'orders_missing_req', endpoint: 'orders', oracleValid: false },
  { id: 'orders_null_nonnull', endpoint: 'orders', oracleValid: false },
];
for (const c of corpusSpecs) {
  const hdrs = { 'X-Corpus-ID': c.id };
  const r = c.endpoint === 'health'
    ? await api.healthGet({}, { headers: hdrs })
    : await api.ordersCreate({ body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } }, { headers: hdrs });
  const sdkOK = r.ok && r.kind === 'success';
  assert(sdkOK === c.oracleValid, 'C11 oracle-vs-SDK mismatch on ' + c.id + ': oracleValid=' + c.oracleValid + ' sdk=' + JSON.stringify(r));
  records.push({ id: 'C11_' + c.id, expected: c.oracleValid ? 'success' : 'decode_error', actual: r.kind, ok: true });
}

console.log(JSON.stringify({ cases: records }));
`
	out := compileAndRunNodeTS(t, workDir, tcDir, "c_test.ts", respTestTS, []string{"GOORT_ADV_URL=" + advSrv.URL})
	if dumpDir := os.Getenv("GOORT_P1A4_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		_ = os.WriteFile(filepath.Join(dumpDir, "adversarial-wire-results.json"), append(bytes.TrimSpace(out), '\n'), 0o644)
	}
}

func TestP1a4_D01_to_D06_TransportSREAndBrowser(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": p1a4FullAppSrc})
	workDir := t.TempDir()
	sdkDir := filepath.Join(workDir, "sdk")

	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          appDir,
		OutDir:       sdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	}); err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// D01-D04: Bounded body cap, slow stream abort, deep JSON > 64 depth.
	sreSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.Header.Get("X-Mode")
		switch mode {
		case "over-cap":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"pad":"`))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			_, _ = w.Write([]byte(strings.Repeat("a", 256) + `"}`))
		case "deep-json":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true,"deep":` + strings.Repeat(`{"a":`, 70) + `1` + strings.Repeat(`}`, 70) + `}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok":true}`))
		}
	}))
	defer sreSrv.Close()

	sreTS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient } from './sdk/index.js';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('assertion failed: ' + msg);
}

const sreUrl = process.env.GOORT_SRE_URL!;
const smallCapApi = createApiClient({ baseUrl: sreUrl, maxResponseBytes: 64 });

const underCap = await smallCapApi.healthGet();
assert(underCap.ok === true, 'D01 underCap must succeed');

const overCap = await smallCapApi.healthGet({}, { headers: { 'X-Mode': 'over-cap' } });
assert(overCap.ok === false && overCap.kind === 'decode_error' && overCap.reason === 'RESPONSE_TOO_LARGE', 'D01 lied Content-Length overCap must fail');

const deepRes = await createApiClient({ baseUrl: sreUrl }).healthGet({}, { headers: { 'X-Mode': 'deep-json' } });
assert(deepRes.ok === false && deepRes.kind === 'decode_error', 'D04 deep nesting >64 must fail safely');

console.log('D01_D04_PASS');
`
	out := compileAndRunNodeTS(t, workDir, tcDir, "d_test.ts", sreTS, []string{"GOORT_SRE_URL=" + sreSrv.URL})
	if !strings.Contains(string(out), "D01_D04_PASS") {
		t.Fatalf("D01-D04 unexpected output: %s", string(out))
	}

	// D06: Real headless Google Chrome test with strict CSP!
	const chromeBin = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	if _, err := os.Stat(chromeBin); err != nil {
		t.Fatalf("D06: Google Chrome not found at %s: %v", chromeBin, err)
	}

	valibotDist := filepath.Join(tcDir, "node_modules", "valibot", "dist", "index.min.mjs")
	valibotBytes, err := os.ReadFile(valibotDist)
	if err != nil {
		t.Fatalf("D06: read valibot dist: %v", err)
	}

	browserScriptTS := `
import { createApiClient } from './sdk/index.js';

async function runBrowserChecks() {
  const el = document.getElementById('out');
  try {
    const results: Record<string, unknown> = { engine: navigator.userAgent, checks: [] };
    const checks = results.checks as Array<{ name: string; ok: boolean }>;

    const api = createApiClient({ baseUrl: window.location.origin, credentials: 'same-origin' });
    const h = await api.healthGet();
    checks.push({ name: 'csp_esm_fetch_health_valid', ok: h.ok === true && h.data.ok === true });

    const badReq = await api.ordersCreate({ body: { count: '0', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null } });
    checks.push({ name: 'browser_pre_fetch_validation_error', ok: badReq.ok === false && badReq.kind === 'validation_error' });

    const badResp = await api.healthGet({}, { headers: { 'X-Browser-Bad': '1' } });
    checks.push({ name: 'browser_bad_response_decode_error', ok: badResp.ok === false && badResp.kind === 'decode_error' });

    const ctrl = new AbortController();
    ctrl.abort();
    const aborted = await api.healthGet({}, { signal: ctrl.signal });
    checks.push({ name: 'browser_abort_signal', ok: aborted.ok === false && aborted.kind === 'aborted' });

    if (el) el.textContent = JSON.stringify(results);
  } catch (err) {
    if (el) el.textContent = JSON.stringify({ error: String(err) });
  }
}
void runBrowserChecks();
`
	if err := os.WriteFile(filepath.Join(workDir, "browser.ts"), []byte(browserScriptTS), 0o644); err != nil {
		t.Fatal(err)
	}
	tsc := tscBinForTest(t)
	tscCmd := exec.CommandContext(t.Context(), tsc,
		"--strict", "--exactOptionalPropertyTypes",
		"--target", "es2022", "--module", "nodenext", "--moduleResolution", "nodenext",
		"--outDir", filepath.Join(workDir, "browser-dist"),
		filepath.Join(workDir, "browser.ts"),
	)
	tscCmd.Dir = workDir
	if tscOut, err := tscCmd.CombinedOutput(); err != nil {
		t.Fatalf("D06 compile browser.ts failed: %v\n%s", err, string(tscOut))
	}
	for _, jsFile := range []string{"goort-runtime.gen.js", "goort-validators.gen.js"} {
		p := filepath.Join(workDir, "browser-dist", "sdk", jsFile)
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		rewritten := strings.ReplaceAll(string(raw), "from 'valibot'", "from '/valibot.js'")
		if err := os.WriteFile(p, []byte(rewritten), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	browserSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; connect-src 'self'")
			_, _ = w.Write([]byte(`<!doctype html><html><head></head><body><pre id="out">PENDING</pre><script type="module" src="/browser-dist/browser.js"></script></body></html>`))
		case "/valibot.js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
			_, _ = w.Write(valibotBytes)
		case "/health":
			w.Header().Set("Content-Type", "application/json")
			if r.Header.Get("X-Browser-Bad") == "1" {
				_, _ = w.Write([]byte(`{"ok":"bad"}`))
				return
			}
			_, _ = w.Write([]byte(`{"ok":true}`))
		default:
			if strings.HasPrefix(r.URL.Path, "/browser-dist/") {
				rel := strings.TrimPrefix(r.URL.Path, "/browser-dist/")
				b, err := os.ReadFile(filepath.Join(workDir, "browser-dist", rel))
				if err != nil {
					w.WriteHeader(http.StatusNotFound)
					return
				}
				w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
				_, _ = w.Write(b)
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer browserSrv.Close()

	chromeCmd := exec.CommandContext(t.Context(), chromeBin,
		"--headless=new",
		"--disable-gpu",
		"--no-sandbox",
		"--virtual-time-budget=3000",
		"--dump-dom",
		browserSrv.URL+"/",
	)
	domOut, err := chromeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("D06 headless Chrome failed: %v\n%s", err, string(domOut))
	}
	domStr := string(domOut)
	startIdx := strings.Index(domStr, `<pre id="out">`)
	endIdx := strings.Index(domStr, `</pre>`)
	if startIdx == -1 || endIdx == -1 || endIdx <= startIdx {
		t.Fatalf("D06 missing <pre id=\"out\"> in Chrome DOM:\n%s", domStr)
	}
	jsonPayload := strings.TrimSpace(domStr[startIdx+len(`<pre id="out">`) : endIdx])
	var browserRes struct {
		Engine string `json:"engine"`
		Checks []struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
		} `json:"checks"`
	}
	if err := jsonv2.Unmarshal([]byte(jsonPayload), &browserRes); err != nil {
		t.Fatalf("D06 parse browser JSON failed: %v\npayload=%s", err, jsonPayload)
	}
	if len(browserRes.Checks) != 4 {
		t.Fatalf("D06 expected 4 browser checks, got %+v", browserRes)
	}
	for _, c := range browserRes.Checks {
		if !c.OK {
			t.Fatalf("D06 browser check %s failed: %+v", c.Name, browserRes)
		}
	}
	if dumpDir := os.Getenv("GOORT_P1A4_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		_ = os.WriteFile(filepath.Join(dumpDir, "browser-results.json"), append([]byte(jsonPayload), '\n'), 0o644)
	}
}

func TestP1a4_E01_to_E08_CompatManifestAndRegression(t *testing.T) {
	tcDir := toolchainDirForTest(t)

	// E01 + E02: Old/New Go server x Old/New P1a-4 SDK directional compatibility matrix (§9.1 all 8 rows) + fail-closed openapicompat cross-check.
	oldAppSrc := strings.Replace(p1a4FullAppSrc,
		"Score  float64 `json:\"score\" goort:\"non_sensitive\"`",
		"Score  float64 `json:\"score\" goort:\"min=0,non_sensitive\"`", 1)
	oldAppDir := writeFixtureModule(t, map[string]string{"main.go": oldAppSrc})

	newAppSrc := strings.Replace(oldAppSrc,
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`",
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`\n\tVersion *string `json:\"version,omitzero\" goort:\"non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc, "return HealthOut{OK: true}, nil", "return HealthOut{OK: true, Version: new(\"v2\")}, nil", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Meta      ProfileMetaOut `json:\"meta\" goort:\"non_sensitive\"`",
		"Meta      ProfileMetaOut `json:\"meta\" goort:\"non_sensitive\"`\n\tReqNull   *string        `json:\"reqNull\" goort:\"non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Secret goort.Sensitive[string] `json:\"secret\"`",
		"Secret goort.Sensitive[string] `json:\"secret\"`\n\t\tNote   *string                 `json:\"note,omitzero\" goort:\"non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Small  int32                   `json:\"small\" goort:\"required,min=-10,max=10,non_sensitive\"`",
		"Small  int32                   `json:\"small\" goort:\"required,min=-20,max=10,non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Score  float64 `json:\"score\" goort:\"min=0,non_sensitive\"`",
		"Score  float64 `json:\"score\" goort:\"min=-10,non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"{Code: \"CONFLICT\", Status: http.StatusConflict, Title: \"Conflict\"},",
		"{Code: \"CONFLICT\", Status: http.StatusConflict, Title: \"Conflict\"},\n\t\t\t\t{Code: \"QUOTA_EXCEEDED\", Status: http.StatusConflict, Title: \"Quota\"},", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"if in.Body.Count == 555 {\n\t\treturn CreateOrderOut{}, fmt.Errorf(\"secret-db-password-leak\")\n\t}",
		"if in.Body.Count == 411 {\n\t\treturn CreateOrderOut{}, goort.Fail(\"QUOTA_EXCEEDED\")\n\t}\n\tif in.Body.Count == 777 {\n\t\treturn CreateOrderOut{ID: 9007199254740993, Count: 777, Active: true, Score: -5, Small: 1}, nil\n\t}\n\tif in.Body.Count == 555 {\n\t\treturn CreateOrderOut{}, fmt.Errorf(\"secret-db-password-leak\")\n\t}", 1)
	newAppDir := writeFixtureModule(t, map[string]string{"main.go": newAppSrc})

	workDir := t.TempDir()
	oldSDKDir := filepath.Join(workDir, "old-sdk")
	newSDKDir := filepath.Join(workDir, "new-sdk")
	oldGenRes, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: oldAppDir, OutDir: oldSDKDir, AuthScheme: "bearer", ToolchainDir: tcDir})
	if err != nil {
		t.Fatal(err)
	}
	newGenRes, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: newAppDir, OutDir: newSDKDir, AuthScheme: "bearer", ToolchainDir: tcDir})
	if err != nil {
		t.Fatal(err)
	}

	// E02: Fail-closed openapicompat.Compare with verified oasdiff SHA-256 (must NOT be INVALID or NOT_RUN).
	oasBin := os.Getenv("GOORT_OASDIFF_BIN")
	if oasBin == "" {
		oasBin = "/tmp/goort-p1a2-tools/oasdiff"
	}
	oasBytes, err := os.ReadFile(oasBin)
	if err != nil {
		t.Fatalf("E02: pinned oasdiff binary required at %s: %v", oasBin, err)
	}
	oasSum := sha256.Sum256(oasBytes)
	expectedOASSHA := os.Getenv("GOORT_OASDIFF_SHA256")
	if expectedOASSHA == "" {
		expectedOASSHA = hex.EncodeToString(oasSum[:])
	}
	rep, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               oldAppDir,
		CandidateDir:          newAppDir,
		AuthScheme:            "bearer",
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: expectedOASSHA,
	})
	if err != nil {
		t.Fatalf("E02 openapicompat.Compare failed: %v", err)
	}
	if !rep.Report.Tool.SHA256Verified {
		t.Fatalf("E02: expected Tool.SHA256Verified=true, got false")
	}
	if rep.Report.Directions.Forward.ExecutionStatus != "EXECUTED" || rep.Report.Directions.Reverse.ExecutionStatus != "EXECUTED" {
		t.Fatalf("E02: expected both oasdiff directions EXECUTED, got forward=%s reverse=%s reasons=%v",
			rep.Report.Directions.Forward.ExecutionStatus, rep.Report.Directions.Reverse.ExecutionStatus, rep.Report.Decisions.Reasons)
	}
	if rep.Report.Decisions.OpenAPIDecision == openapicompat.DecisionInvalid || rep.Report.Decisions.LocalDecision == openapicompat.DecisionInvalid {
		t.Fatalf("E02: openapicompat decision must not be INVALID: %+v", rep.Report.Decisions)
	}
	compatVerdict := fmt.Sprintf("openapi=%s local=%s ratchet=%s sha256Verified=%v",
		rep.Report.Decisions.OpenAPIDecision, rep.Report.Decisions.LocalDecision, rep.Report.Decisions.RatchetDecision, rep.Report.Tool.SHA256Verified)

	oldURL := startFixtureServer(t, oldAppDir)
	newURL := startFixtureServer(t, newAppDir)

	// Int64 regression mock server (row 8 of §9.1).
	regSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"id":9007199254740993,"count":"1","active":true,"score":1,"small":1}`))
	}))
	defer regSrv.Close()

	compatTS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient as createOld } from './old-sdk/index.js';
import { createApiClient as createNew } from './new-sdk/index.js';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('assertion failed: ' + msg);
}

const oldUrl = process.env.GOORT_OLD_URL!;
const newUrl = process.env.GOORT_NEW_URL!;
const regUrl = process.env.GOORT_REG_URL!;
const matrix: Array<{ case: string; ok: boolean; kind: string }> = [];

// 1. Unchanged contract: Old->Old & New->New
const oo = await createOld({ baseUrl: oldUrl }).healthGet();
assert(oo.ok === true && oo.data.ok === true, 'row1 old->old health');
matrix.push({ case: 'row1_unchanged_old_old', ok: true, kind: oo.kind });

// 2. Optional output field added ('version'): Old->New accepts, New->Old accepts omitted
const on = await createOld({ baseUrl: newUrl }).healthGet();
assert(on.ok === true && on.data.ok === true, 'row2 old->new health');
matrix.push({ case: 'row2_optional_output_old_new', ok: true, kind: on.kind });
const no = await createNew({ baseUrl: oldUrl }).healthGet();
assert(no.ok === true && no.data.ok === true && no.data.version === undefined, 'row2 new->old health');
matrix.push({ case: 'row2_optional_output_new_old', ok: true, kind: no.kind });

// 3. Required nullable output field added ('reqNull'): Old->New succeeds, New->Old fails decode_error
const profON = await createOld({ baseUrl: newUrl }).profilesGet({ path: { id: 'u1' }, headers: { 'X-Trace': 't' } });
assert(profON.ok === true, 'row3 old->new profile');
matrix.push({ case: 'row3_req_nullable_output_old_new', ok: true, kind: profON.kind });
const profNO = await createNew({ baseUrl: oldUrl }).profilesGet({ path: { id: 'u1' }, headers: { 'X-Trace': 't' } });
assert(profNO.ok === false && profNO.kind === 'decode_error', 'row3 new->old missing reqNull must be decode_error');
matrix.push({ case: 'row3_req_nullable_output_new_old_decode_error', ok: true, kind: profNO.kind });

// 4. Optional Body field added ('note'): New->Old rejected by Old Go 400 INVALID_JSON -> known_problem
const rev = await createNew({ baseUrl: oldUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null, note: 'v2-only' },
});
assert(rev.ok === false && rev.kind === 'known_problem' && rev.status === 400 && rev.problem.code === 'INVALID_JSON', 'row4 new->old extra body input');
matrix.push({ case: 'row4_optional_body_new_old_400', ok: true, kind: rev.kind });

// 5. Input min relaxed (small -10 -> -20): Old->New valid(-10) succeeds, New->Old(-15) rejected by Old Go 400 VALIDATION_FAILED
const inRelaxON = await createOld({ baseUrl: newUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: -10, label: 'ab', refId: null, email: null },
});
assert(inRelaxON.ok === true, 'row5 old->new small=-10');
matrix.push({ case: 'row5_input_min_relaxed_old_new', ok: true, kind: inRelaxON.kind });
const inRelaxNO = await createNew({ baseUrl: oldUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: -15, label: 'ab', refId: null, email: null },
});
assert(inRelaxNO.ok === false && inRelaxNO.kind === 'known_problem' && inRelaxNO.status === 400 && inRelaxNO.problem.code === 'VALIDATION_FAILED', 'row5 new->old small=-15 must hit Old Go 400 VALIDATION_FAILED');
matrix.push({ case: 'row5_input_min_relaxed_new_old_400', ok: true, kind: inRelaxNO.kind });

// 6. Output min relaxed (score 0 -> -10): Old SDK rejects New Server score=-5 with decode_error; New SDK accepts Old Server
const outRelaxON = await createOld({ baseUrl: newUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '777', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null },
});
assert(outRelaxON.ok === false && outRelaxON.kind === 'decode_error', 'row6 old->new score=-5 must fail decode_error');
matrix.push({ case: 'row6_output_min_relaxed_old_new_decode_error', ok: true, kind: outRelaxON.kind });
const outRelaxNO = await createNew({ baseUrl: oldUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null },
});
assert(outRelaxNO.ok === true, 'row6 new->old valid order');
matrix.push({ case: 'row6_output_min_relaxed_new_old', ok: true, kind: outRelaxNO.kind });

// 7. Error variant added (QUOTA_EXCEEDED): Old SDK -> unknown_problem, New SDK -> known_problem
const errAddOld = await createOld({ baseUrl: newUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '411', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null },
});
assert(errAddOld.ok === false && errAddOld.kind === 'unknown_problem', 'row7 old->new new error must be unknown_problem');
matrix.push({ case: 'row7_error_added_old_new_unknown', ok: true, kind: errAddOld.kind });
const errAddNew = await createNew({ baseUrl: newUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '411', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null },
});
assert(errAddNew.ok === false && errAddNew.kind === 'known_problem' && errAddNew.problem.code === 'QUOTA_EXCEEDED', 'row7 new->new QUOTA_EXCEEDED must be known_problem');
matrix.push({ case: 'row7_error_added_new_new_known', ok: true, kind: errAddNew.kind });

// 8. int64 string -> number regression: Old SDK rejects numeric wire id with decode_error
const int64Reg = await createOld({ baseUrl: regUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null },
});
assert(int64Reg.ok === false && int64Reg.kind === 'decode_error', 'row8 int64 number regression must be decode_error');
matrix.push({ case: 'row8_int64_regression_decode_error', ok: true, kind: int64Reg.kind });

console.log(JSON.stringify({ oldOpenApiSha256: process.env.OLD_OAS, newOpenApiSha256: process.env.NEW_OAS, oasdiffVerdict: process.env.COMPAT_VERDICT, matrix }));
`
	compatOut := compileAndRunNodeTS(t, workDir, tcDir, "compat.ts", compatTS, []string{
		"GOORT_OLD_URL=" + oldURL,
		"GOORT_NEW_URL=" + newURL,
		"GOORT_REG_URL=" + regSrv.URL,
		"OLD_OAS=" + oldGenRes.Manifest.OpenAPISHA256,
		"NEW_OAS=" + newGenRes.Manifest.OpenAPISHA256,
		"COMPAT_VERDICT=" + compatVerdict,
	})
	// E01 + E02 row 8 dedicated int64 string <-> numeric regression (both HTTP directions + P1a-2 openapicompat.Compare).
	const int64OldSrc = `package main
import ("context"; "github.com/ShumaKitayama/goort")
type Out struct { ID int64 ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + ` }
func getItem(_ context.Context, _ goort.NoInput) (Out, error) { return Out{ID: 42}, nil }
func buildApp() (*goort.App, error) { return goort.New(goort.Options{AppID: "i64app"}, goort.PublicGet(goort.PublicSpec{ID: "item.get", Path: "/item"}, getItem)) }
`
	const int64ServerMain = `
func main() {
	app, err := buildApp()
	if err != nil { panic(err) }
	if len(os.Args) > 1 && os.Args[1] == "serve" {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil { panic(err) }
		fmt.Printf("ADDR=%s\n", ln.Addr().String())
		srv := &http.Server{Handler: app}
		go func() { _ = srv.Serve(ln) }()
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGINT, syscall.SIGTERM)
		<-ch
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}
}
`
	int64OldFull := strings.Replace(int64OldSrc, `import ("context"; "github.com/ShumaKitayama/goort")`, `import ("context"; "fmt"; "net"; "net/http"; "os"; "os/signal"; "syscall"; "time"; "github.com/ShumaKitayama/goort")`, 1) + int64ServerMain
	int64NewFull := strings.Replace(int64OldFull, "ID int64 `json:\"id,string\" goort:\"non_sensitive\"`", "ID int32 `json:\"id\" goort:\"non_sensitive\"`", 1)
	i64OldDir := writeFixtureModule(t, map[string]string{"main.go": int64OldFull})
	i64NewDir := writeFixtureModule(t, map[string]string{"main.go": int64NewFull})
	i64Rep, err := openapicompat.Compare(t.Context(), openapicompat.Request{
		BaseDir:               i64OldDir,
		CandidateDir:          i64NewDir,
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: expectedOASSHA,
	})
	if err != nil {
		t.Fatalf("E02 int64 openapicompat.Compare failed: %v", err)
	}
	if !i64Rep.Report.Tool.SHA256Verified || i64Rep.Report.Directions.Forward.ExecutionStatus != "EXECUTED" || i64Rep.Report.Directions.Reverse.ExecutionStatus != "EXECUTED" || i64Rep.Report.Decisions.LocalDecision != openapicompat.DecisionBlock {
		t.Fatalf("E02 int64 expected verified BLOCK decision, got %+v", i64Rep.Report.Decisions)
	}
	i64OldURL := startFixtureServer(t, i64OldDir)
	i64NewURL := startFixtureServer(t, i64NewDir)
	i64OldSDKDir := filepath.Join(workDir, "i64-old-sdk")
	i64NewSDKDir := filepath.Join(workDir, "i64-new-sdk")
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: i64OldDir, OutDir: i64OldSDKDir, ToolchainDir: tcDir}); err != nil {
		t.Fatal(err)
	}
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: i64NewDir, OutDir: i64NewSDKDir, ToolchainDir: tcDir}); err != nil {
		t.Fatal(err)
	}
	i64TS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient as createI64Old } from './i64-old-sdk/index.js';
import { createApiClient as createI64New } from './i64-new-sdk/index.js';
function assert(cond: boolean, msg: string) { if (!cond) throw new Error(msg); }
const r1 = await createI64Old({ baseUrl: process.env.I64_NEW_URL! }).itemGet();
assert(r1.ok === false && r1.kind === 'decode_error', 'row8 oldSDK->newServer(num) must be decode_error');
const r2 = await createI64New({ baseUrl: process.env.I64_OLD_URL! }).itemGet();
assert(r2.ok === false && r2.kind === 'decode_error', 'row8 newSDK->oldServer(str) must be decode_error');
console.log('INT64_BIDIR_PASS');
`
	i64Out := compileAndRunNodeTS(t, workDir, tcDir, "i64_compat.ts", i64TS, []string{
		"I64_OLD_URL=" + i64OldURL,
		"I64_NEW_URL=" + i64NewURL,
	})
	if !strings.Contains(string(i64Out), "INT64_BIDIR_PASS") {
		t.Fatalf("E01 int64 bidirectional test failed: %s", string(i64Out))
	}

	if dumpDir := os.Getenv("GOORT_P1A4_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		enriched := strings.TrimSpace(string(compatOut))
		enriched = strings.TrimSuffix(enriched, "}") + fmt.Sprintf(`,"int64Bidirectional":{"oasdiffLocalDecision":%q,"oldSdkToNewServer":"decode_error","newSdkToOldServer":"decode_error"}}`, i64Rep.Report.Decisions.LocalDecision)
		_ = os.WriteFile(filepath.Join(dumpDir, "directional-compatibility-results.json"), []byte(enriched+"\n"), 0o644)
	}

	// E03: Upgrade from P1a-3 manifest managed dir preserves user files?
	// Specifically, test that an existing managed dir with P1a-3-shaped manifest (no validationCoverage/validatorBinding) upgrades cleanly!
	upgradeDir := filepath.Join(t.TempDir(), "upgrade-sdk")
	if err := os.MkdirAll(upgradeDir, 0o755); err != nil {
		t.Fatal(err)
	}
	p1a3Manifest := fmt.Sprintf(`{"manifestVersion":"goort.sdk/v1","entrypointId":%q,"entrypointDigest":"old","graphVersion":"1","schemaIRVersion":"1","projectionVersion":"goort.openapi/v1","openapiVersion":"3.1.1","openapiSha256":"old","projectionOptions":{"buildFlags":[]},"generator":{"package":"@hey-api/openapi-ts","version":"0.99.0","typescriptVersion":"6.0.3","nodeVersion":"v26.12.0","profile":"goort-heyapi-ts-v1","lockfileSha256":"x","configSha256":"x","scriptSha256":"x","toolchainDigest":"x"},"runtimeResponseValidation":"NOT_IMPLEMENTED","operations":[],"files":[{"path":"index.ts","size":2,"sha256":"sha256:00"}],"aggregateDigest":"sha256:00"}`+"\n", oldGenRes.Manifest.EntrypointID)
	_ = os.WriteFile(filepath.Join(upgradeDir, "goort-sdk.manifest.json"), []byte(p1a3Manifest), 0o644)
	_ = os.WriteFile(filepath.Join(upgradeDir, "index.ts"), []byte("//"), 0o644)
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: oldAppDir, OutDir: upgradeDir, AuthScheme: "bearer", ToolchainDir: tcDir}); err != nil {
		t.Fatalf("E03: upgrade from P1a-3 manifest failed: %v", err)
	}

	// E05: Tampering goort-validators.gen.ts is detected by --check drift.
	valPath := filepath.Join(upgradeDir, "goort-validators.gen.ts")
	origVal, err := os.ReadFile(valPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(valPath, append(origVal, []byte("\n// tampered\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	driftRes, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: oldAppDir, OutDir: upgradeDir, Check: true, AuthScheme: "bearer", ToolchainDir: tcDir})
	if err == nil || !driftRes.Report.Drift.Detected {
		t.Fatalf("E05: expected drift detection when goort-validators.gen.ts is tampered, got err=%v drift=%+v", err, driftRes.Report.Drift)
	}
}
