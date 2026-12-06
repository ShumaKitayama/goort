package agc

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCacheSafety_CapSuppressionAndSymlinkProtection(t *testing.T) {
	ws := copyDirToTemp(t, filepath.Join("..", "..", "testdata", "mediumapp"))

	// 1. First run with tiny MaxCacheBytes (1 byte) -> cache doesn't exist yet so first write succeeds,
	// second run after edit sees OverLimit=true and suppresses write without deleting existing cache.
	res1, rep1 := AnalyzeIncrementalContext(t.Context(), ws, []string{"./..."}, nil, IncrementalOptions{MaxCacheBytes: 1024 * 1024})
	if res1.LoadErr != nil {
		t.Fatalf("initial run failed: %v", res1.LoadErr)
	}
	if rep1.CacheWriteSuppressed {
		t.Fatalf("unexpected write suppression on initial run")
	}

	// Now set MaxCacheBytes=1 (already > 1 byte on disk) and edit a file
	ordersFile := filepath.Join(ws, "pkg", "orders", "routes.go")
	orig, err := os.ReadFile(ordersFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ordersFile, append(orig, []byte("\n// cap test\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, rep2 := AnalyzeIncrementalContext(t.Context(), ws, []string{"./..."}, nil, IncrementalOptions{MaxCacheBytes: 1})
	if res2.LoadErr != nil {
		t.Fatalf("over-limit run failed: %v", res2.LoadErr)
	}
	if !rep2.CacheWriteSuppressed || rep2.CacheWarning == "" {
		t.Fatalf("expected CacheWriteSuppressed=true and CacheWarning, got %+v", rep2)
	}

	// 2. Symlink protection: replace .goort/cache with symlink to external dir containing sentinel file
	externalDir := t.TempDir()
	sentinel := filepath.Join(externalDir, "sentinel.txt")
	if err := os.WriteFile(sentinel, []byte("keep-me"), 0o644); err != nil {
		t.Fatal(err)
	}
	symWs := t.TempDir()
	if err := os.MkdirAll(filepath.Join(symWs, ".goort"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(externalDir, filepath.Join(symWs, ".goort", "cache")); err != nil {
		t.Fatal(err)
	}
	if err := ClearCache(symWs); err == nil {
		t.Fatalf("expected ClearCache to reject symlinked .goort/cache")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("external sentinel file was affected: %v", err)
	}

	// 3. Relative / empty path rejection
	if err := ClearCache(""); err == nil {
		t.Fatalf("expected ClearCache to reject empty path")
	}
	if err := ClearCache("relative/path"); err == nil {
		t.Fatalf("expected ClearCache to reject relative path")
	}
}

func TestCacheSafety_AddDeleteFile_LocalReplace_Vendor_GOENV_Cancel(t *testing.T) {
	ws := copyDirToTemp(t, filepath.Join("..", "..", "testdata", "mediumapp"))
	assertThreeWayParity(t, ws, []string{"./..."}, nil, true)

	// 1. Add a new Go file with a new orphan route -> must detect and match Reference
	extraFile := filepath.Join(ws, "pkg", "orders", "extra_orphan.go")
	extraSrc := `package orders

import (
	"context"
	"net/http"

	"github.com/ShumaKitayama/goort"
)

func ExtraOrphan() goort.Route {
	return goort.PublicGet(goort.PublicSpec{ID: "orders.extra", Path: "/api/orders/extra", Status: http.StatusOK},
		func(context.Context, goort.NoInput) (struct{ OK bool ` + "`json:\"ok\"`" + ` }, error) {
			return struct{ OK bool ` + "`json:\"ok\"`" + ` }{OK: true}, nil
		})
}
`
	if err := os.WriteFile(extraFile, []byte(extraSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)

	// Delete the added file -> must detect and match Reference
	if err := os.Remove(extraFile); err != nil {
		t.Fatal(err)
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)

	// 2. GOENV change -> BuildContext.Digest() changes
	bc1, err := ResolveBuildContext(ws, []string{"./..."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	envFile := filepath.Join(t.TempDir(), "go.env")
	if err := os.WriteFile(envFile, []byte("CGO_ENABLED=0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOENV", envFile)
	bc2, err := ResolveBuildContext(ws, []string{"./..."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if bc1.Digest() == bc2.Digest() {
		t.Fatalf("expected BuildContext.Digest() to change when GOENV changes")
	}

	// 3. vendor/ directory -> fallback-fresh
	if err := os.MkdirAll(filepath.Join(ws, "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, repVendor := AnalyzeIncrementalContext(t.Context(), ws, []string{"./..."}, nil, IncrementalOptions{})
	if repVendor.CacheMode != "fallback-fresh" {
		t.Fatalf("expected fallback-fresh when vendor/ exists, got %q", repVendor.CacheMode)
	}
	_ = os.RemoveAll(filepath.Join(ws, "vendor"))

	// 4. Context cancellation -> must return LoadErr and not report success
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	resCancel, _ := AnalyzeIncrementalContext(cancelCtx, ws, []string{"./..."}, nil, IncrementalOptions{})
	if resCancel.LoadErr == nil {
		t.Fatalf("expected LoadErr on cancelled context")
	}

	// 5. Local replace hash detects change
	localDep := t.TempDir()
	if err := os.WriteFile(filepath.Join(localDep, "go.mod"), []byte("module example.com/localdep\n\ngo 1.27.4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDep, "dep.go"), []byte("package localdep\nconst V = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	repMod := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(repMod, []byte("module example.com/root\n\ngo 1.27.4\n\nreplace example.com/localdep => "+localDep+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h1, untracked1 := hashLocalReplaces(repMod, "")
	if untracked1 || h1 == "" {
		t.Fatalf("expected tracked local replace hash, got h=%q untracked=%v", h1, untracked1)
	}
	if err := os.WriteFile(filepath.Join(localDep, "dep.go"), []byte("package localdep\nconst V = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	h2, _ := hashLocalReplaces(repMod, "")
	if h1 == h2 {
		t.Fatalf("expected local replace hash to change when target file changes")
	}
	if !strings.Contains(repVendor.InvalidationReasons["_buildContext"], "vendor") {
		t.Fatalf("expected vendor reason in fallback-fresh report")
	}
}
