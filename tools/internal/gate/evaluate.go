package gate

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"go/build"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// GateRequest configures a full P0d-3 Gate evaluation.
type GateRequest struct {
	Context               ProtectedContext
	Verifier              VerifierIdentity
	BaseContractsDir      string
	PolicyPath            string // "" or "builtin" uses BuiltinDefaultPolicy; never read from Candidate
	CandidateDir          string
	CandidateSnapshotsDir string
	Provider              ReviewProvider
	Evidence              []VerificationEvidence
	EvidenceHMACKey       []byte
	ExpectedGateAppID     int64
	Now                   func() time.Time
}

// EvaluateGate executes the complete Outer Harness Gate pipeline (§26–§28).
func EvaluateGate(ctx context.Context, req GateRequest) (VerificationReport, int) {
	verifier := req.Verifier
	if verifier.IdentityDigest == "" {
		verifier = ResolveVerifierIdentity("", "")
	}

	report := VerificationReport{
		ProtocolVersion:       "0.1",
		VerificationReportVer: VerificationReportVersion,
		ExecutionContext:      req.Context.ExecutionContext,
		RepositoryIdentity:    req.Context.Repository,
		PullRequestIdentity:   FormatPullRequestIdentity(req.Context.PullRequestNumber),
		BaseCommit:            req.Context.ApprovedBaseCommit,
		CandidateHead:         req.Context.CandidateHeadCommit,
		IntegrationCommit:     req.Context.IntegrationCommit,
		VerifierIdentity:      verifier,
		RatchetDecision:       policy.DecisionInvalid,
		RatchetValidity:       "INVALID",
		Stages: StageStatuses{
			StaticAnalysis:         CheckNotRun,
			SnapshotReconciliation: CheckNotRun,
			PolicyEvaluation:       CheckNotRun,
			ApprovalVerification:   CheckNotRun,
			RuntimeRegistryParity:  CheckNotRun,
			IndependentTests:       CheckNotRun,
			FinalGateDecision:      CheckFail,
		},
		ApprovalRequirements:    []policy.ApprovalRequirement{},
		UnsatisfiedRequirements: []string{},
		FinalDecision:           GateInvalid,
		EnforcementLevel:        EnforcementLocalSimulation,
		TrustTier:               TrustTierLocalUnverified,
		NextAction:              string(agc.ActionFix),
	}

	// 1. Validate ProtectedContext
	if err := ValidateProtectedContext(req.Context); err != nil {
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("invalid protected context: %v", err)
		return report, 2
	}
	if strings.TrimSpace(req.CandidateDir) == "" {
		report.FinalDecision = GateError
		report.Error = "candidateDir is required"
		return report, 2
	}
	if req.CandidateSnapshotsDir == "" {
		req.CandidateSnapshotsDir = filepath.Join(req.CandidateDir, ".goort", "contracts")
	}

	// 2. Check Candidate go.mod for escaping local replace directives
	if err := CheckCandidateGoMod(req.CandidateDir); err != nil {
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("candidate build isolation failed: %v", err)
		return report, 1
	}

	// 3. Compute Evaluated Candidate Tree Digest before analysis
	treeBefore, err := ComputeTreeDigest(req.CandidateDir)
	if err != nil {
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("compute candidate tree digest: %v", err)
		return report, 2
	}
	if req.Context.EvaluatedTreeDigest != "" && req.Context.EvaluatedTreeDigest != treeBefore {
		report.EvaluatedTree = treeBefore
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("candidate tree digest mismatch: context=%s actual=%s", req.Context.EvaluatedTreeDigest, treeBefore)
		return report, 1
	}
	report.EvaluatedTree = treeBefore

	// 4. Load Protected Policy (never from Candidate)
	cfg := policy.BuiltinDefaultPolicy()
	polSource := "builtin"
	if req.PolicyPath != "" && req.PolicyPath != "builtin" {
		loaded, err := policy.LoadPolicyFile(req.PolicyPath)
		if err != nil {
			report.FinalDecision = GateInvalid
			report.Error = fmt.Sprintf("invalid protected policy: %v", err)
			return report, 1
		}
		cfg = loaded
		polSource = "file"
	}
	report.PolicyDigest = policy.ComputePolicyDigest(cfg)

	// 5. Build flags from ProtectedContext only (never Candidate-supplied)
	buildFlags := buildFlagsFromSpec(req.Context.BuildContext)

	// 6. Fresh Static Analysis (NoCache: true, full scope "./...", isolated env A09)
	isoDir, isoErr := os.MkdirTemp("", "goort-gate-iso-*")
	if isoErr != nil {
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("create isolation directory: %v", isoErr)
		return report, 2
	}
	defer func() { _ = os.RemoveAll(isoDir) }()

	goPath := filepath.Join(isoDir, "gopath")
	homeDir := filepath.Join(isoDir, "home")
	tmpDir := filepath.Join(isoDir, "tmp")
	goCache := os.Getenv("GOCACHE")
	if goCache == "" {
		if userCache, err := os.UserCacheDir(); err == nil && userCache != "" {
			goCache = filepath.Join(userCache, "go-build")
		} else {
			goCache = filepath.Join(isoDir, "gocache")
		}
	}
	goModCache := cmp.Or(os.Getenv("GOMODCACHE"), filepath.Join(build.Default.GOPATH, "pkg", "mod"))
	for _, d := range []string{goPath, homeDir, tmpDir, goCache} {
		_ = os.MkdirAll(d, 0o755)
	}
	isolatedEnv, envErr := BuildIsolatedEnv(IsolationConfig{
		GoCache:    goCache,
		GoModCache: goModCache,
		GoPath:     goPath,
		Home:       homeDir,
		TmpDir:     tmpDir,
		Path:       cmp.Or(os.Getenv("PATH"), "/usr/local/go/bin:/usr/bin:/bin"),
		BuildCtx:   req.Context.BuildContext,
	})
	if envErr != nil {
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("build isolated env: %v", envErr)
		return report, 1
	}

	bc, err := agc.ResolveBuildContextWithEnv(req.CandidateDir, []string{"./..."}, buildFlags, isolatedEnv)
	if err != nil {
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("resolve isolated build context: %v", err)
		return report, 2
	}
	report.BuildContextDigest = bc.Digest()

	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:        req.CandidateDir,
		Patterns:   []string{"./..."},
		BuildFlags: buildFlags,
		NoCache:    true,
		Env:        isolatedEnv,
	})
	if chk.Analysis.LoadErr != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			report.FinalDecision = GateCancelled
			report.Error = chk.Analysis.LoadErr.Error()
			return report, 130
		}
		report.FinalDecision = GateError
		report.Error = chk.Analysis.LoadErr.Error()
		return report, 2
	}

	// Re-check Candidate Tree Digest after analysis to catch mid-analysis tampering
	treeAfter, err := ComputeTreeDigest(req.CandidateDir)
	if err != nil {
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("re-verify candidate tree digest: %v", err)
		return report, 2
	}
	if treeAfter != treeBefore {
		report.FinalDecision = GateInvalid
		report.Error = "candidate tree mutated during static analysis"
		return report, 1
	}

	if chk.Analysis.ExitCode() != 0 {
		report.Stages.StaticAnalysis = CheckFail
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("fresh static analysis failed (exit=%d diagnostics=%d)", chk.Analysis.ExitCode(), len(chk.Analysis.Graph.Diagnostics))
		return report, 1
	}
	report.Stages.StaticAnalysis = CheckPass

	// 7. Three-Way Snapshot Reconciliation
	freshSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		report.Stages.SnapshotReconciliation = CheckFail
		report.FinalDecision = GateInvalid
		report.Error = err.Error()
		return report, 1
	}
	report.Reconciliation.CandidateRegenerated = true

	candSet, err := contracts.LoadSnapshotDir(req.CandidateSnapshotsDir)
	if err != nil {
		report.Stages.SnapshotReconciliation = CheckFail
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("candidate snapshot invalid: %v", err)
		return report, 1
	}
	if len(candSet.NonCanonicalFiles) > 0 {
		report.Stages.SnapshotReconciliation = CheckFail
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("candidate snapshot contains non-canonical formatting: %v", candSet.NonCanonicalFiles)
		return report, 1
	}
	if candSet.AggregateDigest != freshSet.AggregateDigest {
		report.Stages.SnapshotReconciliation = CheckFail
		report.FinalDecision = GateInvalid
		report.Error = fmt.Sprintf("candidate snapshot out of sync with Go source (snapshot=%s fresh=%s)", candSet.AggregateDigest, freshSet.AggregateDigest)
		return report, 1
	}
	report.Reconciliation.CandidateSnapshotMatched = true
	report.CandidateDigest = candSet.AggregateDigest

	// Load Approved Baseline (or controlled Bootstrap)
	var baseSet contracts.SnapshotSet
	if req.Context.AllowBootstrap {
		if hasExistingSnapshots(req.BaseContractsDir) {
			report.Stages.SnapshotReconciliation = CheckFail
			report.FinalDecision = GateInvalid
			report.Error = fmt.Sprintf("bootstrap refused: baseline contracts already exist in %s", req.BaseContractsDir)
			return report, 1
		}
		baseSet = contracts.SnapshotSet{AggregateDigest: contracts.ComputeAggregateDigest(nil, nil)}
	} else {
		if strings.TrimSpace(req.BaseContractsDir) == "" {
			report.FinalDecision = GateError
			report.Error = "baseContractsDir is required when allowBootstrap is false"
			return report, 2
		}
		b, err := contracts.LoadSnapshotDir(req.BaseContractsDir)
		if err != nil {
			report.Stages.SnapshotReconciliation = CheckFail
			report.FinalDecision = GateInvalid
			report.Error = fmt.Sprintf("baseline snapshot invalid: %v", err)
			return report, 1
		}
		baseSet = b
		report.Reconciliation.BaselineContentValidated = true
	}
	report.BaselineDigest = baseSet.AggregateDigest
	report.Stages.SnapshotReconciliation = CheckPass

	// 8. Semantic Diff + Policy Evaluation
	diff := contracts.DiffSnapshotSets(baseSet, candSet)
	report.ChangeSetDigest = diff.ChangeSetDigest

	polRes := policy.Evaluate(diff, cfg, polSource)
	report.Reconciliation.PolicyEvaluated = true
	report.RatchetValidity = polRes.Validity
	report.RatchetDecision = polRes.Decision
	report.ApprovalState = polRes.ApprovalState
	report.ApprovalRequirements = polRes.ApprovalRequirements
	if polRes.Validity != "VALID" || polRes.Decision == policy.DecisionInvalid {
		report.Stages.PolicyEvaluation = CheckFail
	} else {
		report.Stages.PolicyEvaluation = CheckPass
	}

	// 9. Build Canonical ApprovalSubject (17 fields)
	reqVerifications := mergeStringSets(req.Context.RequiredVerifications, cfg.RequiredVerifications)
	report.RequiredVerificationSet = reqVerifications
	if err := policy.ValidateRequiredVerifications(reqVerifications); err != nil {
		report.FinalDecision = GateInvalid
		report.Stages.FinalGateDecision = CheckFail
		report.Error = err.Error()
		return report, 1
	}
	reqVerifDigest := ComputeRequiredVerificationSetDigest(reqVerifications)

	reqIDs := make([]string, 0, len(polRes.ApprovalRequirements))
	for _, ar := range polRes.ApprovalRequirements {
		reqIDs = append(reqIDs, ar.RequirementID)
	}
	if req.Context.AllowBootstrap && len(reqIDs) == 0 && polRes.Decision == policy.DecisionPass {
		// Bootstrap always requires explicit human review
		polRes.Decision = policy.DecisionReview
		polRes.ApprovalState = policy.ApprovalRequired
		report.RatchetDecision = policy.DecisionReview
		report.ApprovalState = policy.ApprovalRequired
		bootReq := policy.ApprovalRequirement{
			RequirementID:  "req-bootstrap",
			Decision:       policy.DecisionReview,
			RuleID:         "GOORT-RATCHET-BOOTSTRAP",
			ApprovalType:   "human_review",
			ReasonRequired: false,
		}
		polRes.ApprovalRequirements = append(polRes.ApprovalRequirements, bootReq)
		report.ApprovalRequirements = polRes.ApprovalRequirements
		reqIDs = append(reqIDs, bootReq.RequirementID)
	}

	subject := ApprovalSubject{
		SchemaVersion:                 ApprovalSubjectSchemaVersion,
		RepositoryIdentity:            req.Context.Repository,
		RepositoryNumericID:           req.Context.RepositoryNumericID,
		PullRequestIdentity:           FormatPullRequestIdentity(req.Context.PullRequestNumber),
		TargetBranch:                  req.Context.TargetBranch,
		ApprovedBaseCommit:            req.Context.ApprovedBaseCommit,
		CandidateHeadCommit:           req.Context.CandidateHeadCommit,
		EvaluatedCandidateTreeDigest:  treeAfter,
		BaselineAggregateDigest:       baseSet.AggregateDigest,
		CandidateAggregateDigest:      candSet.AggregateDigest,
		ChangeSetDigest:               diff.ChangeSetDigest,
		PolicyDigest:                  report.PolicyDigest,
		BuildContextDigest:            report.BuildContextDigest,
		TrustedVerifierIdentity:       verifier.IdentityDigest,
		EvalSemanticsVersion:          policy.PolicyEvalSemanticsVersion,
		RequiredVerificationSetDigest: reqVerifDigest,
		ApprovalRequirements:          normalizeStringSet(reqIDs),
	}
	report.ApprovalSubject = subject
	report.ApprovalSubjectDigest = ComputeApprovalSubjectDigest(subject)

	// 10. Fetch Reviews & Resolve Approvals
	prov := req.Provider
	if prov == nil {
		prov = LocalSimulationProvider{}
	}
	reviews, provMeta, err := prov.FetchReviews(ctx, req.Context)
	if err != nil {
		report.Stages.ApprovalVerification = CheckFail
		report.FinalDecision = GateError
		report.Error = fmt.Sprintf("fetch reviews failed: %v", err)
		return report, 2
	}
	if provMeta.ProtectionProof == nil && req.Context.ExecutionContext == "ci_controller" {
		if pv, ok := prov.(ProtectionVerifier); ok {
			proof, pErr := pv.FetchProtectionProof(ctx, req.Context)
			if pErr != nil {
				provMeta.ProtectionProof = &ProtectionProof{
					Source:    "github_api_error",
					Branch:    req.Context.TargetBranch,
					Protected: false,
				}
			} else {
				provMeta.ProtectionProof = &proof
			}
		}
	}
	appEval := ResolveApprovals(subject, polRes.ApprovalRequirements, cfg, req.Context, reviews)
	if provMeta.Simulated {
		appEval.Simulated = true
	}
	report.ApprovalDetails = appEval
	report.UnsatisfiedRequirements = appEval.UnsatisfiedRequirements
	report.Stages.ApprovalVerification = appEval.Status

	// 11. Determine Trust Tier & Enforcement Level (never self-attested!)
	enforcement, tier, missing := determineTrustAndEnforcement(req.Context, provMeta, req.ExpectedGateAppID)
	report.EnforcementLevel = enforcement
	report.TrustTier = tier
	report.MissingProtections = missing
	report.Reconciliation.VerifierIndependenceVerified = tier >= TrustTierProtectedCI
	if !req.Context.AllowBootstrap {
		report.Reconciliation.BaselineAuthenticityVerified = tier >= TrustTierProtectedCI
	}
	report.AssuranceScope = buildAssuranceScope(tier, enforcement)

	// 12. Evaluate Verification Evidence (Registry Parity + Independent Tests)
	nowFn := req.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	now := nowFn()
	requireSigned := tier >= TrustTierProtectedCI || len(req.EvidenceHMACKey) > 0
	report.Evidence = req.Evidence
	report.Stages.RuntimeRegistryParity = resolveEvidenceStatus("runtime_registry_parity", req.Evidence, subject, verifier, req.EvidenceHMACKey, now, requireSigned)
	report.Stages.IndependentTests = resolveEvidenceStatus("independent_tests", req.Evidence, subject, verifier, req.EvidenceHMACKey, now, requireSigned)

	// 13. Final Gate Decision (NEVER overwrites RatchetDecision)
	if polRes.Validity != "VALID" || polRes.Decision == policy.DecisionInvalid {
		report.FinalDecision = GateInvalid
		report.Stages.FinalGateDecision = CheckFail
		report.NextAction = string(agc.ActionFix)
		return report, 1
	}

	rejectedReasons := make([]string, 0)
	if appEval.Status != CheckPass {
		rejectedReasons = append(rejectedReasons, "approval requirements unsatisfied")
	}
	for _, rv := range reqVerifications {
		switch rv {
		case "runtime_registry_parity":
			if report.Stages.RuntimeRegistryParity != CheckPass {
				rejectedReasons = append(rejectedReasons, fmt.Sprintf("required verification runtime_registry_parity is %s", report.Stages.RuntimeRegistryParity))
			}
		case "independent_tests":
			if report.Stages.IndependentTests != CheckPass {
				rejectedReasons = append(rejectedReasons, fmt.Sprintf("required verification independent_tests is %s", report.Stages.IndependentTests))
			}
		}
	}
	if req.Context.RequestedEnforcementLevel != "" &&
		req.Context.RequestedEnforcementLevel != EnforcementLocalSimulation &&
		enforcement != req.Context.RequestedEnforcementLevel {
		rejectedReasons = append(rejectedReasons, fmt.Sprintf("requested enforcement level %s not met (actual: %s)", req.Context.RequestedEnforcementLevel, enforcement))
	}

	if len(rejectedReasons) > 0 {
		report.FinalDecision = GateRejected
		report.Stages.FinalGateDecision = CheckFail
		report.NextAction = string(agc.ActionEscalateToHuman)
		report.Error = strings.Join(rejectedReasons, "; ")
		return report, 1
	}

	report.FinalDecision = GatePass
	report.Stages.FinalGateDecision = CheckPass
	report.NextAction = string(agc.ActionNone)
	return report, 0
}

