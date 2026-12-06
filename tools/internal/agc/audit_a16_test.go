package agc_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func copySmallFixtureA16(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "smallapp")
	dst := t.TempDir()
	if err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b = []byte(strings.ReplaceAll(string(b), "github.com/ShumaKitayama/goort/tools/testdata/smallapp", "example.com/a16test"))
		return os.WriteFile(target, b, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	goMod := "module example.com/a16test\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestAuditA16_IncrementalDetectsNewlyAddedSubpackage(t *testing.T) {
	ws := copySmallFixtureA16(t)

	// 1. Initial incremental AGC -> 1 App
	res1, rep1 := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if res1.LoadErr != nil || res1.ExitCode() != 0 {
		t.Fatalf("initial incremental failed: loadErr=%v exit=%d", res1.LoadErr, res1.ExitCode())
	}
	if len(res1.Contract.Entrypoints) != 1 {
		t.Fatalf("expected 1 entrypoint initially, got %d (%s)", len(res1.Contract.Entrypoints), rep1.LoaderName)
	}

	// 2. Add a brand-new subpackage containing a second Health App
	subPkg := filepath.Join(ws, "subhealth")
	if err := os.MkdirAll(subPkg, 0o755); err != nil {
		t.Fatal(err)
	}
	subSrc := `package subhealth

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
	return g.New(g.Options{AppID: "sub-health-api"},
		g.PublicGet(g.PublicSpec{ID: "subhealth.get", Path: "/subhealth", Status: http.StatusOK}, Health),
	)
}
`
	if err := os.WriteFile(filepath.Join(subPkg, "app.go"), []byte(subSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	// 3. Incremental AGC on the same "./..." MUST discover the new package and project 2 Apps (matching Fresh)!
	incRes, incRep := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
	if incRes.LoadErr != nil || incRes.ExitCode() != 0 {
		t.Fatalf("incremental after new pkg failed: loadErr=%v exit=%d", incRes.LoadErr, incRes.ExitCode())
	}
	freshRes := agc.Analyze(ws, []string{"./..."}, nil)
	if freshRes.LoadErr != nil || freshRes.ExitCode() != 0 {
		t.Fatalf("fresh after new pkg failed: loadErr=%v exit=%d", freshRes.LoadErr, freshRes.ExitCode())
	}
	if len(freshRes.Contract.Entrypoints) != 2 {
		t.Fatalf("expected fresh to project 2 entrypoints, got %d", len(freshRes.Contract.Entrypoints))
	}
	if len(incRes.Contract.Entrypoints) != len(freshRes.Contract.Entrypoints) {
		t.Fatalf("A16: incremental missed newly added subpackage (loader=%s fastPath=%v incEntrypoints=%d freshEntrypoints=%d)",
			incRep.LoaderName, incRep.FastPathHit, len(incRes.Contract.Entrypoints), len(freshRes.Contract.Entrypoints))
	}
}
