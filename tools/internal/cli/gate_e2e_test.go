package cli_test

import (
	"bytes"
	"encoding/base64"
	jsonv2 "encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/gate"
)

func buildGoortForGateTest(t *testing.T) (binPath, toolsRoot string) {
	t.Helper()
	toolsRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	binPath = filepath.Join(t.TempDir(), "goort")
	cmd := exec.CommandContext(t.Context(), "go", "build", "-o", binPath, "./cmd/goort")
	cmd.Dir = toolsRoot
	cmd.Env = append(os.Environ(), "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build goort failed: %v\n%s", err, out)
	}
	return binPath, toolsRoot
}

func TestCLI_GateE2EAndForbiddenFlags(t *testing.T) {
	binPath, toolsRoot := buildGoortForGateTest(t)
	candWorkspace := filepath.Join(toolsRoot, "testdata", "smallapp")
	res := agc.Analyze(toolsRoot, []string{"./testdata/smallapp"}, nil)
	if res.LoadErr != nil || res.ExitCode() != 0 {
		t.Fatalf("smallapp Analyze failed: %v", res.LoadErr)
	}
	snapSet, err := contracts.BuildSnapshotSet(res)
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	baseDir := filepath.Join(tmp, "base-contracts")
	candSnapDir := filepath.Join(tmp, "cand-contracts")
	if _, err := contracts.WriteSnapshotDir(baseDir, snapSet); err != nil {
		t.Fatal(err)
	}
	if _, err := contracts.WriteSnapshotDir(candSnapDir, snapSet); err != nil {
		t.Fatal(err)
	}

	ctxPath := filepath.Join(tmp, "context.json")
	pc := gate.ProtectedContext{
		SchemaVersion:       gate.ProtectedContextSchemaVersion,
		ExecutionContext:    "local_simulation",
		Repository:          "org/smallapp",
		RepositoryNumericID: 1001,
		PullRequestNumber:   1,
		PullRequestAuthorID: 101,
		TargetBranch:        "main",
		ApprovedBaseCommit:  "base-1",
		CandidateHeadCommit: "head-2",
	}
	ctxBytes, _ := jsonv2.Marshal(pc, jsonv2.Deterministic(true))
	if err := os.WriteFile(ctxPath, ctxBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	// 1. Forbidden self-attested flags MUST return Exit 2
	for _, flag := range []string{"--trusted", "--tier=1", "--approved", "--skip-required-verification", "--parity-result=PASS"} {
		cmd := exec.CommandContext(t.Context(), binPath, "gate", "--context="+ctxPath, flag)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		err := cmd.Run()
		if err == nil {
			t.Fatalf("expected Exit 2 for forbidden flag %s, got 0", flag)
		}
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 2 {
			t.Fatalf("expected Exit 2 for %s, got %v (stderr=%s)", flag, err, stderr.String())
		}
	}

	// 2. Valid no-change local simulation -> Exit 0, TrustTier 0, LOCAL_SIMULATION
	cmdPass := exec.CommandContext(t.Context(), binPath, "gate",
		"--base-contracts="+baseDir,
		"--policy=builtin",
		"--candidate-dir="+candWorkspace,
		"--candidate-snapshots="+candSnapDir,
		"--context="+ctxPath,
		"--format=json",
	)
	outPass, err := cmdPass.CombinedOutput()
	if err != nil {
		t.Fatalf("expected Exit 0 on matching local simulation, got %v\n%s", err, outPass)
	}
	var env struct {
		ProtocolVersion string `json:"protocolVersion"`
		Command         string `json:"command"`
		Status          string `json:"status"`
		ExitCode        int    `json:"exitCode"`
		Data            struct {
			Gate gate.VerificationReport `json:"gate"`
		} `json:"data"`
	}
	if err := jsonv2.Unmarshal(outPass, &env); err != nil {
		t.Fatalf("decode gate JSON: %v\n%s", err, outPass)
	}
	if env.Data.Gate.TrustTier != 0 || env.Data.Gate.EnforcementLevel != gate.EnforcementLocalSimulation || env.Data.Gate.FinalDecision != gate.GatePass {
		t.Fatalf("unexpected gate report: tier=%d enforcement=%s decision=%s", env.Data.Gate.TrustTier, env.Data.Gate.EnforcementLevel, env.Data.Gate.FinalDecision)
	}

	// 3. Required parity NOT_RUN -> Exit 1 (REJECTED)
	pcReq := pc
	pcReq.RequiredVerifications = []string{"runtime_registry_parity"}
	ctxReqPath := filepath.Join(tmp, "context-req.json")
	ctxReqBytes, _ := jsonv2.Marshal(pcReq, jsonv2.Deterministic(true))
	_ = os.WriteFile(ctxReqPath, ctxReqBytes, 0o644)

	cmdRej := exec.CommandContext(t.Context(), binPath, "gate",
		"--base-contracts="+baseDir,
		"--policy=builtin",
		"--candidate-dir="+candWorkspace,
		"--candidate-snapshots="+candSnapDir,
		"--context="+ctxReqPath,
		"--format=json",
	)
	outRej, errRej := cmdRej.CombinedOutput()
	if ee, ok := errRej.(*exec.ExitError); !ok || ee.ExitCode() != 1 {
		t.Fatalf("expected Exit 1 when required parity is NOT_RUN, got err=%v out=%s", errRej, outRej)
	}

	// The controller key must reach GateRequest over the real CLI path.
	key := bytes.Repeat([]byte{0x11}, 32)
	ev := gate.VerificationEvidence{
		CheckID: "runtime_registry_parity", EvaluatedTree: env.Data.Gate.EvaluatedTree,
		BaseCommit: pc.ApprovedBaseCommit, VerifierIdentity: env.Data.Gate.VerifierIdentity.IdentityDigest,
		BuildContextDigest: env.Data.Gate.BuildContextDigest, Issuer: "test-controller",
		Status: gate.CheckPass, IssuedAt: time.Now().Add(-time.Minute), ExpiresAt: time.Now().Add(time.Minute),
	}
	ev, err = gate.SignEvidence(ev, key)
	if err != nil {
		t.Fatal(err)
	}
	evidencePath := filepath.Join(tmp, "evidence.json")
	evidence, err := jsonv2.Marshal([]gate.VerificationEvidence{ev})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(evidencePath, evidence, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name       string
		key        string
		wantExit   int
		wantStatus gate.CheckStatus
	}{
		{"configured key", base64.StdEncoding.EncodeToString(key), 0, gate.CheckPass},
		{"wrong key", base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x22}, 32)), 1, gate.CheckFail},
		{"missing key", "", 1, gate.CheckFail},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), binPath, append(cmdRej.Args[1:], "--evidence="+evidencePath)...)
			cmd.Env = append(os.Environ(), "GOORT_EVIDENCE_HMAC_KEY="+tc.key)
			out, err := cmd.CombinedOutput()
			var exitErr *exec.ExitError
			if err != nil {
				var ok bool
				exitErr, ok = errors.AsType[*exec.ExitError](err)
				if !ok {
					t.Fatal(err)
				}
			}
			gotExit := 0
			if exitErr != nil {
				gotExit = exitErr.ExitCode()
			}
			if err := jsonv2.Unmarshal(out, &env); err != nil {
				t.Fatalf("decode gate JSON: %v (%s)", err, out)
			}
			if gotExit != tc.wantExit || env.Data.Gate.Stages.RuntimeRegistryParity != tc.wantStatus {
				t.Fatalf("exit=%d parity=%s error=%s", gotExit, env.Data.Gate.Stages.RuntimeRegistryParity, env.Data.Gate.Error)
			}
		})
	}

}

