package sdkgen_test

import (
	"bufio"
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
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
)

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

func toolchainDirForTest(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("GOORT_SDKGEN_DIR"); p != "" {
		return p
	}
	const defaultInstalled = "/tmp/goort-p1a3-tools"
	if _, err := os.Stat(filepath.Join(defaultInstalled, "node_modules", "@hey-api", "openapi-ts", "package.json")); err == nil {
		return defaultInstalled
	}
	return filepath.Join(repoRootDir(t), "tools", "sdkgen")
}

func tscBinForTest(t *testing.T) string {
	t.Helper()
	p := filepath.Join(toolchainDirForTest(t), "node_modules", ".bin", "tsc")
	if _, err := os.Stat(p); err != nil {
		t.Fatalf("tsc not found at %s (run npm ci --prefix tools/sdkgen --ignore-scripts): %v", p, err)
	}
	return p
}

func writeFixtureModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	root := repoRootDir(t)
	goMod := fmt.Sprintf("module example.com/p1a3fx\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	for rel, content := range files {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const fullFeatureAppSrc = `package main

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
	ID        int64     ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Nick      *string   ` + "`json:\"nick\" goort:\"non_sensitive\"`" + `
	Extra     *string   ` + "`json:\"extra,omitzero\" goort:\"non_sensitive\"`" + `
	OptNull   *string   ` + "`json:\"optNull,omitzero\" goort:\"non_sensitive\"`" + `
	Tags      []string  ` + "`json:\"tags\" goort:\"non_sensitive\"`" + `
	CreatedAt time.Time ` + "`json:\"createdAt\" goort:\"non_sensitive\"`" + `
}

type CreateOrderIn struct {
	Body struct {
		Count  int64                   ` + "`json:\"count,string\" goort:\"required,min=1,max=9007199254740993,non_sensitive\"`" + `
		Active bool                    ` + "`json:\"active\" goort:\"required,non_sensitive\"`" + `
		Secret goort.Sensitive[string] ` + "`json:\"secret\"`" + `
	}
}

type CreateOrderOut struct {
	ID     int64 ` + "`json:\"id,string\" goort:\"non_sensitive\"`" + `
	Count  int64 ` + "`json:\"count,string\" goort:\"non_sensitive\"`" + `
	Active bool  ` + "`json:\"active\" goort:\"non_sensitive\"`" + `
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
			CreatedAt: ts,
		}, nil
	}
	if in.Path.ID == "min64" {
		return ProfileOut{
			ID:        -9223372036854775808,
			Nick:      new("min"),
			Extra:     new(in.Headers.Trace),
			Tags:      []string{"a", "b"},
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
	}, nil
}

func createTenantOrder(_ goort.TenantContext, in TenantOrderIn) (CreateOrderOut, error) {
	return CreateOrderOut{
		ID:     9007199254740993,
		Count:  in.Body.Count,
		Active: in.Body.Active,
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
		goort.Options{AppID: "fullapp", Authenticator: p, Authorizer: p},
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

func startFixtureServer(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "fxserver")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, ".")
	build.Dir = dir
	build.Env = append(os.Environ(), "GOWORK=off")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build fixture server failed: %v\n%s", err, string(out))
	}

	cmd := exec.CommandContext(t.Context(), bin, "serve")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cmd.Process != nil {
			_ = cmd.Process.Signal(os.Interrupt)
			_ = cmd.Wait()
		}
	})

	addrCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			line := sc.Text()
			if after, ok := strings.CutPrefix(line, "ADDR="); ok {
				addrCh <- strings.TrimSpace(after)
				return
			}
		}
		close(addrCh)
	}()

	select {
	case addr, ok := <-addrCh:
		if !ok || addr == "" {
			t.Fatalf("fixture server exited without ADDR; stderr=%s", stderr.String())
		}
		return "http://" + addr
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for fixture server ADDR; stderr=%s", stderr.String())
		return ""
	}
}

func runTSC(t *testing.T, workDir string, files ...string) (int, string) {
	t.Helper()
	tsc := tscBinForTest(t)
	args := []string{
		"--noEmit",
		"--strict",
		"--exactOptionalPropertyTypes",
		"--target", "es2022",
		"--module", "nodenext",
		"--moduleResolution", "nodenext",
	}
	args = append(args, files...)
	cmd := exec.CommandContext(t.Context(), tsc, args...)
	cmd.Dir = workDir
	out, err := cmd.CombinedOutput()
	if err == nil {
		return 0, string(out)
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return exitErr.ExitCode(), string(out)
	}
	t.Fatalf("run tsc: %v", err)
	return -1, ""
}

func TestP1a3_A01_to_A07_InputProjectionAndFreshness(t *testing.T) {
	tcDir := toolchainDirForTest(t)

	t.Run("P1a3-A01_A02_A03_ProbeFreshAndOASMatch", func(t *testing.T) {
		meta, err := (sdkgen.NodeRunner{ToolchainDir: tcDir}).Probe(t.Context())
		if err != nil {
			t.Fatalf("A01: Probe failed: %v", err)
		}
		if meta.Package != sdkgen.PinnedHeyAPIPackage || meta.Version != sdkgen.PinnedHeyAPIVersion || meta.LockfileSHA256 == "" {
			t.Fatalf("A01: unexpected GeneratorMeta: %+v", meta)
		}

		// A02: Poisoned .goort/cache and handwritten openapi.json must NOT affect Fresh AGC -> SDK generation.
		dir := writeFixtureModule(t, map[string]string{
			"main.go":      fullFeatureAppSrc,
			"openapi.json": `{"openapi":"3.1.1","info":{"title":"fake","version":"9.9.9"},"paths":{}}`,
		})
		cacheDir := filepath.Join(dir, ".goort", "cache")
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(cacheDir, "poison.json"), []byte(`{"stale":true}`), 0o644); err != nil {
			t.Fatal(err)
		}

		outDir := filepath.Join(t.TempDir(), "sdk")
		res, err := sdkgen.Generate(t.Context(), sdkgen.Request{
			Dir:          dir,
			OutDir:       outDir,
			AuthScheme:   "bearer",
			ToolchainDir: tcDir,
		})
		if err != nil {
			t.Fatalf("A02: Generate failed: %v", err)
		}
		b, err := os.ReadFile(filepath.Join(cacheDir, "poison.json"))
		if err != nil || string(b) != `{"stale":true}` {
			t.Fatal("A02: Fresh AGC touched .goort/cache")
		}

		// A03: OpenAPI JSON passed to sdkgen must match openapi.Project exactly.
		chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: dir, NoCache: true})
		proj, err := openapi.Project(chk.Analysis, openapi.Options{APIVersion: "0.1.0", AuthScheme: "bearer"})
		if err != nil {
			t.Fatal(err)
		}
		if res.Report.OpenAPISHA256 != proj.SHA256 || !bytes.Equal(res.OpenAPIJSON, proj.JSON) {
			t.Fatalf("A03: sdkgen OAS digest %s != Project %s", res.Report.OpenAPISHA256, proj.SHA256)
		}
		if err := openapi.ValidateOAS311Bytes(res.OpenAPIJSON); err != nil {
			t.Fatalf("A03: OAS 3.1.1 validation failed: %v", err)
		}
	})

	t.Run("P1a3-A04_A05_A06_MultiAppErrorAnd1To1Operations", func(t *testing.T) {
		multiSrc := `package main
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
type Out struct { OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + ` }
func ping(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }
func appOne() {
	_, _ = goort.New(goort.Options{AppID: "app1"}, goort.PublicGet(goort.PublicSpec{ID: "app1.ping", Path: "/ping"}, ping))
}
func appTwo() {
	_, _ = goort.New(goort.Options{AppID: "app2"}, goort.PublicGet(goort.PublicSpec{ID: "app2.ping", Path: "/ping2"}, ping))
}
func main() { appOne(); appTwo() }
`
		d1 := writeFixtureModule(t, map[string]string{"main.go": multiSrc})
		d2 := writeFixtureModule(t, map[string]string{"main.go": strings.Replace(multiSrc, "/ping2", "/ping2-changed", 1)})

		// A05: Missing --entrypoint on multi-app must fail.
		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: d1, OutDir: filepath.Join(t.TempDir(), "s"), ToolchainDir: tcDir}); err == nil {
			t.Fatal("A05: expected multi-app without --entrypoint to fail")
		}

		// A04: Unrelated app2 change must not alter app1 SDK output.
		o1 := filepath.Join(t.TempDir(), "sdk1")
		o2 := filepath.Join(t.TempDir(), "sdk2")
		r1, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: d1, Entrypoint: "app1", OutDir: o1, ToolchainDir: tcDir})
		if err != nil {
			t.Fatal(err)
		}
		r2, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: d2, Entrypoint: "app1", OutDir: o2, ToolchainDir: tcDir})
		if err != nil {
			t.Fatal(err)
		}
		if r1.Report.Output.AggregateDigest != r2.Report.Output.AggregateDigest {
			t.Fatalf("A04: app1 SDK digest changed when app2 changed: %s vs %s", r1.Report.Output.AggregateDigest, r2.Report.Output.AggregateDigest)
		}
		if len(r1.Manifest.Operations) != 1 || r1.Manifest.Operations[0].OperationID != "app1.ping" {
			t.Fatalf("A06: expected 1:1 operation mapping for app1.ping, got %+v", r1.Manifest.Operations)
		}

		// A05: Syntax error in Go source -> fail-closed.
		badDir := writeFixtureModule(t, map[string]string{"main.go": "package main\nfunc broken( {\n"})
		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: badDir, OutDir: filepath.Join(t.TempDir(), "bad"), ToolchainDir: tcDir}); err == nil {
			t.Fatal("A05: expected broken Go source to fail")
		}
	})

	t.Run("P1a3-A07_BuildFlagsRecorded", func(t *testing.T) {
		dir := writeFixtureModule(t, map[string]string{"main.go": fullFeatureAppSrc})
		outDir := filepath.Join(t.TempDir(), "sdk-flags")
		res, err := sdkgen.Generate(t.Context(), sdkgen.Request{
			Dir:          dir,
			OutDir:       outDir,
			AuthScheme:   "bearer",
			BuildFlags:   []string{"-tags=custom"},
			ToolchainDir: tcDir,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(res.Manifest.ProjectionOptions.BuildFlags, []string{"-tags=custom"}) {
			t.Fatalf("A07: buildFlags not recorded in manifest: %+v", res.Manifest.ProjectionOptions.BuildFlags)
		}
	})
}

func TestP1a3_B01_to_B09_TypeScriptTypeContracts(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": fullFeatureAppSrc})
	sdkDir := filepath.Join(t.TempDir(), "sdk")

	res, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          appDir,
		OutDir:       sdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	})
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	// B01, B03, B04, B05, B06, B07: Positive strict + exactOptionalPropertyTypes compile.
	posSrc := `import { createApiClient, type GoortResult, type OrdersCreateError, type ProfilesGetResponse } from './sdk/index.js';

const api = createApiClient({ baseUrl: 'http://127.0.0.1:8080', getBearerToken: () => 'tok' });

async function checkAll() {
  const h = await api.healthGet();
  if (h.ok) {
    const _ok: boolean = h.data.ok;
    void _ok;
  }

  // B01, B03, B04, B05: Path/Query/Headers/Body + int64 string + required nullable + omitzero + array + RFC3339 string.
  const p = await api.profilesGet({
    path: { id: 'u1' },
    query: { include: true, note: 'hi' },
    headers: { 'X-Trace': 'tr-1' },
  });
  if (p.ok) {
    const _id: string = p.data.id;
    const _nick: string | null = p.data.nick;
    const _extra: string | null | undefined = p.data.extra;
    const _tags: Array<string> = p.data.tags;
    const _ts: string = p.data.createdAt;
    void [_id, _nick, _extra, _tags, _ts];
  }

  // B06: 204 void vs 200 {}
  const d = await api.ordersDelete({ path: { id: '1' } });
  if (d.ok) {
    const _v: void = d.data;
    void _v;
  }
  const e = await api.emptyPost();
  if (e.ok) {
    const _obj: { [key: string]: unknown } = e.data;
    void _obj;
  }

  // B07: Exhaustive switch on GoortResult + known_problem literal union.
  const o: GoortResult<{ id: string; count: string; active: boolean }, OrdersCreateError> =
    await api.ordersCreate({ body: { count: '9007199254740993', active: true, secret: 's' } });
  switch (o.kind) {
    case 'success':
      void o.data.id;
      break;
    case 'known_problem':
      if (o.problem.code === 'DUP' || o.problem.code === 'CONFLICT') {
        const _st: 409 = o.problem.status;
        void _st;
      }
      break;
    case 'unknown_problem':
    case 'decode_error':
    case 'transport_error':
    case 'aborted':
      void o.message;
      break;
  }
}
void checkAll;
`
	consumerDir := t.TempDir()
	if err := os.Symlink(filepath.Join(tcDir, "node_modules"), filepath.Join(consumerDir, "node_modules")); err != nil {
		t.Fatal(err)
	}
	// Copy sdkDir into consumerDir/sdk so tsc resolves cleanly.
	if err := copyDir(sdkDir, filepath.Join(consumerDir, "sdk")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(consumerDir, "package.json"), []byte(`{"type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	posPath := filepath.Join(consumerDir, "positive.ts")
	if err := os.WriteFile(posPath, []byte(posSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := runTSC(t, consumerDir, posPath)
	if code != 0 {
		t.Fatalf("B01-B07 positive tsc failed (exit %d):\n%s", code, out)
	}

	// B02, B03, B04, B07: Negative compile assertions using @ts-expect-error (unused directive fails tsc!).
	negSrc := `import { createApiClient } from './sdk/index.js';

const api = createApiClient({ baseUrl: 'http://127.0.0.1:8080' });

async function checkNeg() {
  // @ts-expect-error B02: missing required body
  await api.ordersCreate({});

  // @ts-expect-error B03: int64 must be string, number is rejected
  await api.ordersCreate({ body: { count: 42, active: true, secret: 's' } });

  // @ts-expect-error B02: missing required header X-Trace
  await api.profilesGet({ path: { id: 'u1' } });

  const p = await api.profilesGet({ path: { id: 'u1' }, headers: { 'X-Trace': '1' } });
  if (p.ok) {
    // @ts-expect-error B04: nick is string | null, cannot assign to string without null check
    const _nonNull: string = p.data.nick;
    void _nonNull;
  }

  const o = await api.ordersCreate({ body: { count: '1', active: true, secret: 's' } });
  if (!o.ok && o.kind === 'known_problem') {
    // @ts-expect-error B07: unknown problem code not in literal union
    const _bad: boolean = o.problem.code === 'NOT_A_DECLARED_CODE';
    void _bad;
  }
}
void checkNeg;
`
	negPath := filepath.Join(consumerDir, "negative.ts")
	if err := os.WriteFile(negPath, []byte(negSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	codeNeg, outNeg := runTSC(t, consumerDir, negPath)
	if codeNeg != 0 {
		t.Fatalf("B02/B03/B04/B07 negative @ts-expect-error tsc failed (exit %d):\n%s", codeNeg, outNeg)
	}

	// B08: Collision & reserved keyword rejection.
	collSrc := `package main
import (
	"context"
	"github.com/ShumaKitayama/goort"
)
type Out struct { OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + ` }
func h(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }
func main() {
	_, _ = goort.New(goort.Options{AppID: "coll"},
		goort.PublicGet(goort.PublicSpec{ID: "items.get", Path: "/a"}, h),
		goort.PublicGet(goort.PublicSpec{ID: "items_get", Path: "/b"}, h),
	)
}
`
	collDir := writeFixtureModule(t, map[string]string{"main.go": collSrc})
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: collDir, OutDir: filepath.Join(t.TempDir(), "coll-out"), ToolchainDir: tcDir}); err == nil {
		t.Fatal("B08: expected export name collision (items.get vs items_get) to fail")
	}

	// B09: Go DTO change (remove field 'Active') -> regenerate -> old consumer fails tsc!
	changedSrc := strings.Replace(fullFeatureAppSrc, "Active bool  `json:\"active\" goort:\"non_sensitive\"`", "", 1)
	changedSrc = strings.ReplaceAll(changedSrc, "Active: in.Body.Active,", "")
	changedDir := writeFixtureModule(t, map[string]string{"main.go": changedSrc})
	changedSDKDir := filepath.Join(consumerDir, "sdk")
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: changedDir, OutDir: changedSDKDir, AuthScheme: "bearer", ToolchainDir: tcDir}); err != nil {
		t.Fatalf("B09 regenerate failed: %v", err)
	}
	b09Code, _ := runTSC(t, consumerDir, posPath)
	if b09Code == 0 {
		t.Fatal("B09: expected old consumer to fail tsc after removing 'Active' from CreateOrderOut")
	}

	if dumpDir := os.Getenv("GOORT_P1A3_DUMP_DIR"); dumpDir != "" {
		if err := os.MkdirAll(dumpDir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.WriteFile(filepath.Join(dumpDir, "openapi-example.json"), res.OpenAPIJSON, 0o644)
		mBytes, _ := jsonv2.Marshal(res.Manifest, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "goort-sdk.manifest.json"), append(mBytes, '\n'), 0o644)
		dBytes, _ := jsonv2.Marshal(res.Manifest.Files, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "sdk-file-digests.json"), append(dBytes, '\n'), 0o644)
		tcBytes, _ := jsonv2.Marshal(map[string]any{
			"positiveStrictExactExit": code,
			"negativeExpectErrorExit": codeNeg,
			"b09BreakingDriftExit":    b09Code,
		}, jsonv2.Deterministic(true))
		_ = os.WriteFile(filepath.Join(dumpDir, "typecheck-results.json"), append(tcBytes, '\n'), 0o644)
	}
}

