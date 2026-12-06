package agc_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func TestAuditA16_IncrementalDetectsNodeModulesPackageAddAndDelete(t *testing.T) {
	ws := copySmallFixtureA16(t)

	// 1. Initial incremental AGC -> 1 App
	res1, rep1 := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if res1.LoadErr != nil || res1.ExitCode() != 0 {
		t.Fatalf("initial incremental failed: loadErr=%v exit=%d", res1.LoadErr, res1.ExitCode())
	}
	if len(res1.Contract.Entrypoints) != 1 {
		t.Fatalf("expected 1 entrypoint initially, got %d (%s)", len(res1.Contract.Entrypoints), rep1.LoaderName)
	}

	// 2. Add a valid Go package under node_modules/health (no nested go.mod, so `go list ./...` includes it).
	nmPkg := filepath.Join(ws, "node_modules", "health")
	if err := os.MkdirAll(nmPkg, 0o755); err != nil {
		t.Fatal(err)
	}
	nmSrc := `package health

import (
	"context"
	"net/http"

	g "github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	OK string ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func Health(context.Context, g.NoInput) (HealthOut, error) {
	return HealthOut{OK: "ok"}, nil
}

func NewHealthApp() (*g.App, error) {
	return g.New(g.Options{AppID: "nm-health-api"},
		g.PublicGet(g.PublicSpec{ID: "nmhealth.get", Path: "/nmhealth", Status: http.StatusOK}, Health),
	)
}
`
	if err := os.WriteFile(filepath.Join(nmPkg, "app.go"), []byte(nmSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Incremental AGC must detect the new package under node_modules/ and match Fresh (2 entrypoints).
	res2, rep2 := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if res2.LoadErr != nil || res2.ExitCode() != 0 {
		t.Fatalf("incremental after node_modules add failed: loadErr=%v exit=%d", res2.LoadErr, res2.ExitCode())
	}
	fresh2 := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	if fresh2.Analysis.LoadErr != nil || len(fresh2.Analysis.Contract.Entrypoints) != 2 {
		t.Fatalf("expected fresh AGC to find 2 entrypoints, got %d (err=%v)", len(fresh2.Analysis.Contract.Entrypoints), fresh2.Analysis.LoadErr)
	}
	if len(res2.Contract.Entrypoints) != 2 {
		t.Fatalf("A16: incremental AGC missed node_modules/health package: got %d entrypoints, want 2 (loader=%s)",
			len(res2.Contract.Entrypoints), rep2.LoaderName)
	}

	// 4. Delete node_modules/health and verify incremental AGC drops back to 1 entrypoint.
	if err := os.RemoveAll(filepath.Join(ws, "node_modules")); err != nil {
		t.Fatal(err)
	}
	res3, rep3 := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if res3.LoadErr != nil || res3.ExitCode() != 0 {
		t.Fatalf("incremental after node_modules delete failed: loadErr=%v exit=%d", res3.LoadErr, res3.ExitCode())
	}
	if len(res3.Contract.Entrypoints) != 1 {
		t.Fatalf("A16: incremental AGC did not reflect node_modules/health deletion: got %d entrypoints, want 1 (loader=%s)",
			len(res3.Contract.Entrypoints), rep3.LoaderName)
	}
}

func TestAuditA16_NestedGoModUnderNodeModulesIsBoundary(t *testing.T) {
	ws := copySmallFixtureA16(t)

	res1, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if len(res1.Contract.Entrypoints) != 1 {
		t.Fatalf("expected 1 entrypoint initially, got %d", len(res1.Contract.Entrypoints))
	}

	// Add a separate Go module inside node_modules/submod (has its own go.mod -> excluded from root `./...`).
	subMod := filepath.Join(ws, "node_modules", "submod")
	if err := os.MkdirAll(subMod, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subMod, "go.mod"), []byte("module example.com/submod\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subMod, "lib.go"), []byte("package submod\n\nfunc Hello() string { return \"hi\" }\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	fresh := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	inc, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if len(fresh.Analysis.Contract.Entrypoints) != len(inc.Contract.Entrypoints) {
		t.Fatalf("nested go.mod boundary mismatch: fresh=%d inc=%d",
			len(fresh.Analysis.Contract.Entrypoints), len(inc.Contract.Entrypoints))
	}
}