func TestCLI_GateRepositoryInputs(t *testing.T) {
	binPath, toolsRoot := buildGoortForGateTest(t)
	repo := filepath.Dir(toolsRoot)
	policy := filepath.Join(repo, ".goort", "policy.json")
	baseline := filepath.Join(repo, ".goort", "contracts")
	contextPath := filepath.Join(t.TempDir(), "context.json")
	data, err := jsonv2.Marshal(gate.ProtectedContext{
		SchemaVersion: gate.ProtectedContextSchemaVersion, ExecutionContext: "local_simulation",
		Repository: "example/goort", RepositoryNumericID: 1, PullRequestNumber: 1,
		PullRequestAuthorID: 2, TargetBranch: "main", ApprovedBaseCommit: "base", CandidateHeadCommit: "head",
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(contextPath, data, 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), binPath, "gate",
		"--base-contracts="+baseline, "--candidate-dir="+repo,
		"--policy="+policy, "--context="+contextPath, "--format=json")
	cmd.Env = append(os.Environ(), "GOORT_EVIDENCE_HMAC_KEY=", "GOORT_GATE_APP_ID=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("gate with committed workflow inputs: %v\n%s", err, out)
	}
	var response struct {
		Data struct {
			Gate gate.VerificationReport `json:"gate"`
		} `json:"data"`
	}
	if err := jsonv2.Unmarshal(out, &response); err != nil {
		t.Fatal(err)
	}
	got := response.Data.Gate
	if got.FinalDecision != gate.GatePass || got.Stages.SnapshotReconciliation != gate.CheckPass {
		t.Fatalf("gate=%s snapshot=%s: %s", got.FinalDecision, got.Stages.SnapshotReconciliation, got.Error)
	}
}
