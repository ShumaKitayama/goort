package verify_test

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
	"github.com/ShumaKitayama/goort/tools/internal/verify"
)

func copyMediumFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "mediumapp")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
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
		b = []byte(strings.ReplaceAll(string(b), "github.com/ShumaKitayama/goort/tools/testdata/mediumapp", "example.com/verifytest"))
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/verifytest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	// Add a minimal passing test so go test -json ./... executes >0 tests (F03).
	testFile := `package billing_test

import "testing"

func TestBillingSmoke(t *testing.T) {}
`
	if err := os.WriteFile(filepath.Join(dst, "pkg", "billing", "smoke_test.go"), []byte(testFile), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func writeSnapshotsForDir(t *testing.T, ws string, dir string) contracts.SnapshotSet {
	t.Helper()
	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatalf("agc check failed: %v", chk.Analysis.LoadErr)
	}
	set, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		t.Fatalf("build snapshot set: %v", err)
	}
	if _, err := contracts.WriteSnapshotDir(dir, set); err != nil {
		t.Fatalf("write snapshot dir: %v", err)
	}
	return set
}

func findStage(t *testing.T, rep verify.VerificationReport, id string) verify.StageResult {
	t.Helper()
	for _, r := range rep.StageResults {
		if r.StageID == id {
			return r
		}
	}
	t.Fatalf("stage %s not found in report", id)
	return verify.StageResult{}
}

type fakeCmdRunner struct {
	fn func(ctx context.Context, spec verify.CommandSpec) (verify.CommandResult, error)
}

func (f fakeCmdRunner) Run(ctx context.Context, spec verify.CommandSpec) (verify.CommandResult, error) {
	return f.fn(ctx, spec)
}

func TestP1b1_GroupA_PlanAndModes(t *testing.T) {
	ws := copyMediumFixture(t)

	// A01: Fast mode normal execution
	repFast, code := verify.Run(t.Context(), verify.Request{
		Dir:  ws,
		Mode: verify.ModeFast,
	})
	if code != 0 || repFast.OverallStatus != "PASS" {
		t.Fatalf("A01 fast expected PASS(0), got %s(%d) err=%s", repFast.OverallStatus, code, repFast.Error)
	}
	if repFast.VerificationMode != verify.ModeFast {
		t.Fatalf("A01 mode=%s", repFast.VerificationMode)
	}

	// A02: Full mode normal execution (with snapshots written)
	snapDir := filepath.Join(ws, ".goort", "contracts")
	writeSnapshotsForDir(t, ws, snapDir)
	repFull, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
	})
	if code != 0 || repFull.OverallStatus != "PASS" {
		t.Fatalf("A02 full expected PASS(0), got %s(%d) err=%s", repFull.OverallStatus, code, repFull.Error)
	}
	if findStage(t, repFull, verify.StageGoBuildVetTest).Status != verify.StatusPASS {
		t.Fatalf("A02 expected go_build_vet_test PASS")
	}

	// A03: Missing mode & unsupported --require-stage in Fast mode rejected with exit code 2
	repMissing, code := verify.Run(t.Context(), verify.Request{Dir: ws})
	if code != 2 || repMissing.OverallStatus != "ERROR" {
		t.Fatalf("A03 expected ERROR(2) for missing mode, got %s(%d)", repMissing.OverallStatus, code)
	}
	repFastReq, code := verify.Run(t.Context(), verify.Request{
		Dir:           ws,
		Mode:          verify.ModeFast,
		RequireStages: []string{verify.StageRealHTTPE2E},
	})
	if code != 2 || repFastReq.OverallStatus != "ERROR" {
		t.Fatalf("A03 expected ERROR(2) for unsupported required stage in Fast mode, got %s(%d)", repFastReq.OverallStatus, code)
	}

	// Build-tags parity regression: tagged failing test must fail `goort verify --full --tags=failtag`
	taggedTest := "//go:build failtag\n\npackage billing_test\n\nimport \"testing\"\n\nfunc TestFailTag(t *testing.T) { t.Fatal(\"failtag triggered\") }\n"
	if err := os.WriteFile(filepath.Join(ws, "pkg", "billing", "failtag_test.go"), []byte(taggedTest), 0o644); err != nil {
		t.Fatal(err)
	}
	repTagFail, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		BuildFlags:   []string{"-tags=failtag"},
	})
	if code != 1 || findStage(t, repTagFail, verify.StageGoBuildVetTest).Status != verify.StatusFAIL {
		t.Fatalf("expected go_build_vet_test FAIL(1) with -tags=failtag, got %s(%d)", repTagFail.OverallStatus, code)
	}
	_ = os.Remove(filepath.Join(ws, "pkg", "billing", "failtag_test.go"))

	// A04: Deterministic plan construction & digest
	p1, err := verify.BuildPlan(verify.Request{Dir: ws, Mode: verify.ModeFull, BaseContractsDir: snapDir})
	if err != nil {
		t.Fatalf("A04 BuildPlan 1: %v", err)
	}
	p2, err := verify.BuildPlan(verify.Request{Dir: ws, Mode: verify.ModeFull, BaseContractsDir: snapDir})
	if err != nil {
		t.Fatalf("A04 BuildPlan 2: %v", err)
	}
	if p1.PlanDigest == "" || p1.PlanDigest != p2.PlanDigest {
		t.Fatalf("A04 non-deterministic plan digest: %s vs %s", p1.PlanDigest, p2.PlanDigest)
	}

	// A05: Reject unknown stageId, duplicate stageId, cyclic dependency, mandatory exclusion
	if _, err := verify.ValidatePlan(verify.ModeFast, []verify.StageSpec{
		{StageID: "unknown_stage", Required: true, Applicable: true, Dependencies: []string{}},
	}, nil); err == nil {
		t.Fatal("A05 expected unknown stageId error")
	}
	if _, err := verify.ValidatePlan(verify.ModeFast, []verify.StageSpec{
		{StageID: verify.StageAGCIncremental, Required: true, Applicable: true, Dependencies: []string{}},
		{StageID: verify.StageAGCIncremental, Required: true, Applicable: true, Dependencies: []string{}},
	}, nil); err == nil {
		t.Fatal("A05 expected duplicate stageId error")
	}
	if _, err := verify.ValidatePlan(verify.ModeFast, []verify.StageSpec{
		{StageID: verify.StageAGCIncremental, Required: true, Applicable: true, Dependencies: []string{verify.StageStaticDiagnostics}},
		{StageID: verify.StageStaticDiagnostics, Required: true, Applicable: true, Dependencies: []string{verify.StageAGCIncremental}},
		{StageID: verify.StageImpactAnalysis, Required: true, Applicable: true, Dependencies: []string{}},
	}, []string{verify.StageAGCIncremental, verify.StageStaticDiagnostics, verify.StageImpactAnalysis}); err == nil {
		t.Fatal("A05 expected cyclic dependency error")
	}
	if _, err := verify.BuildPlan(verify.Request{
		Dir:           ws,
		Mode:          verify.ModeFull,
		ExcludeStages: []string{verify.StageGoBuildVetTest},
	}); err == nil {
		t.Fatal("A05 expected mandatory stage exclusion error")
	}
}

