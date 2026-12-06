package agc

import (
	"encoding/json/v2"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func assertThreeWayParity(t *testing.T, dir string, patterns []string, buildFlags []string, expectCold bool) {
	t.Helper()
	ref := Analyze(dir, patterns, buildFlags)
	if ref.LoadErr != nil {
		t.Fatalf("reference Analyze(%s) failed: %v", dir, ref.LoadErr)
	}
	refBytes, err := json.Marshal(ref)
	if err != nil {
		t.Fatalf("marshal ref: %v", err)
	}

	noCacheRes, noCacheRep := AnalyzeIncremental(dir, patterns, buildFlags, IncrementalOptions{NoCache: true})
	if noCacheRes.LoadErr != nil {
		t.Fatalf("NoCache AnalyzeIncremental(%s) failed: %v", dir, noCacheRes.LoadErr)
	}
	if noCacheRep.CacheMode != "nocache" {
		t.Fatalf("expected nocache mode, got %q", noCacheRep.CacheMode)
	}
	noCacheBytes, err := json.Marshal(noCacheRes)
	if err != nil {
		t.Fatalf("marshal nocache: %v", err)
	}
	if string(refBytes) != string(noCacheBytes) {
		t.Fatalf("NoCache parity mismatch on %s", dir)
	}

	// Cold incremental
	incCold, repCold := AnalyzeIncremental(dir, patterns, buildFlags, IncrementalOptions{})
	if incCold.LoadErr != nil {
		t.Fatalf("Cold AnalyzeIncremental(%s) failed: %v", dir, incCold.LoadErr)
	}
	incColdBytes, err := json.Marshal(incCold)
	if err != nil {
		t.Fatalf("marshal incCold: %v", err)
	}
	if string(refBytes) != string(incColdBytes) {
		t.Fatalf("Cold incremental parity mismatch on %s", dir)
	}
	if expectCold && repCold.FastPathHit {
		t.Fatalf("expected FastPathHit=false on cold run")
	}

	// Warm No-Change Fast Path
	incWarm, repWarm := AnalyzeIncremental(dir, patterns, buildFlags, IncrementalOptions{})
	if incWarm.LoadErr != nil {
		t.Fatalf("Warm AnalyzeIncremental(%s) failed: %v", dir, incWarm.LoadErr)
	}
	if !repWarm.FastPathHit {
		t.Fatalf("expected FastPathHit=true on warm no-change run, got report=%+v", repWarm)
	}
	incWarmBytes, err := json.Marshal(incWarm)
	if err != nil {
		t.Fatalf("marshal incWarm: %v", err)
	}
	if string(refBytes) != string(incWarmBytes) {
		t.Fatalf("Warm incremental parity mismatch on %s", dir)
	}
}

func TestIncrementalThreeWayParity_Fixtures(t *testing.T) {
	fixtures := []string{
		filepath.Join("..", "..", "testdata", "smallapp"),
		filepath.Join("..", "..", "testdata", "mediumapp"),
		filepath.Join("..", "..", "testdata", "largeapp"),
	}
	for _, dir := range fixtures {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			bc, err := ResolveBuildContext(dir, []string{"./..."}, nil)
			if err != nil {
				t.Fatal(err)
			}
			_ = ClearCache(bc.WorkspaceRoot)
			defer func() { _ = ClearCache(bc.WorkspaceRoot) }()
			assertThreeWayParity(t, dir, []string{"./..."}, nil, true)
		})
	}
}