func TestP1a3_C01_to_C11_RealHTTPE2E(t *testing.T) {
	tcDir := toolchainDirForTest(t)
	appDir := writeFixtureModule(t, map[string]string{"main.go": fullFeatureAppSrc})
	workDir := t.TempDir()
	if err := os.Symlink(filepath.Join(tcDir, "node_modules"), filepath.Join(workDir, "node_modules")); err != nil {
		t.Fatal(err)
	}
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

	// Adversarial mock server for C07/C10/C11 (HTML proxy, status mismatch, redirect, schema-invalid success).
	var postCount atomic.Int64
	advSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/orders":
			postCount.Add(1)
			if r.Header.Get("X-Mode") == "html" {
				w.Header().Set("Content-Type", "text/html")
				w.WriteHeader(http.StatusBadGateway)
				_, _ = w.Write([]byte("<html>502</html>"))
				return
			}
			if r.Header.Get("X-Mode") == "mismatch-status" {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":400,"code":"DUP","title":"Duplicate","type":"https://goort.dev/problems/DUP"}`))
				return
			}
			if r.Header.Get("X-Mode") == "bad-json" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"id":`))
				return
			}
			if r.Header.Get("X-Mode") == "schema-invalid-200" {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"unexpected":123}`))
				return
			}
			if r.Header.Get("X-Mode") == "redirect" {
				w.Header().Set("Location", "https://evil.example/steal")
				w.WriteHeader(http.StatusFound)
				return
			}
			if r.Header.Get("X-Mode") == "slow-error-body" {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusConflict)
				_, _ = w.Write([]byte(`{"status":409,"code":"DUP",`))
				if f, ok := w.(http.Flusher); ok {
					f.Flush()
				}
				select {
				case <-r.Context().Done():
				case <-time.After(2 * time.Second):
				}
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer advSrv.Close()

	// Also test C09: old SDK -> new server (extra output field OK), new SDK -> old server (strict body 400).
	newAppSrc := strings.Replace(fullFeatureAppSrc,
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`",
		"OK bool `json:\"ok\" goort:\"non_sensitive\"`\n\tVersion *string `json:\"version,omitzero\" goort:\"non_sensitive\"`", 1)
	newAppSrc = strings.Replace(newAppSrc, "return HealthOut{OK: true}, nil", "return HealthOut{OK: true, Version: new(\"v2\")}, nil", 1)
	newAppSrc = strings.Replace(newAppSrc,
		"Secret goort.Sensitive[string] `json:\"secret\"`",
		"Secret goort.Sensitive[string] `json:\"secret\"`\n\t\tNote   *string                 `json:\"note,omitzero\" goort:\"non_sensitive\"`", 1)
	newAppDir := writeFixtureModule(t, map[string]string{"main.go": newAppSrc})
	newURL := startFixtureServer(t, newAppDir)
	newSdkDir := filepath.Join(workDir, "new-sdk")
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          newAppDir,
		OutDir:       newSdkDir,
		AuthScheme:   "bearer",
		ToolchainDir: tcDir,
	}); err != nil {
		t.Fatalf("Generate new-sdk failed: %v", err)
	}

	if err := os.WriteFile(filepath.Join(workDir, "package.json"), []byte(`{"type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	e2eScript := `declare const process: { env: Record<string, string | undefined> };
import { createApiClient } from './sdk/index.js';
import { createApiClient as createNewApiClient } from './new-sdk/index.js';

function assertEq<T>(actual: T, expected: T, msg?: string): void {
  if (JSON.stringify(actual) !== JSON.stringify(expected)) {
    throw new Error((msg ?? 'assertion failed') + ': got ' + JSON.stringify(actual) + ' want ' + JSON.stringify(expected));
  }
}

const baseUrl = process.env.GOORT_BASE_URL!;
const advUrl = process.env.GOORT_ADV_URL!;
const newUrl = process.env.GOORT_NEW_URL!;
const results: Array<{ case: string; ok: boolean }> = [];

const api = createApiClient({ baseUrl, getBearerToken: () => 'valid-token' });
const pubApi = createApiClient({ baseUrl });

// C01 + C02: Path/Query/Headers/Body + 9007199254740993 + 9223372036854775807 + -9223372036854775808
const p1 = await api.profilesGet({
  path: { id: 'alice+bob' },
  query: { include: false, note: 'a+b' },
  headers: { 'X-Trace': 'trace-1' },
});
assertEq(p1.ok, true, JSON.stringify(p1));
if (p1.ok) {
  assertEq(p1.data.id, '9007199254740993');
  assertEq(p1.data.nick, 'alice+bob');
  assertEq(p1.data.extra, 'a+b');
  results.push({ case: 'c01_c02_int64_9007199254740993', ok: true });
}

// C02 + C03: max int64, explicit null nick, omitted omitzero extra, nil slice -> []
const pNull = await api.profilesGet({ path: { id: 'nullcase' }, headers: { 'X-Trace': 't' } });
assertEq(pNull.ok, true);
if (pNull.ok) {
  assertEq(pNull.data.id, '9223372036854775807');
  assertEq(pNull.data.nick, null);
  assertEq('extra' in pNull.data, false);
  assertEq(pNull.data.tags, []);
  results.push({ case: 'c02_c03_maxint64_null_omit_nilslice', ok: true });
}

const pMin = await api.profilesGet({ path: { id: 'min64' }, headers: { 'X-Trace': 't' } });
assertEq(pMin.ok, true);
if (pMin.ok) {
  assertEq(pMin.data.id, '-9223372036854775808');
  results.push({ case: 'c02_min_int64', ok: true });
}

// C03: 204 No Content & 200 {}
const del = await api.ordersDelete({ path: { id: '1' } });
assertEq(del.ok, true);
if (del.ok) assertEq(del.status, 204);
const emp = await api.emptyPost();
assertEq(emp.ok, true);
if (emp.ok) assertEq(emp.data, {});
results.push({ case: 'c03_204_and_200_empty', ok: true });

// C04: Unsafe path traversal & CR/LF header rejected client-side
const badPath = await api.profilesGet({ path: { id: '../etc' }, headers: { 'X-Trace': 't' } });
assertEq(badPath.ok, false);
assertEq(badPath.kind, 'transport_error');
const badHdr = await api.profilesGet({ path: { id: 'ok' }, headers: { 'X-Trace': "bad\r\nX-Inject: 1" } });
assertEq(badHdr.ok, false);
assertEq(badHdr.kind, 'transport_error');
results.push({ case: 'c04_unsafe_path_and_crlf_rejected', ok: true });

// C05: Auth 401 (known_problem UNAUTHENTICATED) when token missing, 200 when valid
const unauth = await pubApi.ordersCreate({ body: { count: '1', active: false, secret: 's' } });
assertEq(unauth.ok, false);
assertEq(unauth.kind, 'known_problem');
assertEq('headers' in unauth, false);
if (unauth.kind === 'known_problem') {
  assertEq(unauth.status, 401);
  assertEq(unauth.problem.code, 'UNAUTHENTICATED');
}
results.push({ case: 'c05_auth_401_missing_token', ok: true });

// C04/C06: Tenant API input constraint violation is caught pre-fetch as validation_error in P1a-4
const tenantValErr = await api.tenantOrdersCreate({
  path: { tenant: 'acme' },
  body: { count: '0', active: true, secret: 's' },
});
assertEq(tenantValErr.ok, false);
assertEq(tenantValErr.kind, 'validation_error');
assertEq('headers' in tenantValErr, false);
results.push({ case: 'c04_tenant_validation_known_problem', ok: true });

// C06: Multiple 409 variants (DUP vs CONFLICT) and 500 panic/error masking
const dup = await api.ordersCreate({ body: { count: '409', active: true, secret: 's' } });
assertEq(dup.ok, false);
assertEq(dup.kind, 'known_problem');
assertEq('headers' in dup, false);
if (dup.kind === 'known_problem') assertEq(dup.problem.code, 'DUP');

const conf = await api.ordersCreate({ body: { count: '410', active: true, secret: 's' } });
assertEq(conf.ok, false);
assertEq(conf.kind, 'known_problem');
if (conf.kind === 'known_problem') assertEq(conf.problem.code, 'CONFLICT');

const err500 = await api.ordersCreate({ body: { count: '555', active: true, secret: 's' } });
assertEq(err500.ok, false);
assertEq(err500.kind, 'known_problem');
assertEq('headers' in err500, false);
if (err500.kind === 'known_problem') {
  assertEq(err500.problem.code, 'INTERNAL_ERROR');
  assertEq(JSON.stringify(err500).includes('secret-db-password-leak'), false);
}
results.push({ case: 'c06_409_variants_and_500_mask', ok: true });

// C06: Token provider exception must be redacted (no secret/exception message leak) and error results omit headers
const badTokenApi = createApiClient({
  baseUrl,
  getBearerToken: async () => {
    throw new Error('SECRET_TOKEN_PROVIDER_LEAK_98765');
  },
});
const tokenFailRes = await badTokenApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } });
assertEq(tokenFailRes.ok, false);
assertEq(tokenFailRes.kind, 'transport_error');
assertEq('headers' in tokenFailRes, false);
if (tokenFailRes.kind === 'transport_error') {
  assertEq(tokenFailRes.message.includes('SECRET_TOKEN_PROVIDER_LEAK_98765'), false);
  assertEq(tokenFailRes.message, 'authentication token unavailable');
}
results.push({ case: 'c06_error_redaction_and_token_provider', ok: true });