func TestP1b1_GroupB_SemanticsAndRatchet(t *testing.T) {
	ws := copyMediumFixture(t)
	snapDir := filepath.Join(ws, ".goort", "contracts")
	writeSnapshotsForDir(t, ws, snapDir)

	// B01 + B04: Required stages PASS, unconfigured optional stages are NOT_APPLICABLE (not PASS, not UNKNOWN)
	rep, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
	})
	if code != 0 || rep.OverallStatus != "PASS" {
		t.Fatalf("B01 expected PASS(0), got %s(%d) err=%s", rep.OverallStatus, code, rep.Error)
	}
	if st := findStage(t, rep, verify.StageRealHTTPE2E).Status; st != verify.StatusNOTAPPLICABLE {
		t.Fatalf("B04 expected NOT_APPLICABLE for unconfigured optional stage, got %s", st)
	}

	// B03: Explicitly required unconfigured stage becomes NOT_RUN and fails overall PASS
	repNotRun, code := verify.Run(t.Context(), verify.Request{
		Dir:           ws,
		Mode:          verify.ModeFull,
		ContractsDir:  snapDir,
		RequireStages: []string{verify.StageRealHTTPE2E},
	})
	if code == 0 || repNotRun.OverallStatus == "PASS" {
		t.Fatalf("B03 expected failure when required stage is NOT_RUN, got %s(%d)", repNotRun.OverallStatus, code)
	}
	if st := findStage(t, repNotRun, verify.StageRealHTTPE2E).Status; st != verify.StatusNOTRUN {
		t.Fatalf("B03 expected NOT_RUN, got %s", st)
	}

	// B02 + B08: Required stage failure fails overall & blocks dependent stages
	repFail, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: filepath.Join(ws, ".goort", "missing-contracts"),
	})
	if code != 1 || repFail.OverallStatus != "FAIL" {
		t.Fatalf("B02 expected FAIL(1) on missing snapshot, got %s(%d)", repFail.OverallStatus, code)
	}
	// If contract_ratchet is requested with failing snapshot_check, contract_ratchet must be BLOCKED (B08)
	repBlocked, code := verify.Run(t.Context(), verify.Request{
		Dir:              ws,
		Mode:             verify.ModeFull,
		ContractsDir:     filepath.Join(ws, ".goort", "missing-contracts"),
		BaseContractsDir: snapDir,
	})
	if code == 0 {
		t.Fatalf("B08 expected non-zero exit")
	}
	if st := findStage(t, repBlocked, verify.StageContractRatchet).Status; st != verify.StatusBLOCKED {
		t.Fatalf("B08 expected contract_ratchet BLOCKED when dependency snapshot_check fails, got %s", st)
	}

	// B05: Ratchet REVIEW preserved (bootstrap -> REVIEW, exit 1)
	repReview, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		Bootstrap:    true,
	})
	if code != 1 || repReview.OverallStatus != "REVIEW" || repReview.RatchetDecision.Decision != policy.DecisionReview {
		t.Fatalf("B05 expected REVIEW(1), got %s(%d) ratchet=%s", repReview.OverallStatus, code, repReview.RatchetDecision.Decision)
	}

	// B06: Ratchet BLOCK preserved (remove an operation in cmd/apps/apps.go vs baseline)
	baseSnap := filepath.Join(t.TempDir(), "base-contracts")
	writeSnapshotsForDir(t, ws, baseSnap)
	appsFile := filepath.Join(ws, "cmd", "apps", "apps.go")
	origApps, err := os.ReadFile(appsFile)
	if err != nil {
		t.Fatal(err)
	}
	modified := strings.Replace(string(origApps), "\t\thealth.LiveRoute(),\n", "", 1)
	if modified == string(origApps) {
		t.Fatalf("could not find expected route in %s", appsFile)
	}
	if err := os.WriteFile(appsFile, []byte(modified), 0o644); err != nil {
		t.Fatal(err)
	}
	writeSnapshotsForDir(t, ws, snapDir)
	repBlock, code := verify.Run(t.Context(), verify.Request{
		Dir:              ws,
		Mode:             verify.ModeFull,
		ContractsDir:     snapDir,
		BaseContractsDir: baseSnap,
	})
	if code != 1 || repBlock.OverallStatus != "BLOCK" || repBlock.RatchetDecision.Decision != policy.DecisionBlock {
		t.Fatalf("B06 expected BLOCK(1), got %s(%d) ratchet=%s err=%s", repBlock.OverallStatus, code, repBlock.RatchetDecision.Decision, repBlock.Error)
	}

	// B07: Ratchet INVALID preserved (corrupted baseline snapshot)
	badBase := t.TempDir()
	if err := os.WriteFile(filepath.Join(badBase, "broken.json"), []byte(`{invalid`), 0o644); err != nil {
		t.Fatal(err)
	}
	repInvalid, code := verify.Run(t.Context(), verify.Request{
		Dir:              ws,
		Mode:             verify.ModeFull,
		ContractsDir:     snapDir,
		BaseContractsDir: badBase,
	})
	if code != 1 || repInvalid.OverallStatus != "INVALID" || repInvalid.RatchetDecision.Decision != policy.DecisionInvalid {
		t.Fatalf("B07 expected INVALID(1), got %s(%d) ratchet=%s", repInvalid.OverallStatus, code, repInvalid.RatchetDecision.Decision)
	}
}

