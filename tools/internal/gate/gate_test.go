package gate

import (
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

func sampleContext() ProtectedContext {
	return ProtectedContext{
		SchemaVersion:             ProtectedContextSchemaVersion,
		ExecutionContext:          "ci_controller",
		Repository:                "org/repo",
		RepositoryNumericID:       1001,
		PullRequestNumber:         42,
		PullRequestAuthorID:       101,
		PullRequestAuthorLogin:    "pr-author",
		TargetBranch:              "main",
		ApprovedBaseCommit:        "base-sha-111",
		CandidateHeadCommit:       "head-sha-222",
		RequestedEnforcementLevel: EnforcementCIProtectedBasic,
	}
}

func sampleSubject() ApprovalSubject {
	return ApprovalSubject{
		SchemaVersion:                 ApprovalSubjectSchemaVersion,
		RepositoryIdentity:            "org/repo",
		RepositoryNumericID:           1001,
		PullRequestIdentity:           "pr#42",
		TargetBranch:                  "main",
		ApprovedBaseCommit:            "base-sha-111",
		CandidateHeadCommit:           "head-sha-222",
		EvaluatedCandidateTreeDigest:  "sha256:tree111",
		BaselineAggregateDigest:       "sha256:base111",
		CandidateAggregateDigest:      "sha256:cand222",
		ChangeSetDigest:               "sha256:chg333",
		PolicyDigest:                  "sha256:pol444",
		BuildContextDigest:            "sha256:bc555",
		TrustedVerifierIdentity:       "sha256:ver666",
		EvalSemanticsVersion:          policy.PolicyEvalSemanticsVersion,
		RequiredVerificationSetDigest: ComputeRequiredVerificationSetDigest([]string{"runtime_registry_parity"}),
		ApprovalRequirements:          []string{"req-0001", "req-0002"},
	}
}

func TestGroupB_ContextStrictParsingAndIdentity(t *testing.T) {
	tmp := t.TempDir()
	validJSON := `{
		"schemaVersion": "goort.gate.context/v1",
		"executionContext": "local_simulation",
		"repository": "org/repo",
		"repositoryNumericId": 1001,
		"pullRequestNumber": 7,
		"pullRequestAuthorId": 101,
		"targetBranch": "main",
		"approvedBaseCommit": "abc",
		"candidateHeadCommit": "def"
	}`
	if _, err := ParseProtectedContext([]byte(validJSON)); err != nil {
		t.Fatalf("expected valid context to parse, got: %v", err)
	}

	// Reject duplicate keys, unknown fields, and local_simulation + githubProtectionVerified=true
	badCases := []string{
		`{"schemaVersion":"goort.gate.context/v1","schemaVersion":"goort.gate.context/v1"}`,
		`{"schemaVersion":"goort.gate.context/v1","executionContext":"local_simulation","repository":"org/repo","repositoryNumericId":1,"pullRequestNumber":1,"pullRequestAuthorId":1,"targetBranch":"main","approvedBaseCommit":"a","candidateHeadCommit":"b","unknownField":true}`,
		`{"schemaVersion":"goort.gate.context/v1","executionContext":"local_simulation","repository":"org/repo","repositoryNumericId":1,"pullRequestNumber":1,"pullRequestAuthorId":1,"targetBranch":"main","approvedBaseCommit":"a","candidateHeadCommit":"b","githubProtectionVerified":true}`,
	}
	for i, bc := range badCases {
		if _, err := ParseProtectedContext([]byte(bc)); err == nil {
			t.Fatalf("case %d: expected ParseProtectedContext error, got nil", i)
		}
	}

	// Reject symlinked context file
	realPath := filepath.Join(tmp, "ctx.json")
	if err := os.WriteFile(realPath, []byte(validJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	symPath := filepath.Join(tmp, "sym-ctx.json")
	if err := os.Symlink(realPath, symPath); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadProtectedContextFile(symPath); err == nil {
		t.Fatal("expected symlinked context file to be rejected")
	}

	id1 := ResolveVerifierIdentity("commit-a", "test")
	id2 := ResolveVerifierIdentity("commit-b", "test")
	if id1.IdentityDigest == id2.IdentityDigest {
		t.Fatal("expected different commits to yield different VerifierIdentity digests")
	}
}

func TestGroupC_ApprovalSubjectNormalizationAndDeterminism(t *testing.T) {
	s1 := sampleSubject()
	s2 := sampleSubject()
	s2.ApprovalRequirements = []string{"req-0002", "req-0001", "req-0001"}
	if d1, d2 := ComputeApprovalSubjectDigest(s1), ComputeApprovalSubjectDigest(s2); d1 != d2 {
		t.Fatalf("expected order/duplicate-independent digest, got %s vs %s", d1, d2)
	}
}

func TestGroupDE_ApprovalResolverAndInvalidation(t *testing.T) {
	ctx := sampleContext()
	subj := sampleSubject()
	digest := ComputeApprovalSubjectDigest(subj)
	cfg := policy.BuiltinDefaultPolicy()
	cfg.PrivilegedApprovers = []policy.PrivilegedApprover{{UserID: 202, Login: "sec-lead", Role: "security"}}

	reqs := []policy.ApprovalRequirement{
		{RequirementID: "req-0001", Decision: policy.DecisionReview, RuleID: "GOORT-RATCHET-SEC-004"},
		{RequirementID: "req-0002", Decision: policy.DecisionBlock, RuleID: "GOORT-RATCHET-SEC-001", ReasonRequired: true},
	}

	validBlockBody := fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [req-0001, req-0002]\n  reason: Approved for migration", digest)
	now := time.Now().UTC()

	// 1. Valid privileged approval satisfies both REVIEW and BLOCK
	evOK := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 1, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "maintain", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evOK.Status != CheckPass || evOK.SatisfiedCount != 2 {
		t.Fatalf("expected CheckPass with 2 satisfied, got %+v", evOK)
	}

	// 2. Attack #15: PR author self-approval MUST be rejected
	evSelf := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 2, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: ctx.PullRequestAuthorID, ReviewerLogin: "pr-author", ReviewerType: "User",
		ReviewerPermission: "admin", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evSelf.Status == CheckPass {
		t.Fatal("expected PR author self-approval to be rejected")
	}

	// 3. Bot reviewer MUST be rejected
	evBot := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 3, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "bot-user", ReviewerType: "Bot",
		ReviewerPermission: "admin", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evBot.Status == CheckPass {
		t.Fatal("expected Bot reviewer to be rejected")
	}

	// 4. BLOCK without reason MUST be rejected
	noReasonBody := fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [req-0001, req-0002]\n  reason:    ", digest)
	evNoReason := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 4, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: noReasonBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evNoReason.Status == CheckPass {
		t.Fatal("expected BLOCK without reason to be rejected")
	}

	// 5. Attack #16: Partial approval (only req-0001) MUST be rejected
	partialBody := fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [req-0001]\n  reason: partial", digest)
	evPartial := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 5, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: partialBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evPartial.Status == CheckPass || len(evPartial.UnsatisfiedRequirements) != 1 {
		t.Fatalf("expected partial approval rejection, got %+v", evPartial)
	}

	// 6. Attack #18: Subsequent DISMISSED or CHANGES_REQUESTED revokes prior approval
	evDismissed := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{
		{
			ReviewID: 6, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
			ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
			ReviewerPermission: "admin", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
		},
		{
			ReviewID: 7, State: ReviewStateDismissed, CommitID: subj.CandidateHeadCommit,
			ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
			ReviewerPermission: "admin", Body: "dismissed", SubmittedAt: now.Add(time.Minute), ProviderKind: ProviderKindGitHubAPI,
		},
	})
	if evDismissed.Status == CheckPass {
		t.Fatal("expected DISMISSED review to revoke prior approval")
	}

	// 7. Attack #14: Permission loss ("read" or "unknown") invalidates approval
	evNoPerm := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 8, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "read", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evNoPerm.Status == CheckPass {
		t.Fatal("expected reviewer with 'read' permission to be rejected")
	}

	// 8. Attack #11: Base Commit change MUST invalidate approval even when BaselineAggregateDigest is identical
	subjNewBase := subj
	subjNewBase.ApprovedBaseCommit = "base-sha-999"
	evBaseChanged := ResolveApprovals(subjNewBase, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 9, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: validBlockBody, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evBaseChanged.Status == CheckPass {
		t.Fatal("expected Base Commit change to invalidate prior approval")
	}

	// 9. Bare digest in prose without GOORT-APPROVAL block MUST NOT be accepted
	evBare := ResolveApprovals(subj, reqs, cfg, ctx, []ReviewRecord{{
		ReviewID: 10, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: "Looks good! " + digest, SubmittedAt: now, ProviderKind: ProviderKindGitHubAPI,
	}})
	if evBare.Status == CheckPass {
		t.Fatal("expected bare digest in prose to be rejected")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestGroupD_GitHubReviewProviderPaginationAndFailClosed(t *testing.T) {
	ctx := sampleContext()
	const baseURL = "https://api.github.example.test"
	mux := http.NewServeMux()
	mux.HandleFunc("GET /repos/org/repo/pulls/42", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, `{"number":42,"user":{"id":101,"login":"pr-author","type":"User"},"head":{"sha":"head-sha-222"},"base":{"sha":"base-sha-111","ref":"main","repo":{"id":1001,"full_name":"org/repo"}}}`)
	})
	mux.HandleFunc("GET /repos/org/repo/pulls/42/reviews", func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		if page == "" || page == "1" {
			w.Header().Set("Link", fmt.Sprintf(`<%s/repos/org/repo/pulls/42/reviews?per_page=100&page=2>; rel="next"`, baseURL))
			_, _ = fmt.Fprint(w, `[{"id":1,"user":{"id":301,"login":"rev1","type":"User"},"body":"ok","state":"COMMENTED","commit_id":"head-sha-222","submitted_at":"2026-12-05T00:00:00Z"}]`)
			return
		}
		_, _ = fmt.Fprint(w, `[{"id":2,"user":{"id":202,"login":"sec-lead","type":"User"},"body":"GOORT-APPROVAL:\n  subjectDigest: sha256:0000000000000000000000000000000000000000000000000000000000000000\n  requirements: [req-0001]","state":"APPROVED","commit_id":"head-sha-222","submitted_at":"2026-12-05T00:01:00Z"}]`)
	})
	mux.HandleFunc("GET /repos/org/repo/collaborators/sec-lead/permission", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"permission":"maintain"}`)
	})

	inMemClient := func(h http.Handler) *http.Client {
		return &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, req)
				resp := rec.Result()
				resp.Request = req
				return resp, nil
			}),
		}
	}

	prov := &GitHubReviewProvider{BaseURL: baseURL, Token: "test-token", HTTPClient: inMemClient(mux)}
	recs, meta, err := prov.FetchReviews(t.Context(), ctx)
	if err != nil {
		t.Fatalf("FetchReviews failed: %v", err)
	}
	if meta.PagesFetched != 2 || len(recs) != 2 || !meta.PRVerified || !meta.PermissionVerified {
		t.Fatalf("unexpected pagination/meta: pages=%d recs=%d meta=%+v", meta.PagesFetched, len(recs), meta)
	}
	if recs[1].ReviewerPermission != "maintain" {
		t.Fatalf("expected maintain permission, got %q", recs[1].ReviewerPermission)
	}

	// Fail-closed when permission API returns 403
	muxFail := http.NewServeMux()
	muxFail.Handle("GET /repos/org/repo/pulls/42", mux)
	muxFail.Handle("GET /repos/org/repo/pulls/42/reviews", mux)
	muxFail.HandleFunc("GET /repos/org/repo/collaborators/sec-lead/permission", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	})

	provFail := &GitHubReviewProvider{BaseURL: baseURL, HTTPClient: inMemClient(muxFail)}
	recsFail, metaFail, err := provFail.FetchReviews(t.Context(), ctx)
	if err != nil {
		t.Fatalf("expected fail-closed permission unknown rather than fatal err, got: %v", err)
	}
	if metaFail.PermissionVerified || recsFail[1].ReviewerPermission != "unknown" {
		t.Fatalf("expected permission=unknown on 403, got perm=%q verified=%v", recsFail[1].ReviewerPermission, metaFail.PermissionVerified)
	}
}

func TestGroupF_IsolationEnvAndGoMod(t *testing.T) {
	tmp := t.TempDir()
	env, err := BuildIsolatedEnv(IsolationConfig{
		GoCache:    filepath.Join(tmp, "gocache"),
		GoModCache: filepath.Join(tmp, "gomodcache"),
		GoPath:     filepath.Join(tmp, "gopath"),
		Home:       filepath.Join(tmp, "home"),
		TmpDir:     filepath.Join(tmp, "tmp"),
		BuildCtx:   BuildContextSpec{GOOS: "linux", GOARCH: "amd64"},
	})
	if err != nil {
		t.Fatalf("BuildIsolatedEnv failed: %v", err)
	}
	for _, want := range []string{"GOPACKAGESDRIVER=off", "GOFLAGS=", "GOENV=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOWORK=off", "GOPROXY=off"} {
		if !slices.Contains(env, want) {
			t.Fatalf("isolated env missing %q: %v", want, env)
		}
	}
	for _, e := range env {
		if strings.HasPrefix(e, "GITHUB_TOKEN=") || strings.HasPrefix(e, "GH_TOKEN=") {
			t.Fatalf("secret env var leaked into isolated env: %s", e)
		}
	}

	// Reject dangerous build flags
	if err := ValidateBuildContext(BuildContextSpec{BuildFlags: []string{"-toolexec=/tmp/evil"}}); err == nil {
		t.Fatal("expected -toolexec to be rejected")
	}

	// Attack #25: Reject escaping local replace in candidate go.mod
	candDir := filepath.Join(tmp, "cand")
	_ = os.MkdirAll(candDir, 0o755)
	_ = os.WriteFile(filepath.Join(candDir, "go.mod"), []byte("module example.com/cand\ngo 1.27\nreplace example.com/x => ../../outside\n"), 0o644)
	if err := CheckCandidateGoMod(candDir); err == nil {
		t.Fatal("expected external local replace to be rejected")
	}
}

func setupTempSmallAppWorkspace(t *testing.T, routeAccess string) (wsDir, baseDir, candDir string) {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	wsDir = filepath.Join(tmp, "cand")
	baseDir = filepath.Join(tmp, "base-contracts")
	candDir = filepath.Join(wsDir, ".goort", "contracts")
	_ = os.MkdirAll(wsDir, 0o755)

	goMod := fmt.Sprintf("module example.com/gateapp\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", root)
	// Note: for local test workspace, we test CheckCandidateGoMod separately, or place go.mod cleanly.
	// Wait: CheckCandidateGoMod rejects external replace! So let's copy minimal goort or use tools/testdata/smallapp directly for AGC!
	_ = goMod
	return wsDir, baseDir, candDir
}

func TestGroupGI_EndToEndGateAndAdversarialMatrix(t *testing.T) {
	toolsRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	candWorkspace := filepath.Join(toolsRoot, "testdata", "smallapp")
	res := agc.Analyze(toolsRoot, []string{"./testdata/smallapp"}, nil)
	if res.LoadErr != nil || res.ExitCode() != 0 {
		t.Fatalf("smallapp Analyze failed: loadErr=%v exit=%d", res.LoadErr, res.ExitCode())
	}
	candSet, err := contracts.BuildSnapshotSet(res)
	if err != nil {
		t.Fatal(err)
	}

	tmp := t.TempDir()
	baseDir := filepath.Join(tmp, "base-contracts")
	candSnapDir := filepath.Join(tmp, "cand-contracts")
	if _, err := contracts.WriteSnapshotDir(candSnapDir, candSet); err != nil {
		t.Fatal(err)
	}

	// Build a baseline with an extra removed operation so candidate triggers BLOCK (OPERATION_REMOVED)
	baseSet := candSet
	baseOps := slices.Clone(candSet.Operations)
	if len(baseOps) > 0 {
		removed := baseOps[0]
		removed.OperationID = "orders.legacy_delete"
		removed.Contract.OperationID = "orders.legacy_delete"
		removed.Contract.RoutePattern = "/orders/legacy"
		removed.ContractDigest, _ = contracts.ComputeContractDigest(removed.Contract)
		baseOps = append(baseOps, removed)
	}
	baseSet.Operations = baseOps
	baseSet.AggregateDigest = contracts.ComputeAggregateDigest(baseSet.Apps, baseSet.Operations)
	if _, err := contracts.WriteSnapshotDir(baseDir, baseSet); err != nil {
		t.Fatal(err)
	}

	treeDigest, err := ComputeTreeDigest(candWorkspace)
	if err != nil {
		t.Fatal(err)
	}
	verifier := ResolveVerifierIdentity("base-verifier-sha", "test")

	pc := ProtectedContext{
		SchemaVersion:             ProtectedContextSchemaVersion,
		ExecutionContext:          "local_simulation",
		Repository:                "org/smallapp",
		RepositoryNumericID:       9001,
		PullRequestNumber:         12,
		PullRequestAuthorID:       101,
		TargetBranch:              "main",
		ApprovedBaseCommit:        "base-111",
		CandidateHeadCommit:       "head-222",
		EvaluatedTreeDigest:       treeDigest,
		RequiredVerifications:     []string{"runtime_registry_parity"},
		RequestedEnforcementLevel: EnforcementLocalSimulation,
	}

	// 1. Attack #1 + #31: Without approvals and with NOT_RUN parity -> GateRejected (exit 1)
	repNoApp, code := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            "builtin",
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{},
	})
	if code != 1 || repNoApp.FinalDecision != GateRejected || repNoApp.Stages.RuntimeRegistryParity != CheckNotRun {
		t.Fatalf("expected GateRejected with NOT_RUN parity, got code=%d decision=%s parity=%s", code, repNoApp.FinalDecision, repNoApp.Stages.RuntimeRegistryParity)
	}

	// 2. Attack #31: Even WITH valid approval, NOT_RUN required parity MUST NOT pass
	polCfg := policy.BuiltinDefaultPolicy()
	polCfg.PrivilegedApprovers = []policy.PrivilegedApprover{{UserID: 202, Login: "sec-lead"}}
	polFile := filepath.Join(tmp, "trusted-policy.json")
	polBytes, _ := jsonv2.Marshal(polCfg, jsonv2.Deterministic(true))
	if err := os.WriteFile(polFile, polBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	reqIDs := make([]string, len(repNoApp.ApprovalRequirements))
	for i, r := range repNoApp.ApprovalRequirements {
		reqIDs[i] = r.RequirementID
	}
	// Recompute subject digest with trusted-policy.json
	repWithPol, _ := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{},
	})
	approvalBody := fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [%s]\n  reason: Verified migration",
		repWithPol.ApprovalSubjectDigest, strings.Join(reqIDs, ", "))

	validRev := ReviewRecord{
		ReviewID: 50, State: ReviewStateApproved, CommitID: pc.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin", Body: approvalBody, SubmittedAt: time.Now().UTC(),
	}

	repMissingParity, codeMissingParity := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{Records: []ReviewRecord{validRev}},
	})
	if codeMissingParity != 1 || repMissingParity.FinalDecision != GateRejected {
		t.Fatalf("expected GateRejected when required parity is NOT_RUN, got code=%d dec=%s", codeMissingParity, repMissingParity.FinalDecision)
	}

	// 3. Attack #30: Evidence from a DIFFERENT tree MUST be rejected
	staleEvidence := []VerificationEvidence{{
		CheckID:            "runtime_registry_parity",
		EvaluatedTree:      "sha256:other-tree",
		BaseCommit:         pc.ApprovedBaseCommit,
		VerifierIdentity:   verifier.IdentityDigest,
		BuildContextDigest: repWithPol.BuildContextDigest,
		Status:             CheckPass,
		ExitCode:           0,
	}}
	repStaleEv, codeStaleEv := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{Records: []ReviewRecord{validRev}},
		Evidence:              staleEvidence,
	})
	if codeStaleEv != 1 || repStaleEv.Stages.RuntimeRegistryParity != CheckFail {
		t.Fatalf("expected stale tree evidence to fail parity, got code=%d parity=%s", codeStaleEv, repStaleEv.Stages.RuntimeRegistryParity)
	}

	// 4. Valid matching evidence + valid privileged approval -> GatePass (Exit 0), RatchetDecision stays BLOCK!
	goodEvidence := staleEvidence
	goodEvidence[0].EvaluatedTree = treeDigest
	repPass, codePass := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{Records: []ReviewRecord{validRev}},
		Evidence:              goodEvidence,
	})
	if codePass != 0 || repPass.FinalDecision != GatePass {
		t.Fatalf("expected GatePass exit 0, got code=%d decision=%s err=%s", codePass, repPass.FinalDecision, repPass.Error)
	}
	if repPass.RatchetDecision != policy.DecisionBlock {
		t.Fatalf("expected RatchetDecision to remain BLOCK (never rewritten to PASS), got %s", repPass.RatchetDecision)
	}
	if repPass.TrustTier != TrustTierLocalUnverified || repPass.EnforcementLevel != EnforcementLocalSimulation {
		t.Fatalf("expected TrustTier 0 / LOCAL_SIMULATION, got tier=%d lvl=%s", repPass.TrustTier, repPass.EnforcementLevel)
	}

	// 5. Attack #13: Unapproved bootstrap when baseline exists -> GateInvalid (Exit 1)
	pcBoot := pc
	pcBoot.AllowBootstrap = true
	repBoot, codeBoot := EvaluateGate(t.Context(), GateRequest{
		Context:               pcBoot,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{},
	})
	if codeBoot != 1 || repBoot.FinalDecision != GateInvalid {
		t.Fatalf("expected GateInvalid when bootstrap requested with existing baseline, got code=%d dec=%s", codeBoot, repBoot.FinalDecision)
	}

	// 6. Attack #2: Tampered Candidate Snapshot (valid SHA-256, differs from Go source) -> GateInvalid (not bypassable by approval)
	tamperSnapDir := filepath.Join(tmp, "tamper-cand-contracts")
	if _, err := contracts.WriteSnapshotDir(tamperSnapDir, baseSet); err != nil {
		t.Fatal(err)
	}
	repTamper, codeTamper := EvaluateGate(t.Context(), GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            polFile,
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: tamperSnapDir,
		Provider:              StaticMemoryProvider{Records: []ReviewRecord{validRev}},
		Evidence:              goodEvidence,
	})
	if codeTamper != 1 || repTamper.FinalDecision != GateInvalid {
		t.Fatalf("expected GateInvalid on tampered candidate snapshot, got code=%d dec=%s", codeTamper, repTamper.FinalDecision)
	}
}

func TestGroupJ_ReferenceWorkflowStaticChecks(t *testing.T) {
	wfPath := filepath.Join("..", "..", "..", ".github", "workflows", "goort-gate.yml")
	raw, err := os.ReadFile(wfPath)
	if err != nil {
		t.Fatalf("read reference workflow: %v", err)
	}
	text := string(raw)
	for _, req := range []string{"pull_request:", "pull_request_review:", "merge_group:", "contents: read", "pull-requests: read", "persist-credentials: false"} {
		if !strings.Contains(text, req) {
			t.Fatalf("reference workflow missing %q", req)
		}
	}
	for _, forbid := range []string{"pull_request_target", "continue-on-error: true"} {
		if strings.Contains(text, forbid) {
			t.Fatalf("reference workflow contains forbidden directive %q", forbid)
		}
	}
	usesRe := regexp.MustCompile(`uses:\s*([^\s#]+)`)
	shaRe := regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+@[0-9a-f]{40}$`)
	for _, m := range usesRe.FindAllStringSubmatch(text, -1) {
		if !shaRe.MatchString(m[1]) {
			t.Fatalf("workflow action %q is not pinned to a 40-char commit SHA", m[1])
		}
	}
}

var _ = context.Background
