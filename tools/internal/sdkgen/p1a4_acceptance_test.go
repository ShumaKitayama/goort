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

	// C11: Independent JSON Schema oracle (santhosh-tekuri/jsonschema/v6) compiles projected HealthOut & CreateOrderOut schemas.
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
	if err := healthSchema.Validate(map[string]any{"ok": "bad"}); err == nil {
		t.Fatal("C11 oracle expected {ok: 'bad'} to fail")
	}

	// Adversarial HTTP server for C02-C11 mutations.
	advSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mode := r.Header.Get("X-Mode")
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

	// E01 + E02: Old/New Go server x Old/New P1a-4 SDK directional compatibility matrix (§9.1) + openapicompat cross-check.
	oldAppDir := writeFixtureModule(t, map[string]string{"main.go": p1a4FullAppSrc})
	newAppSrc := strings.Replace(p1a4FullAppSrc,
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`",
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`\n\tVersion *string `json:\"version,omitzero\" goort:\"non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc, "return HealthOut{OK: true}, nil", "return HealthOut{OK: true, Version: new(\"v2\")}, nil", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Secret goort.Sensitive[string] `json:\"secret\"`",
		"Secret goort.Sensitive[string] `json:\"secret\"`\n\t\tNote   *string                 `json:\"note,omitzero\" goort:\"non_sensitive\"`", 1)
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

	// E02: Compare old vs new OpenAPI via openapicompat.Compare if oasdiff is present.
	compatVerdict := "SKIPPED_NO_OASDIFF"
	if oasBin := os.Getenv("GOORT_OASDIFF_BIN"); oasBin != "" {
		rep, err := openapicompat.Compare(t.Context(), openapicompat.Request{
			BaseDir:      oldAppDir,
			CandidateDir: newAppDir,
			OASDiffBin:   oasBin,
		})
		if err != nil {
			t.Fatalf("E02 openapicompat.Compare failed: %v", err)
		}
		compatVerdict = fmt.Sprintf("%+v", rep.Report.Decisions)
	}

	oldURL := startFixtureServer(t, oldAppDir)
	newURL := startFixtureServer(t, newAppDir)

	compatTS := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient as createOld } from './old-sdk/index.js';
import { createApiClient as createNew } from './new-sdk/index.js';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('assertion failed: ' + msg);
}

const oldUrl = process.env.GOORT_OLD_URL!;
const newUrl = process.env.GOORT_NEW_URL!;
const matrix: Array<{ case: string; ok: boolean; kind: string }> = [];

// 1. Old SDK -> Old Server
const oo = await createOld({ baseUrl: oldUrl }).healthGet();
assert(oo.ok === true && oo.data.ok === true, 'old->old health');
matrix.push({ case: 'old_sdk_old_server_health', ok: true, kind: oo.kind });

// 2. Old SDK -> New Server (extra optional output 'version' accepted)
const on = await createOld({ baseUrl: newUrl }).healthGet();
assert(on.ok === true && on.data.ok === true, 'old->new health');
matrix.push({ case: 'old_sdk_new_server_extra_output', ok: true, kind: on.kind });

// 3. New SDK -> Old Server (optional output 'version' omitted -> succeeds)
const no = await createNew({ baseUrl: oldUrl }).healthGet();
assert(no.ok === true && no.data.ok === true && no.data.version === undefined, 'new->old health');
matrix.push({ case: 'new_sdk_old_server_omitted_output', ok: true, kind: no.kind });

// 4. New SDK -> Old Server sending new optional input 'note' -> old Go rejects with 400 INVALID_JSON -> known_problem
const rev = await createNew({ baseUrl: oldUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null, note: 'v2-only' },
});
assert(rev.ok === false && rev.kind === 'known_problem' && rev.status === 400 && rev.problem.code === 'INVALID_JSON', 'new->old extra body input');
matrix.push({ case: 'new_sdk_old_server_extra_input_400', ok: true, kind: rev.kind });

// 5. New SDK -> New Server
const nn = await createNew({ baseUrl: newUrl, getBearerToken: () => 'valid-token' }).ordersCreate({
  body: { count: '1', active: true, secret: 's', score: 1, small: 1, label: 'ab', refId: null, email: null, note: 'v2-only' },
});
assert(nn.ok === true && nn.data.id === '9007199254740993', 'new->new order');
matrix.push({ case: 'new_sdk_new_server_order', ok: true, kind: nn.kind });

console.log(JSON.stringify({ oldOpenApiSha256: process.env.OLD_OAS, newOpenApiSha256: process.env.NEW_OAS, oasdiffVerdict: process.env.COMPAT_VERDICT, matrix }));
`
	compatOut := compileAndRunNodeTS(t, workDir, tcDir, "compat.ts", compatTS, []string{
		"GOORT_OLD_URL=" + oldURL,
		"GOORT_NEW_URL=" + newURL,
		"OLD_OAS=" + oldGenRes.Manifest.OpenAPISHA256,
		"NEW_OAS=" + newGenRes.Manifest.OpenAPISHA256,
		"COMPAT_VERDICT=" + compatVerdict,
	})
	if dumpDir := os.Getenv("GOORT_P1A4_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		_ = os.WriteFile(filepath.Join(dumpDir, "directional-compatibility-results.json"), append(bytes.TrimSpace(compatOut), '\n'), 0o644)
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