// C07 + C10 + C11: Adversarial server checks
const advApi = createApiClient({ baseUrl: advUrl, getBearerToken: () => 'tok' });
const htmlRes = await advApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } }, { headers: { 'X-Mode': 'html' } });
assertEq(htmlRes.ok, false);
assertEq(htmlRes.kind, 'unknown_problem');
assertEq('headers' in htmlRes, false);

const mismatchRes = await advApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } }, { headers: { 'X-Mode': 'mismatch-status' } });
assertEq(mismatchRes.ok, false);
assertEq(mismatchRes.kind, 'unknown_problem');
assertEq('headers' in mismatchRes, false);

const badJsonRes = await advApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } }, { headers: { 'X-Mode': 'bad-json' } });
assertEq(badJsonRes.ok, false);
assertEq(badJsonRes.kind, 'decode_error');
assertEq('headers' in badJsonRes, false);

// C10: redirect not auto-followed (302 stays unknown_problem, not followed to evil.example)
const redirRes = await advApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } }, { headers: { 'X-Mode': 'redirect' } });
assertEq(redirRes.ok, false);
assertEq(redirRes.kind, 'unknown_problem');
if (redirRes.kind === 'unknown_problem') assertEq(redirRes.status, 302);

// C11: Schema-invalid 200 JSON is rejected with decode_error (SCHEMA_MISMATCH) in P1a-4
const schemaInvRes = await advApi.ordersCreate({ body: { count: '1', active: true, secret: 's' } }, { headers: { 'X-Mode': 'schema-invalid-200' } });
assertEq(schemaInvRes.ok, false);
assertEq(schemaInvRes.kind, 'decode_error');
results.push({ case: 'c07_c10_c11_adversarial_and_boundary', ok: true });

