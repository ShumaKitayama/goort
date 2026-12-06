package ratchet

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

func copyMediumFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "mediumapp")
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
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b = []byte(strings.ReplaceAll(string(b), "github.com/ShumaKitayama/goort/tools/testdata/mediumapp", "example.com/ratchettest"))
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	goMod := "module example.com/ratchettest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestThreeWayReconciliationAndTamperDetection(t *testing.T) {
	ws := copyMediumFixture(t)
	baseDir := filepath.Join(t.TempDir(), "baseline-contracts")
	candDir := filepath.Join(ws, ".goort", "contracts")

	// Write initial baseline + candidate snapshots
	res := agc.Analyze(ws, []string{"./..."}, nil)
	set, err := contracts.BuildSnapshotSet(res)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := contracts.WriteSnapshotDir(baseDir, set); err != nil {
		t.Fatal(err)
	}
	if _, err := contracts.WriteSnapshotDir(candDir, set); err != nil {
		t.Fatal(err)
	}

	// 1. Clean 3-way reconciliation -> VALID + PASS, TrustTier 0, authenticity unverified
	rat, _, code := EvaluateLocalRatchet(t.Context(), ReconcileRequest{
		Dir:          ws,
		BaseDir:      baseDir,
		CandidateDir: candDir,
	})
	if code != 0 || rat.Validity != "VALID" || rat.Decision != policy.DecisionPass {
		t.Fatalf("expected code=0 VALID PASS, got code=%d rat=%+v", code, rat)
	}
	if rat.TrustTier != 0 || rat.Reconciliation.BaselineAuthenticityVerified || rat.Reconciliation.VerifierIndependenceVerified {
		t.Fatalf("TrustTier 0 must mark authenticity/independence unverified: %+v", rat.Reconciliation)
	}

	// 2. Self-consistent tampered Candidate Snapshot (valid SHA-256, but differs from Go source) -> INVALID
	tampered := set.Apps[0]
	conc99 := 99
	tampered.Contract.GlobalConcurrency = &conc99
	tampered.ContractDigest, _ = contracts.ComputeContractDigest(tampered.Contract)
	b, _ := contracts.FormatSnapshotFile(tampered)
	if err := os.WriteFile(filepath.Join(candDir, tampered.EntrypointID, "_app.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}

	ratTamper, _, codeTamper := EvaluateLocalRatchet(t.Context(), ReconcileRequest{
		Dir:          ws,
		BaseDir:      baseDir,
		CandidateDir: candDir,
	})
	if codeTamper != 1 || ratTamper.Validity != "INVALID" || ratTamper.Decision != policy.DecisionInvalid {
		t.Fatalf("expected INVALID on tampered candidate snapshot, got code=%d rat=%+v", codeTamper, ratTamper)
	}

	// Restore candidate snapshot, test explicit Bootstrap -> REVIEW (never auto-PASS)
	if _, err := contracts.WriteSnapshotDir(candDir, set); err != nil {
		t.Fatal(err)
	}
	ratBoot, _, codeBoot := EvaluateLocalRatchet(t.Context(), ReconcileRequest{
		Dir:          ws,
		CandidateDir: candDir,
		Bootstrap:    true,
	})
	if codeBoot != 1 || ratBoot.Validity != "VALID" || ratBoot.Decision != policy.DecisionReview || !ratBoot.Bootstrap {
		t.Fatalf("expected explicit bootstrap REVIEW Exit 1, got code=%d rat=%+v", codeBoot, ratBoot)
	}

	// §3.6: Bootstrap MUST be refused when baseline contracts already exist
	ratBootRefused, _, codeBootRefused := EvaluateLocalRatchet(t.Context(), ReconcileRequest{
		Dir:          ws,
		BaseDir:      baseDir,
		CandidateDir: candDir,
		Bootstrap:    true,
	})
	if codeBootRefused != 1 || ratBootRefused.Decision != policy.DecisionInvalid {
		t.Fatalf("expected bootstrap refusal when baseline exists, got code=%d rat=%+v", codeBootRefused, ratBootRefused)
	}

	// §3.5: Build Context digest changes when BuildFlags change
	ratOtherBC, _, _ := EvaluateLocalRatchet(t.Context(), ReconcileRequest{
		Dir:          ws,
		BaseDir:      baseDir,
		CandidateDir: candDir,
		BuildFlags:   []string{"-tags=custom_audit"},
	})
	if ratOtherBC.Digests.BuildContextDigest == "" || ratOtherBC.Digests.BuildContextDigest == rat.Digests.BuildContextDigest {
		t.Fatalf("expected BuildContextDigest to change with BuildFlags: base=%q other=%q", rat.Digests.BuildContextDigest, ratOtherBC.Digests.BuildContextDigest)
	}
}
