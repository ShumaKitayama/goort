package gate

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

func percentileStats(samples []time.Duration) (minV, p50, p95, maxV time.Duration) {
	cp := slices.Clone(samples)
	slices.Sort(cp)
	n := len(cp)
	if n == 0 {
		return 0, 0, 0, 0
	}
	p50Idx := max((50*n+99)/100, 1)
	p95Idx := max((95*n+99)/100, 1)
	return cp[0], cp[p50Idx-1], cp[p95Idx-1], cp[n-1]
}

// TestP0d3_PerformanceTargets measures 100-iteration warm Nearest-Rank p95 for:
// 1) Approval Subject + Review Decode + Approval Resolution + Gate Aggregation (target <= 10ms)
// 2) Fresh AGC + Local Gate Evaluation on Medium fixture (target <= 500ms) (§40).
func TestP0d3_PerformanceTargets(t *testing.T) {
	if raceEnabled || testing.Short() {
		t.Skip("skipping latency p95 target under -race or -short mode")
	}
	subj := sampleSubject()
	digest := ComputeApprovalSubjectDigest(subj)
	cfg := policy.BuiltinDefaultPolicy()
	cfg.PrivilegedApprovers = []policy.PrivilegedApprover{{UserID: 202, Login: "sec-lead"}}
	ctx := sampleContext()
	reqs := []policy.ApprovalRequirement{
		{RequirementID: "req-0001", Decision: policy.DecisionReview},
		{RequirementID: "req-0002", Decision: policy.DecisionBlock, ReasonRequired: true},
	}
	rev := []ReviewRecord{{
		ReviewID: 1, State: ReviewStateApproved, CommitID: subj.CandidateHeadCommit,
		ReviewerID: 202, ReviewerLogin: "sec-lead", ReviewerType: "User",
		ReviewerPermission: "admin",
		Body:               fmt.Sprintf("GOORT-APPROVAL:\n  subjectDigest: %s\n  requirements: [req-0001, req-0002]\n  reason: Approved", digest),
		SubmittedAt:        time.Now().UTC(),
	}}

	const warmIters = 100
	for range 10 {
		_ = ResolveApprovals(subj, reqs, cfg, ctx, rev)
	}
	approvalSamples := make([]time.Duration, warmIters)
	for i := range warmIters {
		t0 := time.Now()
		ev := ResolveApprovals(subj, reqs, cfg, ctx, rev)
		approvalSamples[i] = time.Since(t0)
		if ev.Status != CheckPass {
			t.Fatalf("expected CheckPass, got %+v", ev)
		}
	}
	appMin, appP50, approvalP95, appMax := percentileStats(approvalSamples)
	if approvalP95 > 10*time.Millisecond {
		t.Fatalf("Approval+Gate p95 %v exceeded 10ms target", approvalP95)
	}

	// Fresh AGC + Local Gate on Medium fixture
	toolsRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	candWorkspace := filepath.Join(toolsRoot, "testdata", "mediumapp")
	res := agc.Analyze(toolsRoot, []string{"./testdata/mediumapp/..."}, nil)
	if res.LoadErr != nil || res.ExitCode() != 0 {
		t.Fatalf("mediumapp Analyze failed: %v", res.LoadErr)
	}
	snapSet, err := contracts.BuildSnapshotSet(res)
	if err != nil {
		t.Fatal(err)
	}
	tmp := t.TempDir()
	baseDir := filepath.Join(tmp, "base")
	candSnapDir := filepath.Join(tmp, "cand")
	if _, err := contracts.WriteSnapshotDir(baseDir, snapSet); err != nil {
		t.Fatal(err)
	}
	if _, err := contracts.WriteSnapshotDir(candSnapDir, snapSet); err != nil {
		t.Fatal(err)
	}

	verifier := ResolveVerifierIdentity("bench-sha", "bench")
	pc := ProtectedContext{
		SchemaVersion:       ProtectedContextSchemaVersion,
		ExecutionContext:    "local_simulation",
		Repository:          "org/mediumapp",
		RepositoryNumericID: 1001,
		PullRequestNumber:   1,
		PullRequestAuthorID: 101,
		TargetBranch:        "main",
		ApprovedBaseCommit:  "base-1",
		CandidateHeadCommit: "head-2",
	}
	gateReq := GateRequest{
		Context:               pc,
		Verifier:              verifier,
		BaseContractsDir:      baseDir,
		PolicyPath:            "builtin",
		CandidateDir:          candWorkspace,
		CandidateSnapshotsDir: candSnapDir,
		Provider:              StaticMemoryProvider{},
	}

	for range 5 {
		_, _ = EvaluateGate(t.Context(), gateReq)
	}
	gateSamples := make([]time.Duration, warmIters)
	for i := range warmIters {
		t0 := time.Now()
		rep, code := EvaluateGate(t.Context(), gateReq)
		gateSamples[i] = time.Since(t0)
		if code != 0 || rep.FinalDecision != GatePass {
			t.Fatalf("expected GatePass, got code=%d dec=%s err=%s", code, rep.FinalDecision, rep.Error)
		}
	}
	gateMin, gateP50, freshGateP95, gateMax := percentileStats(gateSamples)
	if freshGateP95 > 500*time.Millisecond {
		t.Fatalf("Fresh Local Gate Medium p95 %v exceeded 500ms target", freshGateP95)
	}

	t.Logf("ApprovalPlusGate(N=%d,min=%v,p50=%v,p95=%v,max=%v,target<=10ms) FreshLocalGate_Medium(N=%d,min=%v,p50=%v,p95=%v,max=%v,target<=500ms)",
		warmIters, appMin, appP50, approvalP95, appMax, warmIters, gateMin, gateP50, freshGateP95, gateMax)
}