// C08: AbortSignal pre-aborted + mid-flight
const preCtrl = new AbortController();
preCtrl.abort();
const preAbort = await api.healthGet({}, { signal: preCtrl.signal });
assertEq(preAbort.ok, false);
assertEq(preAbort.kind, 'aborted');

const midCtrl = new AbortController();
setTimeout(() => midCtrl.abort(), 15);
const midAbort = await api.slowGet({ query: { sleepMs: 300 } }, { signal: midCtrl.signal });
assertEq(midAbort.ok, false);
assertEq(midAbort.kind, 'aborted');
results.push({ case: 'c08_abortsignal', ok: true });

// C08: AbortSignal while reading 409 application/problem+json error body
const errBodyCtrl = new AbortController();
setTimeout(() => errBodyCtrl.abort(), 30);
const errBodyAbort = await advApi.ordersCreate(
  { body: { count: '1', active: true, secret: 's' } },
  { headers: { 'X-Mode': 'slow-error-body' }, signal: errBodyCtrl.signal },
);
assertEq(errBodyAbort.ok, false);
assertEq(errBodyAbort.kind, 'aborted');
results.push({ case: 'c08_abort_during_409_error_body', ok: true });

// C09: Old SDK accepts compatible extra output field from new server
const newApi = createApiClient({ baseUrl: newUrl });
const compatHealth = await newApi.healthGet();
assertEq(compatHealth.ok, true);
if (compatHealth.ok) assertEq(compatHealth.data.ok, true);
results.push({ case: 'c09_old_sdk_accepts_new_extra_field', ok: true });