func TestP1b1_GroupC_ContractAndGeneration(t *testing.T) {
	ws := copyMediumFixture(t)

	// C01: Fast uses incremental AGC cache (second run hits cache)
	_, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast})
	if code != 0 {
		t.Fatalf("C01 warm-up failed: %d", code)
	}
	repFast2, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast})
	if code != 0 || repFast2.Execution.AGCReport == nil || repFast2.Execution.AGCReport.CacheMode == "disabled" {
		t.Fatalf("C01 expected incremental cache mode, got %+v", repFast2.Execution.AGCReport)
	}

	// C02: Full uses Fresh AGC (cache disabled)
	snapDir := filepath.Join(ws, ".goort", "contracts")
	writeSnapshotsForDir(t, ws, snapDir)
	repFull, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFull, ContractsDir: snapDir})
	if code != 0 || repFull.Execution.AGCReport == nil || repFull.Execution.AGCReport.CacheMode != "nocache" {
		t.Fatalf("C02 expected fresh cache_mode=nocache, got %+v", repFull.Execution.AGCReport)
	}

	// C03: Snapshot drift detection
	if err := os.WriteFile(filepath.Join(snapDir, "extra.json"), []byte(`{"drift":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	repSnapDrift, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFull, ContractsDir: snapDir})
	if code != 1 || findStage(t, repSnapDrift, verify.StageSnapshotCheck).Status != verify.StatusFAIL {
		t.Fatalf("C03 expected snapshot_check FAIL, got %s(%d)", repSnapDrift.OverallStatus, code)
	}
	_ = os.Remove(filepath.Join(snapDir, "extra.json"))

	// C04: OpenAPI drift detection
	oaPath := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(oaPath, []byte(`{"openapi":"3.1.1","drifted":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	repOADrift, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		Entrypoint:   "public-api",
		OpenAPIPath:  oaPath,
	})
	if code != 1 || findStage(t, repOADrift, verify.StageOpenAPIDrift).Status != verify.StatusFAIL {
		t.Fatalf("C04 expected openapi_drift FAIL, got %s(%d)", repOADrift.OverallStatus, code)
	}

	// C05: SDK drift detection (using existing pinned toolchain if present)
	sdkDir := filepath.Join(t.TempDir(), "sdk")
	if err := os.MkdirAll(sdkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkDir, "goort-sdk.manifest.json"), []byte(`{"drifted":true}`), 0o644); err != nil {
		t.Fatal(err)
	}
	repSDKDrift, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		Entrypoint:   "public-api",
		SDKDir:       sdkDir,
	})
	if code != 1 || findStage(t, repSDKDrift, verify.StageSDKDrift).Status != verify.StatusFAIL {
		t.Fatalf("C05 expected sdk_drift FAIL, got %s(%d)", repSDKDrift.OverallStatus, code)
	}

	// C06: Affected operations on contract/package change
	baseSnap := filepath.Join(t.TempDir(), "base")
	writeSnapshotsForDir(t, ws, baseSnap)
	appsFile := filepath.Join(ws, "cmd", "apps", "apps.go")
	orig, err := os.ReadFile(appsFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appsFile, []byte(strings.Replace(string(orig), "\t\thealth.LiveRoute(),\n", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	repImpact, _ := verify.Run(t.Context(), verify.Request{
		Dir:              ws,
		Mode:             verify.ModeFast,
		BaseContractsDir: baseSnap,
	})
	if len(repImpact.AffectedOperations) == 0 {
		t.Fatalf("C06 expected affectedOperations to be populated on contract change")
	}

	// C07: Violation in public-api (empty Permission on TenantSpec) cannot be hidden by --entrypoint=admin-api filter
	_ = os.WriteFile(appsFile, orig, 0o644)
	billingRoutes := filepath.Join(ws, "pkg", "billing", "routes.go")
	origBilling, err := os.ReadFile(billingRoutes)
	if err != nil {
		t.Fatal(err)
	}
	badBilling := strings.Replace(string(origBilling), `Permission: "billing:read"`, `Permission: ""`, 1)
	if badBilling == string(origBilling) {
		t.Fatalf("C07 could not clear Permission in %s", billingRoutes)
	}
	if err := os.WriteFile(billingRoutes, []byte(badBilling), 0o644); err != nil {
		t.Fatal(err)
	}
	repC07, code := verify.Run(t.Context(), verify.Request{
		Dir:        ws,
		Mode:       verify.ModeFast,
		Entrypoint: "admin-api",
	})
	if code == 0 || len(repC07.Diagnostics) == 0 {
		t.Fatalf("C07 expected violation in public-api to fail even when --entrypoint=admin-api, got %s(%d) diags=%d",
			repC07.OverallStatus, code, len(repC07.Diagnostics))
	}
	_ = os.WriteFile(billingRoutes, origBilling, 0o644)

	// C08: Mid-verification source mutation detection
	repMut, code := verify.Run(t.Context(), verify.Request{
		Dir:  ws,
		Mode: verify.ModeFast,
		AfterPreDigest: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "mutated.txt"), []byte("changed"), 0o644)
		},
	})
	if code != 1 || repMut.OverallStatus != "INVALID" || !repMut.SourceIdentity.SourceMutated {
		t.Fatalf("C08 expected INVALID(1) with SourceMutated=true, got %s(%d) mutated=%v", repMut.OverallStatus, code, repMut.SourceIdentity.SourceMutated)
	}
}