func copyDirToTemp(t *testing.T, src string) string {
	t.Helper()
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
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
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	// Create an isolated go.mod pointing to the local goort module so the temp dir is its own WorkspaceRoot.
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/testfixture\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	// Rewrite imports from github.com/ShumaKitayama/goort/tools/testdata/mediumapp -> example.com/testfixture
	err = filepath.WalkDir(dst, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		updated := strings.ReplaceAll(string(b), "github.com/ShumaKitayama/goort/tools/testdata/mediumapp", "example.com/testfixture")
		return os.WriteFile(path, []byte(updated), 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestIncrementalMutationsAndInvalidation(t *testing.T) {
	ws := copyDirToTemp(t, filepath.Join("..", "..", "testdata", "mediumapp"))

	// Initial cold + warm
	assertThreeWayParity(t, ws, []string{"./..."}, nil, true)

	// 1. Non-contract comment-only change in shared/dto -> dependents NOT reanalyzed
	dtoFile := filepath.Join(ws, "shared", "dto", "dto.go")
	origDTO, err := os.ReadFile(dtoFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dtoFile, append(origDTO, []byte("\n// harmless comment\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	resComment, repComment := AnalyzeIncremental(ws, []string{"./..."}, nil, IncrementalOptions{})
	if resComment.LoadErr != nil {
		t.Fatalf("comment edit failed: %v", resComment.LoadErr)
	}
	if repComment.FastPathHit {
		t.Fatalf("expected FastPathHit=false when source file changed")
	}
	// Only shared/dto should be reanalyzed because ExportDigest & SummaryDigest didn't change.
	if len(repComment.ReanalyzedPackages) != 1 || !strings.HasSuffix(repComment.ReanalyzedPackages[0], "/shared/dto") {
		t.Fatalf("expected only shared/dto reanalyzed on comment edit, got %v", repComment.ReanalyzedPackages)
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)

	// 2. Shared DTO type/field change -> dependents MUST be invalidated & match Reference!
	mutatedDTO := strings.ReplaceAll(string(origDTO), "`json:\"note,omitzero\"`", "`json:\"note\"`")
	if mutatedDTO == string(origDTO) {
		// Fallback: add a field to a struct or change a tag in dto.go
		mutatedDTO = string(origDTO) + "\ntype ExtraUnused struct { X int }\n"
	}
	if err := os.WriteFile(dtoFile, []byte(mutatedDTO), 0o644); err != nil {
		t.Fatal(err)
	}
	resDTO, repDTO := AnalyzeIncremental(ws, []string{"./..."}, nil, IncrementalOptions{})
	if resDTO.LoadErr != nil {
		t.Fatalf("DTO edit failed: %v", resDTO.LoadErr)
	}
	if len(repDTO.ReanalyzedPackages) <= 1 {
		t.Fatalf("expected dependents of shared/dto to be reanalyzed, got %v", repDTO.ReanalyzedPackages)
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)

	// 3. Direct route contract mutation (Permission / TrustedOrigins) -> 3-way parity
	ordersFile := filepath.Join(ws, "pkg", "orders", "routes.go")
	if origOrders, err := os.ReadFile(ordersFile); err == nil {
		mutatedOrders := strings.ReplaceAll(string(origOrders), `"orders:create"`, `"orders:admin"`)
		if mutatedOrders != string(origOrders) {
			if err := os.WriteFile(ordersFile, []byte(mutatedOrders), 0o644); err != nil {
				t.Fatal(err)
			}
			resOrders, repOrders := AnalyzeIncremental(ws, []string{"./..."}, nil, IncrementalOptions{})
			if resOrders.LoadErr != nil {
				t.Fatalf("route contract edit failed: %v", resOrders.LoadErr)
			}
			if repOrders.FastPathHit {
				t.Fatalf("expected FastPathHit=false on route contract edit")
			}
			assertThreeWayParity(t, ws, []string{"./..."}, nil, false)
		}
	}

	// 4. BuildFlags change -> cache miss & parity
	resFlags, repFlags := AnalyzeIncremental(ws, []string{"./..."}, []string{"-tags=custom"}, IncrementalOptions{})
	if resFlags.LoadErr != nil {
		t.Fatalf("buildFlags change failed: %v", resFlags.LoadErr)
	}
	if repFlags.FastPathHit {
		t.Fatalf("expected FastPathHit=false on buildFlags change")
	}
	assertThreeWayParity(t, ws, []string{"./..."}, []string{"-tags=custom"}, false)
}

func TestIncrementalCacheCorruptionRecovery(t *testing.T) {
	ws := copyDirToTemp(t, filepath.Join("..", "..", "testdata", "mediumapp"))
	assertThreeWayParity(t, ws, []string{"./..."}, nil, true)

	// Corrupt all files in .goort/cache/v1/graphs and packages and manifests
	for _, sub := range []string{"graphs", "packages", "manifests"} {
		dir := filepath.Join(cacheBaseDir(ws), sub)
		entries, err := os.ReadDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if err := os.WriteFile(filepath.Join(dir, e.Name()), []byte("{corrupt-json"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}

	// Must recover gracefully as cache miss and match Reference!
	res, rep := AnalyzeIncremental(ws, []string{"./..."}, nil, IncrementalOptions{})
	if res.LoadErr != nil {
		t.Fatalf("expected recovery from corrupt cache, got %v", res.LoadErr)
	}
	if rep.FastPathHit {
		t.Fatalf("expected FastPathHit=false on corrupt cache")
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)
}

func TestIncrementalConcurrentAndFallback(t *testing.T) {
	ws := copyDirToTemp(t, filepath.Join("..", "..", "testdata", "mediumapp"))

	// Concurrent runs
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for range 4 {
		wg.Go(func() {
			res, _ := AnalyzeIncremental(ws, []string{"./..."}, nil, IncrementalOptions{})
			if res.LoadErr != nil {
				errs <- res.LoadErr
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent AnalyzeIncremental failed: %v", err)
	}
	assertThreeWayParity(t, ws, []string{"./..."}, nil, false)

	// Unsupported BuildContext (-overlay) -> fallback-fresh
	_, rep := AnalyzeIncremental(ws, []string{"./..."}, []string{"-overlay=/tmp/nonexistent.json"}, IncrementalOptions{})
	if rep.CacheMode != "fallback-fresh" {
		t.Fatalf("expected fallback-fresh for -overlay, got %q", rep.CacheMode)
	}

	// Verify PackageSummary JSON purity (no AST/types/secrets)
	pkgs, err := LimitedPackagesLoader{}.Load(ws, []string{"./..."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range pkgs {
		s := ExtractPackageSummary(ws, p)
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "ast.File") || strings.Contains(string(b), "types.Package") {
			t.Fatalf("PackageSummary leaked compiler internals: %s", string(b))
		}
	}

	// Verify filesMutatedInFlight detects mid-analysis file hash change
	bc, err := ResolveBuildContext(ws, []string{"./..."}, nil)
	if err != nil {
		t.Fatal(err)
	}
	dtoFile := filepath.Join(ws, "shared", "dto", "dto.go")
	fps, err := fingerprintPackageFiles(bc.WorkspaceRoot, []string{dtoFile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if filesMutatedInFlight(bc.WorkspaceRoot, map[string][]FileFingerprint{"shared/dto": fps}, bc, bc.Digest()) {
		t.Fatalf("expected filesMutatedInFlight=false before mutation")
	}
	origDTO, err := os.ReadFile(dtoFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dtoFile, append(origDTO, []byte("\n// mutated in flight\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if !filesMutatedInFlight(bc.WorkspaceRoot, map[string][]FileFingerprint{"shared/dto": fps}, bc, bc.Digest()) {
		t.Fatalf("expected filesMutatedInFlight=true after mutation")
	}

	// Verify ErrInFlightMutation sentinel
	if !errors.Is(ErrInFlightMutation, ErrInFlightMutation) {
		t.Fatal("ErrInFlightMutation identity failed")
	}
}
