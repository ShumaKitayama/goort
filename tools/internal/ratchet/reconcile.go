package ratchet

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// ReconcileRequest configures local Trust Tier 0 three-way reconciliation.
type ReconcileRequest struct {
	Dir          string
	Patterns     []string
	BuildFlags   []string
	BaseDir      string
	CandidateDir string
	PolicyPath   string // "" or "builtin" uses BuiltinDefaultPolicy
	Bootstrap    bool
}

// ReconciliationStatus records which local verification checks ran (and explicitly marks
// baseline authenticity and verifier independence as unverified in Trust Tier 0).
type ReconciliationStatus struct {
	BaselineContentValidated     bool `json:"baselineContentValidated"`
	CandidateRegenerated         bool `json:"candidateRegenerated"`
	CandidateSnapshotMatched     bool `json:"candidateSnapshotMatched"`
	PolicyEvaluated              bool `json:"policyEvaluated"`
	BaselineAuthenticityVerified bool `json:"baselineAuthenticityVerified"`
	VerifierIndependenceVerified bool `json:"verifierIndependenceVerified"`
}

// RatchetDigests bundles all binding digests required for future P0d-3 approval tuples.
type RatchetDigests struct {
	BaselineAggregateDigest  string `json:"baselineAggregateDigest,omitempty"`
	CandidateAggregateDigest string `json:"candidateAggregateDigest,omitempty"`
	ChangeSetDigest          string `json:"changeSetDigest,omitempty"`
	PolicyDigest             string `json:"policyDigest,omitempty"`
	BuildContextDigest       string `json:"buildContextDigest,omitempty"`
	EvalSemanticsVersion     string `json:"evalSemanticsVersion"`
}

// RatchetResult is the structured output of P0d-2 Contract Ratchet evaluation.
type RatchetResult struct {
	EvaluationState      string                       `json:"evaluationState"`
	Validity             string                       `json:"validity"`
	Decision             policy.Decision              `json:"decision"`
	ApprovalState        policy.ApprovalState         `json:"approvalState"`
	TrustTier            int                          `json:"trustTier"`
	Bootstrap            bool                         `json:"bootstrap,omitzero"`
	PolicySource         string                       `json:"policySource"`
	Axes                 policy.AxisSummary           `json:"axes"`
	Findings             []policy.Finding             `json:"findings"`
	ApprovalRequirements []policy.ApprovalRequirement `json:"approvalRequirements"`
	Reconciliation       ReconciliationStatus         `json:"reconciliation"`
	Digests              RatchetDigests               `json:"digests"`
	Error                string                       `json:"error,omitempty"`
}