func resolveEvidenceStatus(checkID string, evidence []VerificationEvidence, subject ApprovalSubject, verifier VerifierIdentity, hmacKey []byte, now time.Time, requireSigned bool) CheckStatus {
	for _, ev := range evidence {
		if ev.CheckID != checkID {
			continue
		}
		// Reject evidence bound to a different tree, base commit, verifier, or build context (§25)
		if ev.EvaluatedTree != subject.EvaluatedCandidateTreeDigest ||
			ev.BaseCommit != subject.ApprovedBaseCommit ||
			ev.VerifierIdentity != verifier.IdentityDigest ||
			ev.BuildContextDigest != subject.BuildContextDigest {
			return CheckFail
		}
		if err := VerifyEvidence(ev, hmacKey, now, requireSigned); err != nil {
			return CheckFail
		}
		switch ev.Status {
		case CheckPass, CheckFail, CheckNotRun, CheckBlocked, CheckSkipped:
			return ev.Status
		default:
			return CheckFail
		}
	}
	return CheckNotRun
}

func determineTrustAndEnforcement(pc ProtectedContext, meta ProviderMetadata, expectedGateAppID int64) (EnforcementLevel, TrustTier, []string) {
	if pc.ExecutionContext == "local_simulation" || meta.Simulated {
		return EnforcementLocalSimulation, TrustTierLocalUnverified, []string{
			"running in local_simulation mode",
			"GitHub Rulesets/Branch Protection not active",
			"OS/container isolation not enforced",
		}
	}
	if meta.ProviderKind != ProviderKindGitHubAPI {
		return EnforcementCIUnverifiedProtection, TrustTierLocalUnverified, []string{
			"GitHub API provider required for Tier 1 trust",
		}
	}
	if pc.RequestedEnforcementLevel == EnforcementCIUnverifiedProtection {
		return EnforcementCIUnverifiedProtection, TrustTierLocalUnverified, []string{
			"controller requested unverified CI enforcement",
		}
	}
	proof := meta.ProtectionProof
	if !meta.PRVerified || proof == nil || proof.Branch != pc.TargetBranch ||
		!proof.Protected || !proof.RequireApprovingReviews || expectedGateAppID <= 0 ||
		!slices.Contains(proof.GateAppIDs, expectedGateAppID) {
		return EnforcementCIUnverifiedProtection, TrustTierLocalUnverified, []string{
			"GitHub API proof must verify the PR, branch, required reviews, and GOort check publisher",
		}
	}
	return EnforcementCIProtectedBasic, TrustTierProtectedCI, nil
}

func buildAssuranceScope(tier TrustTier, lvl EnforcementLevel) []string {
	scope := []string{
		"fresh_agc_no_cache",
		"three_way_snapshot_reconciliation",
		"policy_safety_floors",
		"approval_subject_17_field_binding",
	}
	if tier >= TrustTierProtectedCI {
		scope = append(scope, "github_api_review_and_permission_verified", string(lvl))
	} else {
		scope = append(scope, "trust_tier_0_simulation_only")
	}
	return scope
}

func buildFlagsFromSpec(bc BuildContextSpec) []string {
	var flags []string
	flags = append(flags, bc.BuildFlags...)
	if len(bc.BuildTags) > 0 {
		flags = append(flags, "-tags="+strings.Join(bc.BuildTags, ","))
	}
	return flags
}

func mergeStringSets(a, b []string) []string {
	combined := make([]string, 0, len(a)+len(b))
	combined = append(combined, a...)
	combined = append(combined, b...)
	return normalizeStringSet(combined)
}

func hasExistingSnapshots(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	found := false
	_ = filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".json") {
			found = true
			return fs.SkipAll
		}
		return nil
	})
	return found
}

var _ = slices.Contains[[]string, string]
