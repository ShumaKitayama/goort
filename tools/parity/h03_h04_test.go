package parity_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/parity"
)

func writeParityFixture(t *testing.T, src string) string {
	t.Helper()
	ws := t.TempDir()
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/h03h04\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "app.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestH03_EffectiveSREResolverParity(t *testing.T) {
	// 1. Explicit 0 equals omitted defaults in shared resolver and Runtime
	rDefault, err := schema.ResolveEffectiveLimits(schema.SREOptions{}, "", "GET")
	if err != nil {
		t.Fatal(err)
	}
	if rDefault.MaxGlobalConcurrency != 48 || rDefault.MaxProfileConcurrency != 32 || rDefault.MaxBodyBytes != 0 || rDefault.DeadlineMs != 5000 {
		t.Fatalf("unexpected default GET resolved limits: %+v", rDefault)
	}

	// 2. MaxConcurrency overrides both Read and Write, and GET forces MaxBodyBytes == 0 even when MaxBodyBytes > 0
	rWrite, err := schema.ResolveEffectiveLimits(schema.SREOptions{
		MaxConcurrency:      7,
		MaxReadConcurrency:  99,
		MaxWriteConcurrency: 88,
		MaxBodyBytes:        4096,
		Deadline:            2 * time.Second,
	}, "", "POST")
	if err != nil {
		t.Fatal(err)
	}
	if rWrite.MaxProfileConcurrency != 7 || rWrite.MaxBodyBytes != 4096 || rWrite.DeadlineMs != 2000 {
		t.Fatalf("unexpected POST resolved limits: %+v", rWrite)
	}
	rGet, err := schema.ResolveEffectiveLimits(schema.SREOptions{
		MaxConcurrency: 7,
		MaxBodyBytes:   4096,
	}, "", "GET")
	if err != nil {
		t.Fatal(err)
	}
	if rGet.MaxProfileConcurrency != 7 || rGet.MaxBodyBytes != 0 {
		t.Fatalf("GET must enforce MaxBodyBytes=0 even when Options.MaxBodyBytes=4096, got %+v", rGet)
	}

	// 3. Static negative SRE limit in Go source emits AGC ERROR diagnostic (matching goort.New)
	negWS := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "neg-api", MaxGlobalConcurrency: -1},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
	negRes := agc.Analyze(negWS, []string{"./..."}, nil)
	if negRes.LoadErr != nil || negRes.ExitCode() == 0 {
		t.Fatalf("expected AGC ERROR on negative MaxGlobalConcurrency, got loadErr=%v exit=%d", negRes.LoadErr, negRes.ExitCode())
	}

	// 4. Explicit zero + MaxBodyBytes on GET in AGC matches Runtime
	zeroWS := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "zero-api", MaxGlobalConcurrency: 0, MaxBodyBytes: 2048},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
	zeroRes := agc.Analyze(zeroWS, []string{"./..."}, nil)
	if zeroRes.LoadErr != nil || zeroRes.ExitCode() != 0 {
		t.Fatalf("zeroWS Analyze failed: loadErr=%v exit=%d diags=%+v", zeroRes.LoadErr, zeroRes.ExitCode(), zeroRes.Graph.Diagnostics)
	}
	if len(zeroRes.Contract.Entrypoints) != 1 || zeroRes.Contract.Entrypoints[0].GlobalConcurrency == nil || *zeroRes.Contract.Entrypoints[0].GlobalConcurrency != 48 {
		t.Fatalf("expected explicit 0 GlobalConcurrency to resolve to 48 in AGC, got %+v", zeroRes.Contract.Entrypoints)
	}
	if len(zeroRes.Contract.Operations) != 1 || *zeroRes.Contract.Operations[0].Reliability.EffectiveLimits.MaxBodyBytes != 0 {
		t.Fatalf("expected GET MaxBodyBytes=0 in AGC even when Options.MaxBodyBytes=2048, got %+v", zeroRes.Contract.Operations)
	}
}

func TestH04_DynamicTrustedOriginsNeverMatches(t *testing.T) {
	dynWS := writeParityFixture(t, `package h03h04
import (
	"context"
	"net/http"
	g "github.com/ShumaKitayama/goort"
)
type Out struct { OK string `+"`json:\"ok\" goort:\"non_sensitive\"`"+` }
func Ping(context.Context, g.NoInput) (Out, error) { return Out{OK: "ok"}, nil }
func dynamicOrigins() []string { return []string{"https://dyn.example.test"} }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "dyn-api", TrustedOrigins: dynamicOrigins()},
		g.PublicGet(g.PublicSpec{ID: "ping.get", Path: "/ping", Status: http.StatusOK}, Ping),
	)
}
`)
	res := agc.Analyze(dynWS, []string{"./..."}, nil)
	if res.LoadErr != nil {
		t.Fatal(res.LoadErr)
	}
	if len(res.Contract.Entrypoints) != 1 {
		t.Fatalf("expected 1 entrypoint, got %d", len(res.Contract.Entrypoints))
	}
	ep := res.Contract.Entrypoints[0]
	if ep.CSRFContract.TrustedOriginsState != "UNKNOWN" || ep.CSRFContract.TrustedOrigins != nil {
		t.Fatalf("expected UNKNOWN state and nil TrustedOrigins for dynamic origins, got state=%q origins=%v", ep.CSRFContract.TrustedOriginsState, ep.CSRFContract.TrustedOrigins)
	}
	if res.ExitCode() != 0 {
		t.Fatalf("expected Exit 0 (permitted static UNKNOWN), got %d", res.ExitCode())
	}

	b, err := schema.CanonicalJSON(res.Contract)
	if err != nil {
		t.Fatal(err)
	}
	// Compare against a runtime RegistrySnapshot with empty TrustedOrigins -> MUST be UNKNOWN, never MATCH!
	rep, err := parity.CompareContractJSON(b, "dyn-api", goort.RegistrySnapshot{
		AppID:             "dyn-api",
		GlobalConcurrency: 48,
		CSRF:              goort.RegistryCSRFContract{Mechanism: "net_http_cross_origin_protection"},
		Operations: []goort.RegistryOperation{{
			ID: "ping.get", Method: "GET", RoutePattern: "/ping", SuccessStatus: 200,
			Access:  goort.RegistryAccess{Level: "public"},
			Profile: "InteractiveRead",
			EffectiveLimits: goort.RegistryLimits{
				DeadlineMs: 5000, MaxBodyBytes: 0, MaxResponseBytes: 4 * 1024 * 1024,
				MaxProfileConcurrency: 32, MaxGlobalConcurrency: 48,
			},
			InputSchemaJSON:  []byte(`{}`),
			OutputSchemaJSON: []byte(`[{"name":"ok","source":"output","inputRequired":false,"inputNullable":false,"presenceDistinguishable":false,"outputNullable":false,"outputOmission":"never","wireFormat":"string","constraints":{},"privacy":"non_sensitive"}]`),
			ErrorSpecs:       []goort.ErrorSpec{},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Status == parity.StatusMatch {
		t.Fatalf("dynamic TrustedOrigins MUST NEVER return StatusMatch, got %+v", rep)
	}
	if rep.Status != parity.StatusUnknown {
		t.Fatalf("expected StatusUnknown for dynamic TrustedOrigins, got %s (diffs=%+v)", rep.Status, rep.Diffs)
	}
}