// EvaluateLocalRatchet executes 3-way reconciliation:
// Baseline Snapshot <-> Fresh AGC Candidate <-> Saved Candidate Snapshot, then evaluates Policy.
func EvaluateLocalRatchet(ctx context.Context, req ReconcileRequest) (RatchetResult, agc.CheckResult, int) {
	if req.CandidateDir == "" {
		req.CandidateDir = filepath.Join(req.Dir, ".goort", "contracts")
	}

	out := RatchetResult{
		EvaluationState:      "COMPLETED",
		Validity:             "INVALID",
		Decision:             policy.DecisionInvalid,
		ApprovalState:        policy.ApprovalNotEvaluated,
		TrustTier:            0,
		Bootstrap:            req.Bootstrap,
		PolicySource:         "builtin",
		Axes:                 policy.AxisSummary{Security: policy.DecisionNotApplicable, Compatibility: policy.DecisionNotApplicable, Privacy: policy.DecisionNotApplicable, Reliability: policy.DecisionNotApplicable},
		Findings:             []policy.Finding{},
		ApprovalRequirements: []policy.ApprovalRequirement{},
		Digests:              RatchetDigests{EvalSemanticsVersion: policy.PolicyEvalSemanticsVersion},
	}

	// 1. Load Policy
	cfg := policy.BuiltinDefaultPolicy()
	if req.PolicyPath != "" && req.PolicyPath != "builtin" {
		loaded, err := policy.LoadPolicyFile(req.PolicyPath)
		if err != nil {
			out.PolicySource = "file"
			out.Error = fmt.Sprintf("invalid policy file: %v", err)
			return out, agc.CheckResult{}, 1
		}
		cfg = loaded
		out.PolicySource = "file"
	}
	out.Digests.PolicyDigest = policy.ComputePolicyDigest(cfg)

	// 2. Fresh AGC (NoCache: true) over full workspace
	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:        req.Dir,
		Patterns:   req.Patterns,
		BuildFlags: req.BuildFlags,
		NoCache:    true,
	})
	if chk.Analysis.LoadErr != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			out.EvaluationState = "CANCELLED"
			out.Error = chk.Analysis.LoadErr.Error()
			return out, chk, 130
		}
		out.EvaluationState = "ERROR"
		out.Error = chk.Analysis.LoadErr.Error()
		return out, chk, 2
	}

	if bc, err := agc.ResolveBuildContext(req.Dir, req.Patterns, req.BuildFlags); err == nil {
		out.Digests.BuildContextDigest = bc.Digest()
	}

	freshSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		out.Error = err.Error()
		return out, chk, 1
	}
	out.Reconciliation.CandidateRegenerated = true

	// 3. Load & verify Candidate Snapshot matches Fresh AGC
	candSet, err := contracts.LoadSnapshotDir(req.CandidateDir)
	if err != nil {
		out.Error = fmt.Sprintf("candidate snapshot invalid: %v", err)
		return out, chk, 1
	}
	if len(candSet.NonCanonicalFiles) > 0 {
		out.Error = fmt.Sprintf("candidate snapshot contains non-canonical formatting: %v", candSet.NonCanonicalFiles)
		return out, chk, 1
	}
	if candSet.AggregateDigest != freshSet.AggregateDigest {
		out.Error = fmt.Sprintf("candidate snapshot out of sync with Go source (snapshot=%s fresh=%s); run 'goort snapshot --write'", candSet.AggregateDigest, freshSet.AggregateDigest)
		return out, chk, 1
	}
	out.Reconciliation.CandidateSnapshotMatched = true
	out.Digests.CandidateAggregateDigest = candSet.AggregateDigest

	// 4. Load Baseline (or handle explicit Bootstrap)
	var baseSet contracts.SnapshotSet
	if req.Bootstrap {
		if req.BaseDir != "" {
			hasExisting := false
			_ = filepath.WalkDir(req.BaseDir, func(_ string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
					hasExisting = true
					return fs.SkipAll
				}
				return nil
			})
			if hasExisting {
				out.Error = fmt.Sprintf("bootstrap refused: baseline contracts already exist in %s", req.BaseDir)
				return out, chk, 1
			}
		}
		baseSet = contracts.SnapshotSet{
			AggregateDigest: contracts.ComputeAggregateDigest(nil, nil),
		}
	} else {
		if req.BaseDir == "" {
			out.Error = "--base=<baseline-contracts-dir> is required (or pass --bootstrap for initial contract establishment)"
			return out, chk, 2
		}
		b, err := contracts.LoadSnapshotDir(req.BaseDir)
		if err != nil {
			out.Error = fmt.Sprintf("baseline snapshot invalid: %v", err)
			return out, chk, 1
		}
		baseSet = b
		out.Reconciliation.BaselineContentValidated = true
	}
	out.Digests.BaselineAggregateDigest = baseSet.AggregateDigest

	// 5. Semantic Diff + Policy Evaluation
	diff := contracts.DiffSnapshotSets(baseSet, candSet)
	out.Digests.ChangeSetDigest = diff.ChangeSetDigest

	polRes := policy.Evaluate(diff, cfg, out.PolicySource)
	out.Reconciliation.PolicyEvaluated = true
	out.Validity = polRes.Validity
	out.Decision = polRes.Decision
	out.ApprovalState = polRes.ApprovalState
	out.Axes = polRes.Axes
	out.Findings = polRes.Findings
	out.ApprovalRequirements = polRes.ApprovalRequirements

	// Explicit Bootstrap requires human review (at least REVIEW) and never auto-PASSes.
	if req.Bootstrap && out.Validity == "VALID" && out.Decision == policy.DecisionPass {
		out.Decision = policy.DecisionReview
		out.ApprovalState = policy.ApprovalRequired
	}

	if out.Validity == "VALID" && out.Decision == policy.DecisionPass {
		return out, chk, 0
	}
	return out, chk, 1
}
