package gate

import (
	"encoding/json/v2"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

func auditInMemClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			return rec.Result(), nil
		}),
	}
}

func copyRootGoortModule(t *testing.T, dst string) {
	t.Helper()
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	if err := os.MkdirAll(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(repoRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range entries {
		name := ent.Name()
		if !ent.IsDir() && (name == "go.mod" || strings.HasSuffix(name, ".go")) {
			b, err := os.ReadFile(filepath.Join(repoRoot, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dst, name), b, 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	internalSrc := filepath.Join(repoRoot, "internal")
	internalDst := filepath.Join(dst, "internal")
	if err := filepath.WalkDir(internalSrc, func(p string, d fs.DirEntry, wErr error) error {
		if wErr != nil {
			return wErr
		}
		rel, err := filepath.Rel(internalSrc, p)
		if err != nil {
			return err
		}
		target := filepath.Join(internalDst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	}); err != nil {
		t.Fatal(err)
	}
}

func setupGateAuditWorkspace(t *testing.T) (string, string) {
	t.Helper()
	ws := t.TempDir()
	copyRootGoortModule(t, filepath.Join(ws, "_goort"))
	goMod := "module example.com/gateaudit\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => ./_goort\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	src := `package main

import (
	"context"
	"net/http"

	g "github.com/ShumaKitayama/goort"
)

type Out struct {
	OK string ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func Health(context.Context, g.NoInput) (Out, error) {
	return Out{OK: "ok"}, nil
}

func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "gate-audit-api"},
		g.PublicGet(g.PublicSpec{ID: "health.get", Path: "/health", Status: http.StatusOK}, Health),
	)
}

func main() {}
`
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatal(chk.Analysis.LoadErr)
	}
	set, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		t.Fatal(err)
	}
	snapDir := filepath.Join(ws, ".goort", "contracts")
	if _, err := contracts.WriteSnapshotDir(snapDir, set); err != nil {
		t.Fatal(err)
	}
	baseDir := filepath.Join(t.TempDir(), "base")
	if _, err := contracts.WriteSnapshotDir(baseDir, set); err != nil {
		t.Fatal(err)
	}
	return ws, baseDir
}

func newGitHubMockMux(protected bool, checkName string, appID int64) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/org/repo/pulls/42", func(w http.ResponseWriter, r *http.Request) {
		_ = json.MarshalWrite(w, map[string]any{
			"number": 42,
			"user":   map[string]any{"id": 101, "login": "pr-author", "type": "User"},
			"head":   map[string]any{"sha": "head-sha-222"},
			"base": map[string]any{
				"sha": "base-sha-111",
				"ref": "main",
				"repo": map[string]any{
					"id":        1001,
					"full_name": "org/repo",
				},
			},
		})
	})
	mux.HandleFunc("/repos/org/repo/pulls/42/reviews", func(w http.ResponseWriter, r *http.Request) {
		_ = json.MarshalWrite(w, []any{})
	})
	mux.HandleFunc("/repos/org/repo/rules/branches/main", func(w http.ResponseWriter, r *http.Request) {
		if !protected {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_ = json.MarshalWrite(w, []map[string]any{
			{
				"type": "pull_request",
				"parameters": map[string]any{
					"required_approving_review_count": 1,
				},
			},
			{
				"type": "required_status_checks",
				"parameters": map[string]any{
					"required_status_checks": []map[string]any{{"context": checkName, "integration_id": appID}},
				},
			},
		})
	})
	mux.HandleFunc("/repos/org/repo/branches/main/protection", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	return mux
}

func TestAuditA06_RejectsSelfAttestedTier1AndVerifiesAPIProof(t *testing.T) {
	ws, baseDir := setupGateAuditWorkspace(t)
	pc := sampleContext()
	pc.GitHubProtectionVerified = true // self-attested flag MUST NOT grant Tier 1 on its own
	pc.RequestedEnforcementLevel = EnforcementCIProtectedBasic

	// 1. Unprotected branch API -> must NOT grant Tier 1 even with GitHubProtectionVerified=true
	provUnprot := &GitHubReviewProvider{
		BaseURL:    "http://gh.local",
		Token:      "tok",
		HTTPClient: auditInMemClient(newGitHubMockMux(false, requiredGateCheck, 401)),
	}
	rep, code := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provUnprot,
		ExpectedGateAppID: 401,
	})
	if code == 0 || rep.TrustTier != TrustTierLocalUnverified {
		t.Fatalf("A06: unprotected branch must stay Tier 0 and fail requested CI_PROTECTED_BASIC: code=%d tier=%d err=%s", code, rep.TrustTier, rep.Error)
	}

	// 2. Protected branch API -> grants Tier 1
	provProt := &GitHubReviewProvider{
		BaseURL:    "http://gh.local",
		Token:      "tok",
		HTTPClient: auditInMemClient(newGitHubMockMux(true, requiredGateCheck, 401)),
	}
	repProt, codeProt := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provProt,
		ExpectedGateAppID: 401,
	})
	if codeProt != 0 || repProt.TrustTier != TrustTierProtectedCI || repProt.FinalDecision != GatePass {
		t.Fatalf("A06: verified ruleset protection should grant Tier 1 and PASS: code=%d tier=%d decision=%s err=%s",
			codeProt, repProt.TrustTier, repProt.FinalDecision, repProt.Error)
	}
	for _, tc := range []struct {
		name, checkName string
		appID           int64
	}{
		{"unrelated check", "another-check", 401},
		{"unpinned publisher", requiredGateCheck, 0},
		{"wrong publisher", requiredGateCheck, 402},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &GitHubReviewProvider{
				BaseURL:    "http://gh.local",
				HTTPClient: auditInMemClient(newGitHubMockMux(true, tc.checkName, tc.appID)),
			}
			report, exit := EvaluateGate(t.Context(), GateRequest{
				Context: pc, BaseContractsDir: baseDir, CandidateDir: ws,
				Provider: provider, ExpectedGateAppID: 401,
			})
			if exit == 0 || report.TrustTier != TrustTierLocalUnverified {
				t.Fatalf("unexpected approval from insufficient protection: %d, %v", exit, report.TrustTier)
			}
		})
	}

}

func TestAuditA07_SignedEvidenceVerification(t *testing.T) {
	ws, baseDir := setupGateAuditWorkspace(t)
	treeDig, err := ComputeTreeDigest(ws)
	if err != nil {
		t.Fatal(err)
	}
	verifier := ResolveVerifierIdentity("", "")
	testDir := t.TempDir()
	isolatedEnv, err := BuildIsolatedEnv(IsolationConfig{
		GoCache: testDir, GoModCache: testDir, GoPath: testDir, Home: testDir, TmpDir: testDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	bc, err := agc.ResolveBuildContextWithEnv(ws, []string{"./..."}, nil, isolatedEnv)
	if err != nil {
		t.Fatal(err)
	}
	bcDig := bc.Digest()
	hmacKey := []byte("super-secret-controller-hmac-key")
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)

	pc := sampleContext()
	pc.RequiredVerifications = []string{"independent_tests"}
	provProt := &GitHubReviewProvider{
		BaseURL:    "http://gh.local",
		Token:      "tok",
		HTTPClient: auditInMemClient(newGitHubMockMux(true, requiredGateCheck, 401)),
	}

	baseEv := VerificationEvidence{
		CheckID:            "independent_tests",
		EvaluatedTree:      treeDig,
		BaseCommit:         pc.ApprovedBaseCommit,
		VerifierIdentity:   verifier.IdentityDigest,
		BuildContextDigest: bcDig,
		Status:             CheckPass,
		ExitCode:           0,
		Scope:              "ci_controller",
		Issuer:             "goort-ci-controller",
		IssuedAt:           now.Add(-1 * time.Minute),
		ExpiresAt:          now.Add(10 * time.Minute),
	}

	// 1. Unsigned evidence in Tier 1 -> FAIL
	repUnsigned, codeUnsigned := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		Verifier:          verifier,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provProt,
		ExpectedGateAppID: 401,
		Evidence:          []VerificationEvidence{baseEv},
		EvidenceHMACKey:   hmacKey,
		Now:               func() time.Time { return now },
	})
	if codeUnsigned == 0 || repUnsigned.Stages.IndependentTests != CheckFail {
		t.Fatalf("A07: unsigned evidence must fail in Tier 1: code=%d stage=%s", codeUnsigned, repUnsigned.Stages.IndependentTests)
	}

	// 2. Non-zero exitCode with Status=PASS -> FAIL
	badExit := baseEv
	badExit.ExitCode = 2
	signedBadExit, err := SignEvidence(badExit, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	repBadExit, codeBadExit := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		Verifier:          verifier,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provProt,
		ExpectedGateAppID: 401,
		Evidence:          []VerificationEvidence{signedBadExit},
		EvidenceHMACKey:   hmacKey,
		Now:               func() time.Time { return now },
	})
	if codeBadExit == 0 || repBadExit.Stages.IndependentTests != CheckFail {
		t.Fatalf("A07: non-zero exitCode must fail even if Status=PASS: code=%d stage=%s", codeBadExit, repBadExit.Stages.IndependentTests)
	}

	// 3. Expired evidence -> FAIL
	expired := baseEv
	expired.ExpiresAt = now.Add(-1 * time.Second)
	signedExpired, err := SignEvidence(expired, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	repExpired, codeExpired := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		Verifier:          verifier,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provProt,
		ExpectedGateAppID: 401,
		Evidence:          []VerificationEvidence{signedExpired},
		EvidenceHMACKey:   hmacKey,
		Now:               func() time.Time { return now },
	})
	if codeExpired == 0 || repExpired.Stages.IndependentTests != CheckFail {
		t.Fatalf("A07: expired evidence must fail: code=%d stage=%s", codeExpired, repExpired.Stages.IndependentTests)
	}

	// 4. Valid signed fresh evidence -> PASS
	signedOK, err := SignEvidence(baseEv, hmacKey)
	if err != nil {
		t.Fatal(err)
	}
	repOK, codeOK := EvaluateGate(t.Context(), GateRequest{
		Context:           pc,
		Verifier:          verifier,
		BaseContractsDir:  baseDir,
		CandidateDir:      ws,
		Provider:          provProt,
		ExpectedGateAppID: 401,
		Evidence:          []VerificationEvidence{signedOK},
		EvidenceHMACKey:   hmacKey,
		Now:               func() time.Time { return now },
	})
	if codeOK != 0 || repOK.Stages.IndependentTests != CheckPass || repOK.FinalDecision != GatePass {
		t.Fatalf("A07: valid signed evidence should PASS: code=%d stage=%s decision=%s err=%s",
			codeOK, repOK.Stages.IndependentTests, repOK.FinalDecision, repOK.Error)
	}
}

func TestAuditA08_RejectsUnknownRequiredVerificationID(t *testing.T) {
	ws, baseDir := setupGateAuditWorkspace(t)
	pc := sampleContext()
	pc.ExecutionContext = "local_simulation"
	pc.RequestedEnforcementLevel = EnforcementLocalSimulation
	pc.RequiredVerifications = []string{"non_existent_check_typo"}

	rep, code := EvaluateGate(t.Context(), GateRequest{
		Context:          pc,
		BaseContractsDir: baseDir,
		CandidateDir:     ws,
	})
	if code != 1 || rep.FinalDecision != GateInvalid {
		t.Fatalf("A08: unknown required verification ID must fail with GateInvalid: code=%d decision=%s err=%s",
			code, rep.FinalDecision, rep.Error)
	}

	cfg := policy.BuiltinDefaultPolicy()
	cfg.RequiredVerifications = []string{"typo_check"}
	if err := policy.ValidatePolicyConfig(cfg); err == nil {
		t.Fatalf("A08: ValidatePolicyConfig must reject unknown required verification ID")
	}
}

func TestAuditA09_CandidateSubprocessDoesNotInheritSecrets(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatal(err)
	}
	ws, baseDir := setupGateAuditWorkspace(t)
	dumpFile := filepath.Join(t.TempDir(), "subprocess-env.txt")
	binDir := t.TempDir()
	wrapper := "#!/bin/sh\nenv >> " + dumpFile + "\nexec " + realGo + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(binDir, "go"), []byte(wrapper), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("GOORT_AUDIT_SENTINEL_SECRET", "sentinel-secret-do-not-leak")
	t.Setenv("GITHUB_TOKEN", "ghs_secret_token_do_not_leak")

	pc := sampleContext()
	pc.ExecutionContext = "local_simulation"
	pc.RequestedEnforcementLevel = EnforcementLocalSimulation
	rep, code := EvaluateGate(t.Context(), GateRequest{
		Context:          pc,
		BaseContractsDir: baseDir,
		CandidateDir:     ws,
	})
	if code != 0 || rep.FinalDecision != GatePass {
		t.Fatalf("A09: EvaluateGate failed: code=%d decision=%s err=%s", code, rep.FinalDecision, rep.Error)
	}
	dumped, err := os.ReadFile(dumpFile)
	if err != nil || len(dumped) == 0 {
		t.Fatalf("A09: expected go subprocess env dump, err=%v len=%d", err, len(dumped))
	}
	dumpStr := string(dumped)
	if strings.Contains(dumpStr, "GOORT_AUDIT_SENTINEL_SECRET") || strings.Contains(dumpStr, "sentinel-secret-do-not-leak") {
		t.Fatalf("A09: candidate go subprocess inherited GOORT_AUDIT_SENTINEL_SECRET")
	}
	if strings.Contains(dumpStr, "GITHUB_TOKEN") || strings.Contains(dumpStr, "ghs_secret_token_do_not_leak") {
		t.Fatalf("A09: candidate go subprocess inherited GITHUB_TOKEN")
	}
}