func TestP1b1_GroupD_SafetyAndTrust(t *testing.T) {
	ws := copyMediumFixture(t)
	snapDir := filepath.Join(ws, ".goort", "contracts")
	writeSnapshotsForDir(t, ws, snapDir)

	// D01: TrustTier is strictly 0 even on Full PASS
	rep, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFull, ContractsDir: snapDir})
	if code != 0 || rep.TrustTier != 0 {
		t.Fatalf("D01 expected TrustTier=0, got %d", rep.TrustTier)
	}

	// D02: External command timeout
	shBin, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("sh not found")
	}
	_, runErr := (verify.ExecCommandRunner{}).Run(t.Context(), verify.CommandSpec{
		Bin:     shBin,
		Args:    []string{"-c", "sleep 2"},
		Timeout: 50 * time.Millisecond,
	})
	if runErr == nil || !strings.Contains(runErr.Error(), "timed out") {
		t.Fatalf("D02 expected timeout error, got %v", runErr)
	}

	// D03: Cancellation propagation
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	repCancel, code := verify.Run(cancelCtx, verify.Request{Dir: ws, Mode: verify.ModeFast})
	if code != 130 || repCancel.OverallStatus != "CANCELLED" {
		t.Fatalf("D03 expected CANCELLED(130), got %s(%d)", repCancel.OverallStatus, code)
	}

	// D04: External command non-zero exit handling
	repExtFail, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		IndependentTestCmd: &verify.ExternalCommandConfig{
			Bin:      shBin,
			Args:     []string{"-c", "exit 7"},
			Approved: true,
		},
		CmdRunner: fakeCmdRunner{fn: func(ctx context.Context, spec verify.CommandSpec) (verify.CommandResult, error) {
			if strings.HasSuffix(spec.Bin, "sh") {
				return verify.CommandResult{ExitCode: 7, Stderr: []byte("boom")}, nil
			}
			return verify.ExecCommandRunner{}.Run(ctx, spec)
		}},
	})
	if code != 1 || findStage(t, repExtFail, verify.StageIndependentTests).Status != verify.StatusFAIL {
		t.Fatalf("D04 expected independent_tests FAIL, got %s(%d)", repExtFail.OverallStatus, code)
	}

	// D05: stdout/stderr bounded cap
	cmdRes, err := (verify.ExecCommandRunner{}).Run(t.Context(), verify.CommandSpec{
		Bin:            shBin,
		Args:           []string{"-c", "head -c 4096 /dev/zero | tr '\\0' 'a'"},
		MaxOutputBytes: 128,
		Timeout:        5 * time.Second,
	})
	if err != nil || !cmdRes.Truncated || len(cmdRes.Stdout) != 128 {
		t.Fatalf("D05 expected Truncated=true and len=128, got truncated=%v len=%d err=%v", cmdRes.Truncated, len(cmdRes.Stdout), err)
	}

	// D06: Secret redaction in diagnostics/errors
	redacted := verify.RedactSecrets("Authorization: Bearer super_secret_token_123 GITHUB_TOKEN=ghp_abc123456789")
	if strings.Contains(redacted, "super_secret_token_123") || strings.Contains(redacted, "ghp_abc123456789") {
		t.Fatalf("D06 secret leaked: %s", redacted)
	}

	// D07: Unapproved external tool rejected
	repUnapproved, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		IndependentTestCmd: &verify.ExternalCommandConfig{
			Bin:      shBin,
			Args:     []string{"-c", "echo ok"},
			Approved: false,
		},
	})
	if code != 1 || findStage(t, repUnapproved, verify.StageIndependentTests).Status != verify.StatusERROR {
		t.Fatalf("D07 expected ERROR for unapproved tool, got %s(%d)", repUnapproved.OverallStatus, code)
	}

	// D07 (Issue #21): Pre-spawn SHA-256 verification for sdkgen, installed node_modules, and tsc compiler body
	pinnedDir := os.Getenv("GOORT_SDKGEN_DIR")
	if pinnedDir == "" {
		pinnedDir = "/tmp/goort-p1a4-tools"
	}
	if nmDigest, err := sdkgen.ComputeNodeModulesTreeSHA256(pinnedDir); err != nil || nmDigest != sdkgen.PinnedNodeModulesTreeSHA256 {
		t.Fatalf("D07 expected approved node_modules tree digest %s, got %s err=%v", sdkgen.PinnedNodeModulesTreeSHA256, nmDigest, err)
	}
	if tscPath, err := sdkgen.VerifyPinnedTSC(pinnedDir); err != nil || tscPath == "" {
		t.Fatalf("D07 expected approved pinned tsc to pass VerifyPinnedTSC: %v", err)
	}

	copyToolchainTree := func(dst string) {
		t.Helper()
		err := filepath.WalkDir(pinnedDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(pinnedDir, path)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			slash := filepath.ToSlash(rel)
			if d.IsDir() {
				if slash == "node_modules/.bin" {
					return fs.SkipDir
				}
				return os.MkdirAll(filepath.Join(dst, rel), 0o755)
			}
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(dst, rel), b, info.Mode().Perm())
		})
		if err != nil {
			t.Fatalf("copyToolchainTree: %v", err)
		}
	}

	spawnMarker := filepath.Join(t.TempDir(), "node_spawned.txt")
	stubNode := filepath.Join(t.TempDir(), "stub-node")
	if err := os.WriteFile(stubNode, []byte("#!/bin/sh\necho spawned > "+spawnMarker+"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	// 1) Tampered generate.mjs must be rejected BEFORE spawning node
	tamperedSDKDir := t.TempDir()
	copyToolchainTree(tamperedSDKDir)
	if err := os.WriteFile(filepath.Join(tamperedSDKDir, "generate.mjs"), []byte("console.error('TAMPERED');\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (sdkgen.NodeRunner{ToolchainDir: tamperedSDKDir, NodeBin: stubNode}).Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "sha256 mismatch") {
		t.Fatalf("D07 expected sha256 mismatch from NodeRunner.Probe on tampered generate.mjs, got %v", err)
	}
	if _, err := os.Stat(spawnMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("D07 stub node was spawned despite tampered generate.mjs")
	}

	// 2) Tampered installed dependency inside node_modules must be rejected BEFORE spawning node
	tamperedDepDir := t.TempDir()
	copyToolchainTree(tamperedDepDir)
	valibotIndex := filepath.Join(tamperedDepDir, "node_modules", "valibot", "dist", "index.cjs")
	origValibot, err := os.ReadFile(valibotIndex)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(valibotIndex, append(origValibot, []byte("\n// tampered dep\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (sdkgen.NodeRunner{ToolchainDir: tamperedDepDir, NodeBin: stubNode}).Probe(t.Context()); err == nil || !strings.Contains(err.Error(), "node_modules tree sha256 mismatch") {
		t.Fatalf("D07 expected node_modules tree sha256 mismatch on tampered valibot dep, got %v", err)
	}
	if _, err := os.Stat(spawnMarker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("D07 stub node was spawned despite tampered node_modules dependency")
	}

	// 3) Tampered TypeScript compiler body (lib/_tsc.js) while bin/tsc and lib/tsc.js remain intact
	// must be rejected BEFORE spawning tsc process
	tamperedTSCDir := t.TempDir()
	copyToolchainTree(tamperedTSCDir)
	tscBodyPath := filepath.Join(tamperedTSCDir, "node_modules", "typescript", "lib", "_tsc.js")
	origTSCBody, err := os.ReadFile(tscBodyPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(tscBodyPath, append(origTSCBody, []byte("\n// tampered _tsc.js\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := sdkgen.VerifyPinnedTSC(tamperedTSCDir); err == nil || !strings.Contains(err.Error(), "node_modules tree sha256 mismatch") {
		t.Fatalf("D07 expected node_modules tree sha256 mismatch from VerifyPinnedTSC on tampered _tsc.js, got %v", err)
	}
	// Verify verify.Run refuses to invoke tsc when _tsc.js is tampered (0 tsc invocations)
	realSDKOut := filepath.Join(t.TempDir(), "sdk")
	if _, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:          ws,
		Entrypoint:   "public-api",
		APIVersion:   "0.1.0",
		AuthScheme:   "bearer",
		OutDir:       realSDKOut,
		ToolchainDir: pinnedDir,
	}); err != nil {
		t.Fatalf("D07 generate real SDK: %v", err)
	}
	tscInvocations := 0
	repTamperedTSC, code := verify.Run(t.Context(), verify.Request{
		Dir:          ws,
		Mode:         verify.ModeFull,
		ContractsDir: snapDir,
		Entrypoint:   "public-api",
		AuthScheme:   "bearer",
		SDKDir:       realSDKOut,
		ToolchainDir: tamperedTSCDir,
		CmdRunner: fakeCmdRunner{fn: func(ctx context.Context, spec verify.CommandSpec) (verify.CommandResult, error) {
			for _, a := range spec.Args {
				if strings.Contains(a, "tsc") {
					tscInvocations++
				}
			}
			return verify.ExecCommandRunner{}.Run(ctx, spec)
		}},
	})
	if code != 1 || findStage(t, repTamperedTSC, verify.StageSDKDrift).Status != verify.StatusFAIL ||
		findStage(t, repTamperedTSC, verify.StageTypeScriptTypecheck).Status != verify.StatusBLOCKED {
		t.Fatalf("D07 expected sdk_drift FAIL and typescript_typecheck BLOCKED for tampered _tsc.js, got %s(%d)", repTamperedTSC.OverallStatus, code)
	}
	if tscInvocations != 0 {
		t.Fatalf("D07 expected 0 tsc invocations on tampered _tsc.js, got %d", tscInvocations)
	}
	// Also test execTypeScriptTypecheck directly via VerifyPinnedTSC + CommandRunner stub when sdk_drift used pinnedDir
	// (already proven by VerifyPinnedTSC returning error above).

	// D08: Untrusted candidate execution refused without verified OS isolation (blocks Go tests + SDK stages)
	repUntrusted, code := verify.Run(t.Context(), verify.Request{
		Dir:               ws,
		Mode:              verify.ModeFull,
		ContractsDir:      snapDir,
		Entrypoint:        "public-api",
		AuthScheme:        "bearer",
		SDKDir:            t.TempDir(),
		CandidateTrust:    "untrusted",
		IsolationVerified: false,
	})
	if code != 1 || findStage(t, repUntrusted, verify.StageGoBuildVetTest).Status != verify.StatusBLOCKED ||
		findStage(t, repUntrusted, verify.StageSDKDrift).Status != verify.StatusBLOCKED ||
		findStage(t, repUntrusted, verify.StageTypeScriptTypecheck).Status != verify.StatusBLOCKED {
		t.Fatalf("D08 expected go_build_vet_test, sdk_drift, and typescript_typecheck BLOCKED, got %s(%d)", repUntrusted.OverallStatus, code)
	}
}

func TestP1b1_GroupE_AgentInterface(t *testing.T) {
	ws := copyMediumFixture(t)
	rep, code := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast})
	if code != 0 {
		t.Fatalf("E01 fast failed: %d", code)
	}

	// E01 + E05: Encode inside protocol.Envelope and verify all §8 fields + limitations
	env := protocol.NewEnvelope("verify")
	env.Status = rep.OverallStatus
	env.ExitCode = code
	env.Data = rep
	var buf bytes.Buffer
	if err := protocol.EncodeJSON(&buf, env); err != nil {
		t.Fatalf("E01 EncodeJSON: %v", err)
	}
	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("E01 invalid JSON: %v", err)
	}
	dataObj, ok := decoded["data"].(map[string]any)
	if !ok {
		t.Fatalf("E01 missing data object")
	}
	for _, field := range []string{
		"protocolVersion", "verificationMode", "verificationScope", "sourceIdentity",
		"stageResults", "diagnostics", "affectedOperations", "ratchetDecision",
		"nextActions", "limitations", "execution", "trustTier",
	} {
		if _, exists := dataObj[field]; !exists {
			t.Fatalf("E01 missing §8 field %q", field)
		}
	}
	if len(rep.Limitations) == 0 {
		t.Fatalf("E05 expected non-empty limitations in Fast mode")
	}
	if len(rep.NextActions) == 0 || rep.NextActions[0].Action != agc.ActionNone {
		t.Fatalf("E03 expected ActionNone on clean PASS, got %+v", rep.NextActions)
	}

	// E02 + E04: Trigger static diagnostic (empty Permission) + verify RuleID & nextAction=FIX
	billingRoutes := filepath.Join(ws, "pkg", "billing", "routes.go")
	origBilling, _ := os.ReadFile(billingRoutes)
	badBilling := strings.Replace(string(origBilling), `Permission: "billing:read"`, `Permission: ""`, 1)
	if badBilling == string(origBilling) {
		t.Fatalf("E02 could not clear Permission in %s", billingRoutes)
	}
	_ = os.WriteFile(billingRoutes, []byte(badBilling), 0o644)
	repErr, _ := verify.Run(t.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast})
	if len(repErr.Diagnostics) == 0 || repErr.Diagnostics[0].RuleID == "" {
		t.Fatalf("E02 expected structured diagnostic with RuleID, got diags=%+v err=%s", repErr.Diagnostics, repErr.Error)
	}
	if len(repErr.NextActions) == 0 || repErr.NextActions[0].Action != agc.ActionFix {
		t.Fatalf("E03 expected FIX nextAction, got %+v", repErr.NextActions)
	}
}

func TestP1b1_GroupF_F03_FailClosedTestStream(t *testing.T) {
	// 0 tests
	if _, err := verify.ValidateGoTestJSONStream([]byte(`{"Time":"2026-01-01T00:00:00Z","Action":"start","Package":"example.com/p"}` + "\n")); err == nil {
		t.Fatal("F03 expected 0-test failure")
	}
	// skip-only
	skipStream := `{"Action":"run","Package":"example.com/p","Test":"TestA"}` + "\n" +
		`{"Action":"skip","Package":"example.com/p","Test":"TestA"}` + "\n"
	if _, err := verify.ValidateGoTestJSONStream([]byte(skipStream)); err == nil {
		t.Fatal("F03 expected skip-only failure")
	}
	// truncated
	truncStream := `{"Action":"run","Package":"example.com/p","Test":"TestA"}` + "\n"
	if _, err := verify.ValidateGoTestJSONStream([]byte(truncStream)); err == nil {
		t.Fatal("F03 expected truncated stream failure")
	}
	// truncated before package completion (test passed, but package did not emit pass/fail/skip)
	truncPkgStream := `{"Action":"start","Package":"example.com/p"}` + "\n" +
		`{"Action":"run","Package":"example.com/p","Test":"TestA"}` + "\n" +
		`{"Action":"pass","Package":"example.com/p","Test":"TestA"}` + "\n"
	if _, err := verify.ValidateGoTestJSONStream([]byte(truncPkgStream)); err == nil {
		t.Fatal("F03 expected truncated package stream failure")
	}
	// valid pass (both test and package completed)
	passStream := `{"Action":"start","Package":"example.com/p"}` + "\n" +
		`{"Action":"run","Package":"example.com/p","Test":"TestA"}` + "\n" +
		`{"Action":"pass","Package":"example.com/p","Test":"TestA"}` + "\n" +
		`{"Action":"pass","Package":"example.com/p"}` + "\n"
	sum, err := verify.ValidateGoTestJSONStream([]byte(passStream))
	if err != nil || sum.Passed != 1 {
		t.Fatalf("F03 expected valid pass=1, got %+v err=%v", sum, err)
	}
}

func TestP1b1_GroupF_F08_P1a4WireContractRegression(t *testing.T) {
	// §11 #1: Compare int64_string (JSON body) and int64_text (path/query/header) sign rules
	// across Go runtime, OpenAPI projection, and generated SDK runtime validator.
	type int64Path struct {
		ID int64 `path:"id"`
	}
	type int64Query struct {
		QID int64 `query:"qid"`
	}
	type int64Body struct {
		BodyID int64  `json:"bodyId,string"`
		Email  string `json:"email" format:"email"`
	}
	type int64Req struct {
		Path  int64Path
		Query int64Query
		Body  int64Body
	}
	type int64Resp struct {
		BodyID int64 `json:"bodyId,string"`
	}

	app, err := goort.New(
		goort.Options{AppID: "int64reg"},
		goort.PublicPost(goort.PublicSpec{ID: "test.check_int64", Path: "/items/{id}"},
			func(ctx context.Context, in int64Req) (int64Resp, error) {
				return int64Resp{BodyID: in.Body.BodyID}, nil
			}),
	)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(app)
	defer srv.Close()

	// Both int64_text (path/query) and int64_string (body) MUST reject "+42" and accept "-42", "00042", and boundaries.
	cases := []struct {
		name     string
		pathID   string
		queryID  string
		bodyJSON string
		wantCode int
	}{
		{"plus_in_path", "+42", "1", `{"bodyId":"1","email":"a@b.com"}`, http.StatusBadRequest},
		{"plus_in_query", "1", "+42", `{"bodyId":"1","email":"a@b.com"}`, http.StatusBadRequest},
		{"plus_in_body", "1", "1", `{"bodyId":"+42","email":"a@b.com"}`, http.StatusBadRequest},
		{"negative_and_leading_zeros", "-42", "00000000000000000000000000000000000000000000000000000000000000042", `{"bodyId":"-9223372036854775808","email":"a@b.com"}`, http.StatusOK},
		{"int64_max", "9223372036854775807", "1", `{"bodyId":"9223372036854775807","email":"a@b.com"}`, http.StatusOK},
		{"int64_overflow", "9223372036854775808", "1", `{"bodyId":"1","email":"a@b.com"}`, http.StatusBadRequest},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			targetURL := srv.URL + "/items/" + url.PathEscape(tc.pathID) + "?qid=" + url.QueryEscape(tc.queryID)
			req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, targetURL, strings.NewReader(tc.bodyJSON))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Content-Type", "application/json")
			resp, err := srv.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			_ = resp.Body.Close()
			if resp.StatusCode != tc.wantCode {
				t.Fatalf("%s: got HTTP %d want %d", tc.name, resp.StatusCode, tc.wantCode)
			}
		})
	}

	// Build a minimal Go module with the same int64_text + int64_string contract, project OpenAPI,
	// generate the real TypeScript SDK, compile it with tsc, and run real Node.js E2E against srv.URL.
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	modDir := t.TempDir()
	goMod := "module example.com/f08int64\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(modDir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type Int64Path struct {
	ID int64 ` + "`path:\"id\"`" + `
}
type Int64Query struct {
	QID int64 ` + "`query:\"qid\"`" + `
}
type Int64Body struct {
	BodyID int64  ` + "`json:\"bodyId,string\"`" + `
	Email  string ` + "`json:\"email\" format:\"email\"`" + `
}
type Int64Req struct {
	Path  Int64Path
	Query Int64Query
	Body  Int64Body
}
type Int64Resp struct {
	BodyID int64 ` + "`json:\"bodyId,string\"`" + `
}

func CheckInt64(ctx context.Context, in Int64Req) (Int64Resp, error) {
	return Int64Resp{BodyID: in.Body.BodyID}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(
		goort.Options{AppID: "int64reg"},
		goort.PublicPost(goort.PublicSpec{ID: "test.check_int64", Path: "/items/{id}"}, CheckInt64),
	)
}
`
	if err := os.WriteFile(filepath.Join(modDir, "app.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}

	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: modDir, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatal(chk.Analysis.LoadErr)
	}
	proj, err := openapi.Project(chk.Analysis, openapi.Options{Entrypoint: "int64reg"})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(proj.JSON), `^[+-]?[0-9]+$`) {
		t.Fatalf("F08 OpenAPI still contains old ^[+-]?[0-9]+$ pattern")
	}

	sdkOut := filepath.Join(t.TempDir(), "sdk")
	genRes, err := sdkgen.Generate(t.Context(), sdkgen.Request{
		Dir:        modDir,
		Entrypoint: "int64reg",
		OutDir:     sdkOut,
	})
	if err != nil {
		t.Fatalf("F08 sdkgen.Generate: %v", err)
	}
	if genRes.Report.Verification.RuntimeResponseValidation != sdkgen.RuntimeRespValidation {
		t.Fatalf("F08 expected runtime response validation ENFORCED")
	}

	rtTS, err := os.ReadFile(filepath.Join(sdkOut, "goort-runtime.gen.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(rtTS), "WeakSet") || !strings.Contains(string(rtTS), "rawRequest") {
		t.Fatalf("F08 expected WeakSet and rawRequest in goort-runtime.gen.ts")
	}

	tcDir := os.Getenv("GOORT_SDKGEN_DIR")
	if tcDir == "" {
		tcDir = "/tmp/goort-p1a4-tools"
	}
	if _, err := os.Stat(filepath.Join(tcDir, "node_modules", ".bin", "tsc")); err != nil {
		t.Fatalf("F08 pinned tsc not found in %s: %v", tcDir, err)
	}
	if err := os.Symlink(filepath.Join(tcDir, "node_modules"), filepath.Join(sdkOut, "node_modules")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sdkOut, "package.json"), []byte(`{"type":"module"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	tscCmd := exec.CommandContext(t.Context(), filepath.Join(tcDir, "node_modules", ".bin", "tsc"),
		"--target", "ES2022", "--module", "NodeNext", "--moduleResolution", "NodeNext",
		"--strict", "--exactOptionalPropertyTypes", "--skipLibCheck",
		filepath.Join(sdkOut, "index.ts"))
	if out, err := tscCmd.CombinedOutput(); err != nil {
		t.Fatalf("F08 tsc compile failed: %v\n%s", err, string(out))
	}

	nodeScript := `import assert from 'node:assert/strict';
import { createApiClient } from './index.js';

const baseUrl = process.env.BASE_URL;
const client = createApiClient({ baseUrl });

const plusPath = await client.testCheckInt64({ path: { id: '+42' }, query: { qid: '1' }, body: { bodyId: '1', email: 'a@b.com' } });
assert.equal(plusPath.ok, false);
assert.equal(plusPath.kind, 'validation_error');

const plusQuery = await client.testCheckInt64({ path: { id: '1' }, query: { qid: '+42' }, body: { bodyId: '1', email: 'a@b.com' } });
assert.equal(plusQuery.ok, false);
assert.equal(plusQuery.kind, 'validation_error');

const plusBody = await client.testCheckInt64({ path: { id: '1' }, query: { qid: '1' }, body: { bodyId: '+42', email: 'a@b.com' } });
assert.equal(plusBody.ok, false);
assert.equal(plusBody.kind, 'validation_error');

const overflowPath = await client.testCheckInt64({ path: { id: '9223372036854775808' }, query: { qid: '1' }, body: { bodyId: '1', email: 'a@b.com' } });
assert.equal(overflowPath.ok, false);
assert.equal(overflowPath.kind, 'validation_error');

const okNeg = await client.testCheckInt64({ path: { id: '-42' }, query: { qid: '00000000000000000000000000000000000000000000000000000000000000042' }, body: { bodyId: '-9223372036854775808', email: 'a@b.com' } });
assert.equal(okNeg.ok, true);
assert.equal(okNeg.data.bodyId, '-9223372036854775808');

const okMax = await client.testCheckInt64({ path: { id: '9223372036854775807' }, query: { qid: '1' }, body: { bodyId: '9223372036854775807', email: 'a@b.com' } });
assert.equal(okMax.ok, true);
assert.equal(okMax.data.bodyId, '9223372036854775807');
console.log('F08_NODE_E2E_OK');
`
	if err := os.WriteFile(filepath.Join(sdkOut, "verify_f08.mjs"), []byte(nodeScript), 0o644); err != nil {
		t.Fatal(err)
	}
	nodeCmd := exec.CommandContext(t.Context(), "node", filepath.Join(sdkOut, "verify_f08.mjs"))
	nodeCmd.Env = append(os.Environ(), "BASE_URL="+srv.URL)
	if out, err := nodeCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "F08_NODE_E2E_OK") {
		t.Fatalf("F08 node E2E failed: %v\n%s", err, string(out))
	}

	if sdkgen.PinnedValidatorPackage != "valibot" || sdkgen.PinnedValidatorVersion != "1.6.0" {
		t.Fatalf("F08 unexpected pinned validator: %s@%s", sdkgen.PinnedValidatorPackage, sdkgen.PinnedValidatorVersion)
	}
	_ = errors.New
	_ = io.Discard
}