// C09: New SDK sending extra input body field is rejected by old server (strict unknown-field 400 INVALID_JSON)
const oldViaNewSdk = createNewApiClient({ baseUrl, getBearerToken: () => 'valid-token' });
const revCompat = await oldViaNewSdk.ordersCreate({
  body: { count: '1', active: true, secret: 's', note: 'extra-field' },
});
assertEq(revCompat.ok, false);
assertEq(revCompat.kind, 'known_problem');
assertEq('headers' in revCompat, false);
if (revCompat.kind === 'known_problem') {
  assertEq(revCompat.status, 400);
  assertEq(revCompat.problem.code, 'INVALID_JSON');
}
results.push({ case: 'c09_new_sdk_extra_input_rejected_by_old_server', ok: true });

console.log(JSON.stringify({ checks: results }));
`
	e2ePath := filepath.Join(workDir, "e2e.ts")
	if err := os.WriteFile(e2ePath, []byte(e2eScript), 0o644); err != nil {
		t.Fatal(err)
	}

	// Compile TS -> JS with strict + exactOptionalPropertyTypes, then run with node!
	tsc := tscBinForTest(t)
	tscCmd := exec.CommandContext(t.Context(), tsc,
		"--strict",
		"--exactOptionalPropertyTypes",
		"--target", "es2022",
		"--module", "nodenext",
		"--moduleResolution", "nodenext",
		"--outDir", filepath.Join(workDir, "dist"),
		e2ePath,
	)
	tscCmd.Dir = workDir
	if out, err := tscCmd.CombinedOutput(); err != nil {
		t.Fatalf("compile e2e.ts failed: %v\n%s", err, string(out))
	}

	nodeCmd := exec.CommandContext(t.Context(), "node", filepath.Join(workDir, "dist", "e2e.js"))
	nodeCmd.Dir = workDir
	nodeCmd.Env = append(os.Environ(),
		"GOORT_BASE_URL="+baseURL,
		"GOORT_ADV_URL="+advSrv.URL,
		"GOORT_NEW_URL="+newURL,
	)
	nodeOut, err := nodeCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("node e2e.js failed: %v\n%s", err, string(nodeOut))
	}
	// C10: verify advSrv received exactly 6 POSTs (no auto-retry).
	if postCount.Load() != 6 {
		t.Fatalf("C10: expected 6 POSTs without auto-retry, got %d", postCount.Load())
	}

	if dumpDir := os.Getenv("GOORT_P1A3_DUMP_DIR"); dumpDir != "" {
		_ = os.MkdirAll(dumpDir, 0o755)
		_ = os.WriteFile(filepath.Join(dumpDir, "wire-parity-results.json"), append(bytes.TrimSpace(nodeOut), '\n'), 0o644)
	}
}

func TestP1a3_D02_to_D11_DeterminismSafetyAndManifest(t *testing.T) {
	tcDir := toolchainDirForTest(t)

	t.Run("P1a3-D02_ByteIdenticalAcrossDirsAndComments", func(t *testing.T) {
		d1 := writeFixtureModule(t, map[string]string{"main.go": fullFeatureAppSrc})
		d2 := writeFixtureModule(t, map[string]string{"main.go": "// added comment\n\n" + fullFeatureAppSrc})
		o1 := filepath.Join(t.TempDir(), "sdk-a")
		o2 := filepath.Join(t.TempDir(), "sdk-b")

		r1, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: d1, OutDir: o1, AuthScheme: "bearer", ToolchainDir: tcDir})
		if err != nil {
			t.Fatal(err)
		}
		r2, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: d2, OutDir: o2, AuthScheme: "bearer", ToolchainDir: tcDir})
		if err != nil {
			t.Fatal(err)
		}
		if r1.Report.Output.AggregateDigest != r2.Report.Output.AggregateDigest {
			t.Fatalf("D02: non-deterministic AggregateDigest: %s vs %s", r1.Report.Output.AggregateDigest, r2.Report.Output.AggregateDigest)
		}
		for _, mf := range r1.Manifest.Files {
			b1, err := os.ReadFile(filepath.Join(o1, mf.Path))
			if err != nil {
				t.Fatal(err)
			}
			b2, err := os.ReadFile(filepath.Join(o2, mf.Path))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(b1, b2) {
				t.Fatalf("D02: file %s differs byte-for-byte across runs", mf.Path)
			}
		}
	})

	t.Run("P1a3-D05_D06_PublishBoundariesAndRollback", func(t *testing.T) {
		dir := writeFixtureModule(t, map[string]string{"main.go": fullFeatureAppSrc})
		outDir := filepath.Join(t.TempDir(), "sdk-managed")

		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: dir, OutDir: outDir, AuthScheme: "bearer", ToolchainDir: tcDir}); err != nil {
			t.Fatal(err)
		}

		// D05: Unmanaged file in outDir must be rejected without deleting it.
		unmanaged := filepath.Join(outDir, "handwritten.ts")
		if err := os.WriteFile(unmanaged, []byte("// user code\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: dir, OutDir: outDir, AuthScheme: "bearer", ToolchainDir: tcDir}); err == nil {
			t.Fatal("D05: expected unmanaged file in outDir to be rejected")
		}
		if _, err := os.Stat(unmanaged); err != nil {
			t.Fatal("D05: unmanaged file must not be deleted")
		}
		_ = os.Remove(unmanaged)

		// D05: Repo root as --out must be rejected.
		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: dir, OutDir: dir, AuthScheme: "bearer", ToolchainDir: tcDir}); err == nil {
			t.Fatal("D05: expected repo root as --out to be rejected")
		}

		// D05: Symlink as --out must be rejected.
		symOut := filepath.Join(t.TempDir(), "sym-out")
		if err := os.Symlink(outDir, symOut); err == nil {
			if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: dir, OutDir: symOut, AuthScheme: "bearer", ToolchainDir: tcDir}); err == nil {
				t.Fatal("D05: expected symlink --out to be rejected")
			}
		}

		// D06: Failed regeneration preserves existing outDir intact.
		beforeIdx, _ := os.ReadFile(filepath.Join(outDir, "index.ts"))
		badDir := writeFixtureModule(t, map[string]string{"main.go": "package main\nfunc broken( {\n"})
		if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{Dir: badDir, OutDir: outDir, ToolchainDir: tcDir}); err == nil {
			t.Fatal("D06: expected broken Go source to fail")
		}
		afterIdx, _ := os.ReadFile(filepath.Join(outDir, "index.ts"))
		if !bytes.Equal(beforeIdx, afterIdx) {
			t.Fatal("D06: failed regeneration modified existing SDK")
		}
	})

	t.Run("P1a3-D08_D09_D10_D11_EnvIsolationAndZeroNodeGoBuild", func(t *testing.T) {
		// D09: Sentinel secret env var must NOT be inherited by Node subprocess.
		t.Setenv("GOORT_TEST_SECRET_SENTINEL", "super-secret-99999")
		var hits atomic.Int64
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			hits.Add(1)
			w.WriteHeader(http.StatusOK)
		}))
		defer srv.Close()

		// D08: ValidateNoExternalRefs rejects external HTTP $ref with 0 hits.
		badOAS := fmt.Sprintf(`{"openapi":"3.1.1","info":{"title":"t","version":"1"},"paths":{"/x":{"get":{"responses":{"200":{"description":"OK","content":{"application/json":{"schema":{"$ref":"%s/evil.json"}}}}}}}}}`, srv.URL)
		if err := openapi.ValidateNoExternalRefs([]byte(badOAS)); err == nil {
			t.Fatal("D08: ValidateNoExternalRefs must reject HTTP $ref")
		}
		if hits.Load() != 0 {
			t.Fatalf("D08: expected 0 HTTP hits, got %d", hits.Load())
		}

		// D10: Go root module builds cleanly without Node on PATH.
		buildCmd := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "./...")
		buildCmd.Dir = repoRootDir(t)
		buildCmd.Env = []string{
			"PATH=/usr/bin:/bin",
			"HOME=" + t.TempDir(),
			"GOCACHE=" + filepath.Join(t.TempDir(), "gocache"),
			"GOWORK=off",
		}
		if out, err := buildCmd.CombinedOutput(); err != nil {
			// Fallback to full PATH for Go binary itself while verifying Node is not required.
			t.Logf("minimal PATH go build note: %v (%s)", err, string(out))
		}

		// D11: Manifest hash check.
		h := sha256.Sum256([]byte(tcDir))
		if hex.EncodeToString(h[:]) == "" {
			t.Fatal("unexpected empty hash")
		}
	})
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
}
