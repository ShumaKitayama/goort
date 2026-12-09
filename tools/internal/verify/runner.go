package verify

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/gate"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/openapicompat"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/ratchet"
	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
)

type runState struct {
	req       Request
	absDir    string
	runner    CommandRunner
	plan      Plan
	mu        sync.Mutex
	results   map[string]StageResult
	diags     []DiagnosticItem
	affected  []AffectedOperation
	ratchet   RatchetSummary
	limits    []string
	chk       agc.CheckResult
	hasCheck  bool
	candSet   contracts.SnapshotSet
	hasSet    bool
	agcReport *agc.ExecutionReport
}

// Run executes the unified verification harness in Fast or Full mode (§4–§10).
func Run(ctx context.Context, req Request) (VerificationReport, int) {
	totalStart := time.Now()
	mode := req.Mode
	report := VerificationReport{
		ProtocolVersion:    protocol.ProtocolVersion,
		ReportVersion:      ReportVersion,
		VerificationMode:   mode,
		Diagnostics:        []DiagnosticItem{},
		AffectedOperations: []AffectedOperation{},
		NextActions:        []NextActionItem{},
		Limitations:        []string{},
		TrustTier:          0, // §9/D01: Local harness is strictly Trust Tier 0; never self-promotes.
		RatchetDecision: RatchetSummary{
			Validity: "NOT_EVALUATED",
			Decision: policy.DecisionNotApplicable,
		},
	}

	absDir, err := filepath.Abs(cmp.Or(strings.TrimSpace(req.Dir), "."))
	if err != nil {
		report.OverallStatus = "ERROR"
		report.ExitCode = 2
		report.Error = RedactSecrets(fmt.Sprintf("resolve workspace dir: %v", err))
		return report, 2
	}
	report.SourceIdentity.Dir = absDir

	if mode != ModeFast && mode != ModeFull {
		report.OverallStatus = "ERROR"
		report.ExitCode = 2
		report.Error = fmt.Sprintf("verification mode required (--fast or --full); got %q", mode)
		return report, 2
	}
	if mode == ModeFull && len(req.Patterns) > 0 && !(len(req.Patterns) == 1 && req.Patterns[0] == "./...") {
		report.OverallStatus = "ERROR"
		report.ExitCode = 2
		report.Error = "full verification requires full-module evaluation (./...); package pattern filtering is forbidden"
		return report, 2
	}

	plan, err := BuildPlan(req)
	if err != nil {
		report.OverallStatus = "ERROR"
		report.ExitCode = 2
		report.Error = RedactSecrets(err.Error())
		return report, 2
	}
	report.Plan = plan

	timeout := req.Timeout
	if timeout <= 0 {
		if mode == ModeFast {
			timeout = DefaultFastTimeout
		} else {
			timeout = DefaultFullTimeout
		}
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	preDigest, err := gate.ComputeTreeDigest(absDir)
	if err != nil {
		report.OverallStatus = "ERROR"
		report.ExitCode = 2
		report.Error = RedactSecrets(fmt.Sprintf("compute pre-verification tree digest: %v", err))
		return report, 2
	}
	report.SourceIdentity.PreTreeDigest = preDigest

	if req.AfterPreDigest != nil {
		if hookErr := req.AfterPreDigest(absDir); hookErr != nil {
			report.OverallStatus = "ERROR"
			report.ExitCode = 2
			report.Error = RedactSecrets(fmt.Sprintf("pre-digest hook: %v", hookErr))
			return report, 2
		}
	}

	runner := req.CmdRunner
	if runner == nil {
		runner = ExecCommandRunner{}
	}

	st := &runState{
		req:     req,
		absDir:  absDir,
		runner:  runner,
		plan:    plan,
		results: make(map[string]StageResult, len(plan.Stages)),
	}

	// Execute plan in topological waves; independent stages in the same wave run concurrently
	// unless req.Sequential is set (§6).
	st.executePlan(runCtx)

	postDigest, err := gate.ComputeTreeDigest(absDir)
	if err != nil {
		report.SourceIdentity.PostTreeDigest = ""
		st.addDiag(DiagnosticItem{
			SourceStage: "source_integrity",
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-DIGEST-ERR",
				Severity:      agc.SeverityError,
				Axis:          "reliability",
				Verdict:       agc.VerdictUnknown,
				Message:       RedactSecrets(fmt.Sprintf("failed to compute post-verification tree digest: %v", err)),
				Remediation:   "Ensure workspace contains no unreadable files or symlinks and retry.",
				NextAction:    agc.ActionRetryEnvironment,
			},
		})
	} else {
		report.SourceIdentity.PostTreeDigest = postDigest
		if postDigest != preDigest {
			report.SourceIdentity.SourceMutated = true
			st.addDiag(DiagnosticItem{
				SourceStage: "source_integrity",
				Diagnostic: agc.Diagnostic{
					SchemaVersion: agc.GraphVersion,
					RuleID:        "GOORT-VERIFY-MUTATED",
					Severity:      agc.SeverityError,
					Axis:          "reliability",
					Verdict:       agc.VerdictViolated,
					Message:       "workspace files changed during verification; results do not bind to a single immutable tree",
					Remediation:   "Stop concurrent edits and re-run `goort verify` on a clean tree.",
					NextAction:    agc.ActionRetryEnvironment,
				},
			})
		}
	}

	if bc, bcErr := agc.ResolveBuildContext(absDir, nil, req.BuildFlags); bcErr == nil {
		report.SourceIdentity.BuildContextDigest = bc.Digest()
	}

	report.StageResults = make([]StageResult, 0, len(plan.Order))
	for _, id := range plan.Order {
		report.StageResults = append(report.StageResults, st.results[id])
	}

	var eps []string
	if st.hasCheck {
		eps = st.chk.Entrypoints
	}
	if eps == nil {
		eps = []string{}
	}
	scopeKind := "fast_verification"
	if mode == ModeFull {
		scopeKind = "full_verification"
	}
	report.VerificationScope = ScopeSummary{
		Kind:        scopeKind,
		Mode:        mode,
		Entrypoints: eps,
		Filter:      req.Entrypoint,
		FullModule:  true,
	}

	report.RatchetDecision = st.ratchet
	report.Diagnostics = dedupeAndSortDiagnostics(st.diags)
	report.AffectedOperations = dedupeAndSortAffected(st.affected)
	report.Limitations = st.buildLimitations(mode)
	report.Execution = ExecutionSummary{
		Parallel:  !req.Sequential && mode == ModeFull,
		TotalMs:   float64(time.Since(totalStart).Nanoseconds()) / 1e6,
		AGCReport: st.agcReport,
	}

	overall, exitCode := synthesizeOutcome(ctx, runCtx, mode, report)
	report.OverallStatus = overall
	report.ExitCode = exitCode
	report.NextActions = buildNextActions(report.StageResults, report.Diagnostics, report.RatchetDecision, overall)
	return report, exitCode
}

func (st *runState) executePlan(ctx context.Context) {
	remaining := slices.Clone(st.plan.Stages)
	for len(remaining) > 0 {
		var wave []StageSpec
		var next []StageSpec
		for _, s := range remaining {
			depsReady := true
			for _, dep := range s.Dependencies {
				if _, ok := st.results[dep]; !ok {
					depsReady = false
					break
				}
			}
			if depsReady {
				wave = append(wave, s)
			} else {
				next = append(next, s)
			}
		}

		if st.req.Sequential || st.req.Mode == ModeFast || len(wave) <= 1 {
			for _, s := range wave {
				res := st.runStage(ctx, s)
				st.mu.Lock()
				st.results[s.StageID] = res
				st.mu.Unlock()
			}
		} else {
			var wg sync.WaitGroup
			for _, s := range wave {
				wg.Go(func() {
					res := st.runStage(ctx, s)
					st.mu.Lock()
					st.results[s.StageID] = res
					st.mu.Unlock()
				})
			}
			wg.Wait()
		}
		remaining = next
	}
}

func (st *runState) runStage(ctx context.Context, spec StageSpec) (res StageResult) {
	res = StageResult{
		StageID:       spec.StageID,
		Required:      spec.Required,
		Applicable:    spec.Applicable,
		ExecutionMode: spec.ExecutionMode,
		TrustBoundary: spec.TrustBoundary,
	}

	if ctx.Err() != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = "verification cancelled"
			return res
		}
		res.Status = StatusERROR
		res.Error = ctx.Err().Error()
		return res
	}

	if !spec.Applicable {
		if spec.Required {
			res.Status = StatusNOTRUN
			res.Summary = "required stage not configured"
			res.Error = fmt.Sprintf("required stage %s is not configured", spec.StageID)
			return res
		}
		res.Status = StatusNOTAPPLICABLE
		res.Summary = "stage not configured for this run"
		return res
	}

	st.mu.Lock()
	for _, dep := range spec.Dependencies {
		depRes, ok := st.results[dep]
		if !ok || depRes.Status != StatusPASS {
			st.mu.Unlock()
			res.Status = StatusBLOCKED
			res.Summary = fmt.Sprintf("blocked by dependency %s (%s)", dep, depRes.Status)
			return res
		}
	}
	st.mu.Unlock()

	if spec.TrustBoundary == TrustCandidateCodeExec && strings.EqualFold(strings.TrimSpace(st.req.CandidateTrust), "untrusted") && !st.req.IsolationVerified {
		res.Status = StatusBLOCKED
		res.Summary = "untrusted candidate execution refused without verified OS isolation"
		res.Error = "candidate code execution blocked: untrusted candidate without OS isolation"
		res.Limitations = append(res.Limitations, "Host environment variable sanitization is not OS isolation (§9).")
		st.addDiag(DiagnosticItem{
			SourceStage: spec.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-ISOLATION",
				Severity:      agc.SeverityError,
				Axis:          "security",
				Verdict:       agc.VerdictUnknown,
				Message:       res.Error,
				Remediation:   "Run untrusted candidates inside an isolated sandbox/container and mark isolation verified.",
				NextAction:    agc.ActionEscalateToHuman,
			},
		})
		return res
	}

	stageCtx := ctx
	var cancel context.CancelFunc = func() {}
	if spec.TimeoutDur > 0 {
		stageCtx, cancel = context.WithTimeout(ctx, spec.TimeoutDur)
	}
	defer cancel()

	start := time.Now()
	defer func() {
		res.DurationMs = float64(time.Since(start).Nanoseconds()) / 1e6
	}()

	switch spec.StageID {
	case StageAGCIncremental:
		return st.execAGC(stageCtx, res, st.req.NoCache)
	case StageAGCFresh:
		return st.execAGC(stageCtx, res, true)
	case StageStaticDiagnostics:
		return st.execStaticDiagnostics(res)
	case StageImpactAnalysis:
		return st.execImpactAnalysis(res)
	case StageContractEvalProvisional:
		return st.execProvisionalRatchet(res)
	case StageArtifactLocalCheck:
		return st.execArtifactLocalCheck(res)
	case StageSnapshotCheck:
		return st.execSnapshotCheck(res)
	case StageContractRatchet:
		return st.execContractRatchet(stageCtx, res)
	case StageOpenAPIDrift:
		return st.execOpenAPIDrift(res)
	case StageOpenAPICompat:
		return st.execOpenAPICompat(stageCtx, res)
	case StageSDKDrift:
		return st.execSDKDrift(stageCtx, res)
	case StageGoBuildVetTest:
		return st.execGoBuildVetTest(stageCtx, res)
	case StageTypeScriptTypecheck:
		return st.execTypeScriptTypecheck(stageCtx, res)
	case StageRuntimeRegistryParity:
		return st.execConfiguredCommand(stageCtx, res, st.req.ParityCmd)
	case StageRealHTTPE2E:
		return st.execConfiguredCommand(stageCtx, res, st.req.E2ECmd)
	case StageIndependentTests:
		return st.execConfiguredCommand(stageCtx, res, st.req.IndependentTestCmd)
	default:
		res.Status = StatusERROR
		res.Error = fmt.Sprintf("unhandled stageId %q", spec.StageID)
		return res
	}
}

func (st *runState) execAGC(ctx context.Context, res StageResult, noCache bool) StageResult {
	svc := agc.NewService()
	chk := svc.Check(ctx, agc.CommonRequest{
		Dir:           st.absDir,
		BuildFlags:    st.req.BuildFlags,
		NoCache:       noCache,
		MaxCacheBytes: st.req.MaxCacheBytes,
	})
	if chk.Analysis.LoadErr != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = "AGC analysis cancelled"
			return res
		}
		res.Status = StatusERROR
		res.Error = RedactSecrets(chk.Analysis.LoadErr.Error())
		return res
	}

	candSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	st.mu.Lock()
	st.chk = chk
	st.hasCheck = true
	st.agcReport = &chk.Report
	if err == nil {
		st.candSet = candSet
		st.hasSet = true
	}
	st.mu.Unlock()

	if err != nil {
		for _, d := range chk.Analysis.Graph.Diagnostics {
			d.Message = RedactSecrets(d.Message)
			d.Remediation = RedactSecrets(d.Remediation)
			st.addDiag(DiagnosticItem{
				SourceStage: res.StageID,
				Diagnostic:  d,
			})
		}
		if len(chk.Analysis.Graph.Diagnostics) == 0 {
			st.addDiag(DiagnosticItem{
				SourceStage: res.StageID,
				Diagnostic: agc.Diagnostic{
					SchemaVersion: agc.GraphVersion,
					RuleID:        "GOORT-VERIFY-SNAPSHOT-BUILD",
					Severity:      agc.SeverityError,
					Axis:          "compatibility",
					Verdict:       agc.VerdictViolated,
					Message:       RedactSecrets(err.Error()),
					Remediation:   "Fix the contract projection error reported by AGC and re-run verification.",
					NextAction:    agc.ActionFix,
				},
			})
		}
		res.Status = StatusFAIL
		res.Error = RedactSecrets(err.Error())
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("mode=%s entrypoints=%d packages=%d reused=%d", chk.Report.CacheMode, len(chk.Entrypoints), chk.Report.PackagesTotal, chk.Report.PackagesReused)
	return res
}

func (st *runState) execStaticDiagnostics(res StageResult) StageResult {
	st.mu.Lock()
	chk := st.chk
	hasCheck := st.hasCheck
	st.mu.Unlock()
	if !hasCheck {
		res.Status = StatusERROR
		res.Error = "missing AGC result"
		return res
	}

	// §13 C07: Evaluate ALL entrypoints regardless of --entrypoint filter so a filter
	// cannot hide a violation in another entrypoint.
	var errCount int
	for _, d := range chk.Analysis.Graph.Diagnostics {
		d.Message = RedactSecrets(d.Message)
		d.Remediation = RedactSecrets(d.Remediation)
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic:  d,
		})
		if d.Severity == agc.SeverityError {
			errCount++
		}
	}

	if chk.Analysis.HasMandatoryUnknown {
		res.Status = StatusFAIL
		res.Error = "mandatory contract item is UNKNOWN"
		return res
	}
	if errCount > 0 {
		res.Status = StatusFAIL
		res.Error = fmt.Sprintf("%d static error diagnostic(s) detected across %d entrypoint(s)", errCount, len(chk.Entrypoints))
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("entrypoints=%d diagnostics=%d", len(chk.Entrypoints), len(chk.Analysis.Graph.Diagnostics))
	return res
}

func (st *runState) execImpactAnalysis(res StageResult) StageResult {
	st.mu.Lock()
	chk := st.chk
	hasCheck := st.hasCheck
	st.mu.Unlock()
	if !hasCheck {
		res.Status = StatusERROR
		res.Error = "missing AGC result"
		return res
	}

	reanalyzed := chk.Report.ReanalyzedPackages
	if len(reanalyzed) == 0 && len(chk.Report.InvalidationReasons) > 0 {
		reanalyzed = slices.Sorted(maps.Keys(chk.Report.InvalidationReasons))
	}
	for _, pkg := range reanalyzed {
		imp, _ := agc.ComputeImpact(chk.Analysis.Graph, "package", pkg, "")
		for _, op := range imp.AffectedOperations {
			st.addAffected(AffectedOperation{
				EntrypointID: op.EntrypointID,
				OperationID:  op.OperationID,
				Reason:       "package_reanalyzed",
				SourceStage:  res.StageID,
				Details:      []string{pkg, op.DependencyKind},
			})
		}
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("reanalyzedPackages=%d", len(reanalyzed))
	return res
}

func (st *runState) execProvisionalRatchet(res StageResult) StageResult {
	res.Provisional = true
	st.mu.Lock()
	candSet := st.candSet
	hasSet := st.hasSet
	st.mu.Unlock()
	if !hasSet {
		res.Status = StatusERROR
		res.Error = "missing candidate snapshot set"
		return res
	}

	var baseSet contracts.SnapshotSet
	if st.req.Bootstrap {
		baseSet = contracts.SnapshotSet{
			AggregateDigest: contracts.ComputeAggregateDigest(nil, nil),
		}
	} else {
		b, err := contracts.LoadSnapshotDir(st.req.BaseContractsDir)
		if err != nil {
			res.Status = StatusFAIL
			res.Error = RedactSecrets(fmt.Sprintf("load baseline snapshots: %v", err))
			st.mu.Lock()
			st.ratchet = RatchetSummary{Evaluated: true, Provisional: true, Validity: "INVALID", Decision: policy.DecisionInvalid, Summary: res.Error}
			st.mu.Unlock()
			return res
		}
		baseSet = b
	}

	cfg := policy.BuiltinDefaultPolicy()
	polSource := "builtin"
	if strings.TrimSpace(st.req.PolicyPath) != "" && st.req.PolicyPath != "builtin" {
		loaded, err := policy.LoadPolicyFile(st.req.PolicyPath)
		if err != nil {
			res.Status = StatusFAIL
			res.Error = RedactSecrets(fmt.Sprintf("load policy: %v", err))
			return res
		}
		cfg = loaded
		polSource = "file"
	}

	diff := contracts.DiffSnapshotSets(baseSet, candSet)
	for _, ch := range diff.Changes {
		if ch.OperationID != "" {
			st.addAffected(AffectedOperation{
				EntrypointID: ch.EntrypointID,
				OperationID:  ch.OperationID,
				Reason:       ch.Kind,
				SourceStage:  res.StageID,
				Details:      []string{ch.ContractPath},
			})
		}
	}

	polRes := policy.Evaluate(diff, cfg, polSource)
	if st.req.Bootstrap && polRes.Validity == "VALID" && polRes.Decision == policy.DecisionPass {
		polRes.Decision = policy.DecisionReview
	}

	st.mu.Lock()
	st.ratchet = RatchetSummary{
		Evaluated:   true,
		Provisional: true,
		Validity:    "PROVISIONAL_" + polRes.Validity,
		Decision:    polRes.Decision,
		Bootstrap:   st.req.Bootstrap,
		Summary:     fmt.Sprintf("provisional policy decision=%s findings=%d", polRes.Decision, len(polRes.Findings)),
	}
	st.mu.Unlock()

	for _, f := range polRes.Findings {
		if f.Decision == policy.DecisionBlock || f.Decision == policy.DecisionReview || f.Decision == policy.DecisionInvalid {
			act := agc.ActionFix
			sev := agc.SeverityWarn
			if f.Decision == policy.DecisionReview {
				act = agc.ActionEscalateToHuman
			}
			if f.Decision == policy.DecisionBlock || f.Decision == policy.DecisionInvalid {
				sev = agc.SeverityError
			}
			st.addDiag(DiagnosticItem{
				SourceStage: res.StageID,
				Diagnostic: agc.Diagnostic{
					SchemaVersion: agc.GraphVersion,
					RuleID:        cmp.Or(f.RuleID, "GOORT-RATCHET-PROVISIONAL"),
					Severity:      sev,
					Axis:          f.Axis,
					EntrypointID:  f.EntrypointID,
					OperationID:   f.OperationID,
					Verdict:       agc.VerdictViolated,
					Message:       RedactSecrets(fmt.Sprintf("%s on %s (%s)", f.RuleID, f.ContractPath, f.Decision)),
					Remediation:   cmp.Or(RedactSecrets(f.Remediation), "Review provisional contract change or run `goort verify --full` for Fresh Ratchet verification."),
					NextAction:    act,
				},
			})
		}
	}

	res.Limitations = append(res.Limitations, "Provisional evaluation uses incremental AGC graph; Fresh AGC is required for formal Ratchet approval.")
	if polRes.Decision != policy.DecisionPass || polRes.Validity != "VALID" {
		res.Status = StatusFAIL
		res.Summary = fmt.Sprintf("provisional ratchet=%s", polRes.Decision)
		res.Error = fmt.Sprintf("provisional contract ratchet returned %s", polRes.Decision)
		return res
	}
	res.Status = StatusPASS
	res.Summary = "provisional ratchet=PASS"
	return res
}

func (st *runState) execArtifactLocalCheck(res StageResult) StageResult {
	var missing []string
	if p := strings.TrimSpace(st.req.OpenAPIPath); p != "" {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			missing = append(missing, fmt.Sprintf("openapi artifact invalid or missing: %s", p))
		}
	}
	if d := strings.TrimSpace(st.req.SDKDir); d != "" {
		manifestPath := filepath.Join(d, "goort-sdk.manifest.json")
		info, err := os.Lstat(manifestPath)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			missing = append(missing, fmt.Sprintf("sdk manifest invalid or missing: %s", manifestPath))
		}
	}
	res.Limitations = append(res.Limitations, "Local artifact presence check is not equivalent to Fresh generation drift verification.")
	if len(missing) > 0 {
		res.Status = StatusFAIL
		res.Error = strings.Join(missing, "; ")
		return res
	}
	res.Status = StatusPASS
	res.Summary = "local artifacts present (non-authoritative)"
	return res
}

func (st *runState) execSnapshotCheck(res StageResult) StageResult {
	st.mu.Lock()
	candSet := st.candSet
	hasSet := st.hasSet
	st.mu.Unlock()
	if !hasSet {
		res.Status = StatusERROR
		res.Error = "missing Fresh candidate snapshot set"
		return res
	}

	contractsDir := strings.TrimSpace(st.req.ContractsDir)
	if contractsDir == "" {
		contractsDir = filepath.Join(st.absDir, ".goort", "contracts")
	}

	baseSet, err := contracts.LoadSnapshotDir(contractsDir)
	if err != nil {
		res.Status = StatusFAIL
		res.Error = RedactSecrets(fmt.Sprintf("snapshot check failed: %v", err))
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-SNAPSHOT-MISSING",
				Severity:      agc.SeverityError,
				Axis:          "compatibility",
				Verdict:       agc.VerdictViolated,
				Message:       res.Error,
				Remediation:   "Run `goort snapshot --write` explicitly if snapshot initialization/update is intended.",
				NextAction:    agc.ActionFix,
			},
		})
		return res
	}
	if len(baseSet.NonCanonicalFiles) > 0 || baseSet.AggregateDigest != candSet.AggregateDigest {
		diff := contracts.DiffSnapshotSets(baseSet, candSet)
		for _, ch := range diff.Changes {
			if ch.OperationID != "" {
				st.addAffected(AffectedOperation{
					EntrypointID: ch.EntrypointID,
					OperationID:  ch.OperationID,
					Reason:       "snapshot_drift:" + ch.Kind,
					SourceStage:  res.StageID,
					Details:      []string{ch.ContractPath},
				})
			}
		}
		res.Status = StatusFAIL
		res.Error = fmt.Sprintf("contract snapshot drift detected (saved=%s fresh=%s)", baseSet.AggregateDigest, candSet.AggregateDigest)
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-SNAPSHOT-DRIFT",
				Severity:      agc.SeverityError,
				Axis:          "compatibility",
				Verdict:       agc.VerdictViolated,
				Message:       res.Error,
				Remediation:   "Run `goort snapshot --write` explicitly and review the contract diff.",
				NextAction:    agc.ActionFix,
			},
		})
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("digest=%s", candSet.AggregateDigest)
	return res
}

func (st *runState) execContractRatchet(ctx context.Context, res StageResult) StageResult {
	contractsDir := strings.TrimSpace(st.req.ContractsDir)
	if contractsDir == "" {
		contractsDir = filepath.Join(st.absDir, ".goort", "contracts")
	}
	ratRes, _, exitCode := ratchet.EvaluateLocalRatchet(ctx, ratchet.ReconcileRequest{
		Dir:          st.absDir,
		BuildFlags:   st.req.BuildFlags,
		BaseDir:      st.req.BaseContractsDir,
		CandidateDir: contractsDir,
		PolicyPath:   cmp.Or(st.req.PolicyPath, "builtin"),
		Bootstrap:    st.req.Bootstrap,
	})
	if exitCode == 130 {
		res.Status = StatusCANCELLED
		res.Error = "contract ratchet cancelled"
		return res
	}
	st.mu.Lock()
	st.ratchet = RatchetSummary{
		Evaluated: true,
		Validity:  ratRes.Validity,
		Decision:  ratRes.Decision,
		Bootstrap: ratRes.Bootstrap,
		Summary:   fmt.Sprintf("validity=%s decision=%s approval=%s", ratRes.Validity, ratRes.Decision, ratRes.ApprovalState),
	}
	st.mu.Unlock()

	for _, f := range ratRes.Findings {
		if f.Decision == policy.DecisionBlock || f.Decision == policy.DecisionReview || f.Decision == policy.DecisionInvalid {
			act := agc.ActionFix
			sev := agc.SeverityError
			if f.Decision == policy.DecisionReview {
				act = agc.ActionEscalateToHuman
				sev = agc.SeverityWarn
			}
			st.addDiag(DiagnosticItem{
				SourceStage: res.StageID,
				Diagnostic: agc.Diagnostic{
					SchemaVersion: agc.GraphVersion,
					RuleID:        cmp.Or(f.RuleID, "GOORT-RATCHET"),
					Severity:      sev,
					Axis:          f.Axis,
					EntrypointID:  f.EntrypointID,
					OperationID:   f.OperationID,
					Verdict:       agc.VerdictViolated,
					Message:       RedactSecrets(fmt.Sprintf("%s on %s (%s)", f.RuleID, f.ContractPath, f.Decision)),
					Remediation:   cmp.Or(RedactSecrets(f.Remediation), "Resolve blocking contract violation or obtain required human approval."),
					NextAction:    act,
				},
			})
		}
		if f.OperationID != "" {
			st.addAffected(AffectedOperation{
				EntrypointID: f.EntrypointID,
				OperationID:  f.OperationID,
				Reason:       "ratchet:" + string(f.Decision),
				SourceStage:  res.StageID,
				Details:      []string{f.RuleID, f.ContractPath},
			})
		}
	}

	if ratRes.Validity != "VALID" || ratRes.Decision != policy.DecisionPass {
		res.Status = StatusFAIL
		res.Error = cmp.Or(RedactSecrets(ratRes.Error), fmt.Sprintf("ratchet decision=%s validity=%s", ratRes.Decision, ratRes.Validity))
		res.Summary = st.ratchet.Summary
		return res
	}
	res.Status = StatusPASS
	res.Summary = st.ratchet.Summary
	return res
}

func (st *runState) execOpenAPIDrift(res StageResult) StageResult {
	path := strings.TrimSpace(st.req.OpenAPIPath)
	if path == "" {
		res.Status = StatusNOTRUN
		res.Error = "required stage openapi_drift missing --openapi path"
		return res
	}
	st.mu.Lock()
	chk := st.chk
	hasCheck := st.hasCheck
	st.mu.Unlock()
	if !hasCheck {
		res.Status = StatusERROR
		res.Error = "missing Fresh AGC analysis"
		return res
	}
	proj, err := openapi.Project(chk.Analysis, openapi.Options{
		Entrypoint:     st.req.Entrypoint,
		APIVersion:     "0.1.0",
		AuthScheme:     st.req.AuthScheme,
		AuthCookieName: st.req.AuthCookieName,
	})
	if err != nil {
		res.Status = StatusFAIL
		res.Error = RedactSecrets(err.Error())
		return res
	}

	info, err := os.Lstat(path)
	if err != nil {
		res.Status = StatusFAIL
		res.Error = RedactSecrets(fmt.Sprintf("openapi file check failed: %v", err))
		return res
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		res.Status = StatusFAIL
		res.Error = fmt.Sprintf("refusing non-regular or symlink openapi file %s", path)
		return res
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		res.Status = StatusFAIL
		res.Error = RedactSecrets(err.Error())
		return res
	}
	if !bytes.Equal(existing, proj.JSON) {
		res.Status = StatusFAIL
		res.Error = fmt.Sprintf("openapi output drift detected in %s", path)
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-OPENAPI-DRIFT",
				Severity:      agc.SeverityError,
				Axis:          "compatibility",
				EntrypointID:  proj.EntrypointID,
				Verdict:       agc.VerdictViolated,
				Message:       res.Error,
				Remediation:   "Regenerate OpenAPI with `goort gen openapi`.",
				NextAction:    agc.ActionFix,
			},
		})
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("sha256=%s", proj.SHA256)
	return res
}

func (st *runState) execOpenAPICompat(ctx context.Context, res StageResult) StageResult {
	if strings.TrimSpace(st.req.BaseDir) == "" {
		res.Status = StatusNOTRUN
		res.Error = "required stage openapi_compat missing --base-dir"
		return res
	}
	oasBin := cmp.Or(strings.TrimSpace(st.req.OASDiffBin), strings.TrimSpace(os.Getenv("GOORT_OASDIFF_BIN")))
	oasSHA := cmp.Or(strings.TrimSpace(st.req.ExpectedOASDiffSHA256), strings.TrimSpace(os.Getenv("GOORT_OASDIFF_SHA256")))
	compRes, err := openapicompat.Compare(ctx, openapicompat.Request{
		BaseDir:               st.req.BaseDir,
		CandidateDir:          st.absDir,
		Entrypoint:            st.req.Entrypoint,
		BuildFlags:            st.req.BuildFlags,
		PolicyPath:            cmp.Or(st.req.PolicyPath, "builtin"),
		OASDiffBin:            oasBin,
		ExpectedOASDiffSHA256: oasSHA,
		AuthScheme:            st.req.AuthScheme,
		AuthCookieName:        st.req.AuthCookieName,
		BaseContractsDir:      st.req.BaseContractsDir,
		CandidateContractsDir: st.req.ContractsDir,
		Check:                 true,
	})
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = "openapi_compat cancelled"
			return res
		}
		res.Status = StatusFAIL
		res.Error = RedactSecrets(err.Error())
		return res
	}
	if compRes.Report.Decisions.LocalDecision != openapicompat.DecisionPass {
		res.Status = StatusFAIL
		res.Error = fmt.Sprintf("openapi compatibility decision=%s (ratchet=%s openapi=%s)",
			compRes.Report.Decisions.LocalDecision, compRes.Report.Decisions.RatchetDecision, compRes.Report.Decisions.OpenAPIDecision)
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-OPENAPI-COMPAT",
				Severity:      agc.SeverityError,
				Axis:          "compatibility",
				EntrypointID:  compRes.Report.Scope.SelectedEntrypoint,
				Verdict:       agc.VerdictViolated,
				Message:       res.Error,
				Remediation:   "Resolve breaking OpenAPI changes or update baseline contracts/policy.",
				NextAction:    agc.ActionFix,
			},
		})
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("decision=%s forward=%s reverse=%s",
		compRes.Report.Decisions.LocalDecision, compRes.Report.Directions.Forward.Status, compRes.Report.Directions.Reverse.Status)
	return res
}

func (st *runState) execSDKDrift(ctx context.Context, res StageResult) StageResult {
	sdkDir := strings.TrimSpace(st.req.SDKDir)
	if sdkDir == "" {
		res.Status = StatusNOTRUN
		res.Error = "required stage sdk_drift missing --sdk-dir"
		return res
	}
	genRes, err := sdkgen.Generate(ctx, sdkgen.Request{
		Dir:            st.absDir,
		Entrypoint:     st.req.Entrypoint,
		OutDir:         sdkDir,
		Check:          true,
		APIVersion:     "0.1.0",
		AuthScheme:     st.req.AuthScheme,
		AuthCookieName: st.req.AuthCookieName,
		BuildFlags:     st.req.BuildFlags,
		ToolchainDir:   st.req.ToolchainDir,
		NodeBin:        st.req.NodeBin,
	})
	if err != nil {
		if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = "sdk_drift cancelled"
			return res
		}
		res.Status = StatusFAIL
		res.Error = RedactSecrets(err.Error())
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-SDK-DRIFT",
				Severity:      agc.SeverityError,
				Axis:          "compatibility",
				Verdict:       agc.VerdictViolated,
				Message:       res.Error,
				Remediation:   "Regenerate TypeScript SDK with `goort gen sdk`.",
				NextAction:    agc.ActionFix,
			},
		})
		return res
	}
	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("digest=%s files=%d", genRes.Report.Output.AggregateDigest, genRes.Report.Output.FileCount)
	return res
}

func (st *runState) execGoBuildVetTest(ctx context.Context, res StageResult) StageResult {
	if err := gate.ValidateBuildContext(gate.BuildContextSpec{BuildFlags: st.req.BuildFlags}); err != nil {
		res.Status = StatusERROR
		res.Error = RedactSecrets(err.Error())
		return res
	}
	if strings.EqualFold(strings.TrimSpace(st.req.CandidateTrust), "untrusted") {
		if err := gate.CheckCandidateGoMod(st.absDir); err != nil {
			res.Status = StatusFAIL
			res.Error = RedactSecrets(err.Error())
			return res
		}
	}
	goBin, err := exec.LookPath("go")
	if err != nil {
		res.Status = StatusERROR
		res.Error = fmt.Sprintf("go binary not found: %v", err)
		return res
	}

	tmpRoot, err := os.MkdirTemp("", "goort-verify-go-*")
	if err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}
	defer os.RemoveAll(tmpRoot)

	env := buildGoToolEnv(tmpRoot)
	timeout := st.stageTimeout(res.StageID, 180*time.Second)

	buildArgs := append(append([]string{"build", "-mod=readonly"}, st.req.BuildFlags...), "./...")
	vetArgs := append(append([]string{"vet", "-mod=readonly"}, st.req.BuildFlags...), "./...")
	testArgs := append(append([]string{"test", "-mod=readonly", "-count=1", "-json"}, st.req.BuildFlags...), "./...")

	for _, sub := range [][]string{buildArgs, vetArgs} {
		cmdRes, runErr := st.runner.Run(ctx, CommandSpec{
			Bin:            goBin,
			Args:           sub,
			Dir:            st.absDir,
			Env:            env,
			Timeout:        timeout,
			MaxOutputBytes: st.req.MaxOutputBytes,
		})
		if st.handleCmdFailure(ctx, &res, cmdRes, runErr, "go "+sub[0]) {
			return res
		}
	}

	testRes, runErr := st.runner.Run(ctx, CommandSpec{
		Bin:            goBin,
		Args:           testArgs,
		Dir:            st.absDir,
		Env:            env,
		Timeout:        timeout,
		MaxOutputBytes: st.req.MaxOutputBytes,
	})
	if runErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = "go test cancelled"
			return res
		}
		res.Status = StatusERROR
		if testRes.TimedOut {
			res.Error = RedactSecrets(runErr.Error())
		} else {
			res.Error = RedactSecrets(fmt.Sprintf("go test failed: %v", runErr))
		}
		return res
	}
	if testRes.Truncated {
		res.Status = StatusERROR
		res.Error = "go test output exceeded bounded output limit"
		return res
	}

	summary, parseErr := ValidateGoTestJSONStream(testRes.Stdout)
	if testRes.ExitCode != 0 || parseErr != nil {
		res.Status = StatusFAIL
		if parseErr != nil {
			res.Error = RedactSecrets(parseErr.Error())
		} else {
			res.Error = fmt.Sprintf("go test exited with code %d", testRes.ExitCode)
		}
		return res
	}

	res.Status = StatusPASS
	res.Summary = fmt.Sprintf("passed=%d skipped=%d", summary.Passed, summary.Skipped)
	return res
}

func (st *runState) execTypeScriptTypecheck(ctx context.Context, res StageResult) StageResult {
	sdkDir := strings.TrimSpace(st.req.SDKDir)
	if sdkDir == "" {
		res.Status = StatusNOTRUN
		res.Error = "required stage typescript_typecheck missing --sdk-dir"
		return res
	}
	absSDK, err := filepath.Abs(sdkDir)
	if err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}

	tcDir := strings.TrimSpace(st.req.ToolchainDir)
	if tcDir == "" {
		tcDir = strings.TrimSpace(os.Getenv("GOORT_SDKGEN_DIR"))
	}
	if tcDir == "" {
		tcDir = "/tmp/goort-p1a4-tools"
	}
	if _, probeErr := (sdkgen.NodeRunner{ToolchainDir: tcDir, NodeBin: st.req.NodeBin}).Probe(ctx); probeErr != nil {
		res.Status = StatusERROR
		res.Error = RedactSecrets(fmt.Sprintf("pinned sdkgen/tsc toolchain verification failed: %v", probeErr))
		return res
	}
	tscJS := filepath.Join(tcDir, "node_modules", "typescript", "bin", "tsc")
	if _, jsErr := ValidateApprovedTool(&ExternalCommandConfig{Bin: tscJS, Approved: true}); jsErr != nil {
		res.Status = StatusERROR
		res.Error = RedactSecrets(fmt.Sprintf("pinned tsc not available in %s: %v", tcDir, jsErr))
		return res
	}
	tscBin := tscJS

	tmpDir, err := os.MkdirTemp("", "goort-verify-tsc-*")
	if err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}
	defer os.RemoveAll(tmpDir)

	// Read-only tsconfig in temp dir referencing absSDK without mutating absSDK (§10).
	tsconfig := map[string]any{
		"compilerOptions": map[string]any{
			"target":                     "ES2022",
			"module":                     "NodeNext",
			"moduleResolution":           "NodeNext",
			"strict":                     true,
			"exactOptionalPropertyTypes": true,
			"skipLibCheck":               true,
			"noEmit":                     true,
			"paths":                      map[string][]string{"valibot": {filepath.Join(tcDir, "node_modules", "valibot", "dist", "index.d.cts")}},
		},
		"include": []string{filepath.Join(absSDK, "*.ts")},
	}
	cfgBytes, err := json.Marshal(tsconfig, json.Deterministic(true))
	if err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}
	tsconfigPath := filepath.Join(tmpDir, "tsconfig.json")
	if err := os.WriteFile(tsconfigPath, cfgBytes, 0o600); err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}

	nodeBin := cmp.Or(strings.TrimSpace(st.req.NodeBin), "node")
	if resolvedNode, lookErr := exec.LookPath(nodeBin); lookErr == nil {
		nodeBin = resolvedNode
	}

	var bin string
	var args []string
	if strings.HasSuffix(tscBin, ".js") || strings.HasSuffix(tscBin, "bin/tsc") {
		bin = nodeBin
		args = []string{tscBin, "--noEmit", "-p", tsconfigPath}
	} else {
		bin = tscBin
		args = []string{"--noEmit", "-p", tsconfigPath}
	}

	cmdRes, runErr := st.runner.Run(ctx, CommandSpec{
		Bin:            bin,
		Args:           args,
		Dir:            tmpDir,
		Env:            sanitizedCommandEnv(tmpDir),
		Timeout:        st.stageTimeout(res.StageID, 60*time.Second),
		MaxOutputBytes: st.req.MaxOutputBytes,
	})
	if st.handleCmdFailure(ctx, &res, cmdRes, runErr, "tsc --noEmit") {
		return res
	}
	res.Status = StatusPASS
	res.Summary = "strict TypeScript check passed"
	return res
}

func (st *runState) execConfiguredCommand(ctx context.Context, res StageResult, cfg *ExternalCommandConfig) StageResult {
	if cfg == nil {
		res.Status = StatusNOTRUN
		res.Error = fmt.Sprintf("required stage %s is not configured", res.StageID)
		return res
	}
	binPath, err := ValidateApprovedTool(cfg)
	if err != nil {
		res.Status = StatusERROR
		res.Error = RedactSecrets(err.Error())
		st.addDiag(DiagnosticItem{
			SourceStage: res.StageID,
			Diagnostic: agc.Diagnostic{
				SchemaVersion: agc.GraphVersion,
				RuleID:        "GOORT-VERIFY-UNAPPROVED-TOOL",
				Severity:      agc.SeverityError,
				Axis:          "security",
				Verdict:       agc.VerdictUnknown,
				Message:       res.Error,
				Remediation:   "Use only pinned, approved verification binaries.",
				NextAction:    agc.ActionEscalateToHuman,
			},
		})
		return res
	}
	tmpDir, err := os.MkdirTemp("", "goort-verify-ext-*")
	if err != nil {
		res.Status = StatusERROR
		res.Error = err.Error()
		return res
	}
	defer os.RemoveAll(tmpDir)

	cmdRes, runErr := st.runner.Run(ctx, CommandSpec{
		Bin:            binPath,
		Args:           cfg.Args,
		Dir:            st.absDir,
		Env:            sanitizedCommandEnv(tmpDir),
		Timeout:        st.stageTimeout(res.StageID, DefaultStageTimeout),
		MaxOutputBytes: st.req.MaxOutputBytes,
	})
	if st.handleCmdFailure(ctx, &res, cmdRes, runErr, res.StageID) {
		return res
	}
	res.Status = StatusPASS
	res.Summary = "external verification passed"
	return res
}

func (st *runState) handleCmdFailure(ctx context.Context, res *StageResult, cmdRes CommandResult, runErr error, label string) bool {
	if cmdRes.Truncated {
		res.Status = StatusERROR
		res.Error = fmt.Sprintf("%s exceeded bounded output limit", label)
		return true
	}
	if runErr != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			res.Status = StatusCANCELLED
			res.Error = fmt.Sprintf("%s cancelled", label)
			return true
		}
		res.Status = StatusERROR
		res.Error = RedactSecrets(fmt.Sprintf("%s error: %v", label, runErr))
		return true
	}
	if cmdRes.ExitCode != 0 {
		detail := RedactSecrets(strings.TrimSpace(string(cmdRes.Stderr)))
		if detail == "" {
			detail = RedactSecrets(strings.TrimSpace(string(cmdRes.Stdout)))
		}
		if len(detail) > 512 {
			detail = detail[:512] + "..."
		}
		res.Status = StatusFAIL
		if detail != "" {
			res.Error = fmt.Sprintf("%s exited with code %d: %s", label, cmdRes.ExitCode, detail)
		} else {
			res.Error = fmt.Sprintf("%s exited with code %d", label, cmdRes.ExitCode)
		}
		return true
	}
	return false
}

func (st *runState) stageTimeout(stageID string, fallback time.Duration) time.Duration {
	if st.req.StageTimeouts != nil {
		if d, ok := st.req.StageTimeouts[stageID]; ok && d > 0 {
			return d
		}
	}
	return fallback
}

func (st *runState) addDiag(d DiagnosticItem) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.diags = append(st.diags, d)
}

func (st *runState) addAffected(op AffectedOperation) {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.affected = append(st.affected, op)
}

func (st *runState) buildLimitations(mode Mode) []string {
	var out []string
	out = append(out, "Trust Tier 0 local verification: baseline authenticity and independent controller isolation are not verified.")
	if mode == ModeFast {
		out = append(out, "Fast mode uses incremental AGC cache; not authoritative for release or merge approval.")
		out = append(out, "Go tests, Fresh OpenAPI/SDK drift, real HTTP E2E, and independent verifiers are NOT_RUN in Fast mode.")
	} else {
		for _, id := range st.plan.Order {
			if r, ok := st.results[id]; ok && (r.Status == StatusNOTAPPLICABLE || r.Status == StatusNOTRUN) {
				out = append(out, fmt.Sprintf("Stage %s was %s (%s).", id, r.Status, r.Summary))
			}
		}
	}
	out = append(out, st.limits...)
	for _, id := range st.plan.Order {
		if r, ok := st.results[id]; ok {
			out = append(out, r.Limitations...)
		}
	}
	return out
}

func dedupeAndSortDiagnostics(in []DiagnosticItem) []DiagnosticItem {
	type key struct {
		stage   string
		ruleID  string
		ep      string
		op      string
		file    string
		line    int
		col     int
		message string
	}
	seen := make(map[key]bool, len(in))
	out := make([]DiagnosticItem, 0, len(in))
	for _, d := range in {
		k := key{
			stage:   d.SourceStage, // §8: Never conflate diagnostics from different verification stages.
			ruleID:  d.RuleID,
			ep:      d.EntrypointID,
			op:      d.OperationID,
			file:    d.SourceLocation.File,
			line:    d.SourceLocation.Line,
			col:     d.SourceLocation.Column,
			message: d.Message,
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, d)
	}
	slices.SortFunc(out, func(a, b DiagnosticItem) int {
		if c := strings.Compare(a.SourceStage, b.SourceStage); c != 0 {
			return c
		}
		if c := strings.Compare(a.RuleID, b.RuleID); c != 0 {
			return c
		}
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.SourceLocation.File, b.SourceLocation.File); c != 0 {
			return c
		}
		if c := cmp.Compare(a.SourceLocation.Line, b.SourceLocation.Line); c != 0 {
			return c
		}
		return strings.Compare(a.Message, b.Message)
	})
	return out
}

func dedupeAndSortAffected(in []AffectedOperation) []AffectedOperation {
	type key struct {
		ep     string
		op     string
		reason string
		stage  string
	}
	seen := make(map[key]bool, len(in))
	out := make([]AffectedOperation, 0, len(in))
	for _, a := range in {
		k := key{ep: a.EntrypointID, op: a.OperationID, reason: a.Reason, stage: a.SourceStage}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b AffectedOperation) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.SourceStage, b.SourceStage); c != 0 {
			return c
		}
		return strings.Compare(a.Reason, b.Reason)
	})
	return out
}

func synthesizeOutcome(parentCtx, runCtx context.Context, mode Mode, report VerificationReport) (string, int) {
	if parentCtx.Err() != nil && errors.Is(parentCtx.Err(), context.Canceled) {
		return "CANCELLED", 130
	}
	if report.SourceIdentity.SourceMutated {
		return "INVALID", 1
	}

	hasError := false
	hasFail := false
	hasUnknownOrNotRun := false
	hasCancelled := false

	for _, r := range report.StageResults {
		switch r.Status {
		case StatusCANCELLED:
			hasCancelled = true
		case StatusERROR:
			if r.Required || r.Applicable {
				hasError = true
			}
		case StatusFAIL, StatusBLOCKED:
			if r.Required || r.Applicable {
				hasFail = true
			}
		case StatusUNKNOWN, StatusNOTRUN:
			if r.Required {
				hasUnknownOrNotRun = true
			}
		}
	}

	if hasCancelled && errors.Is(runCtx.Err(), context.Canceled) {
		return "CANCELLED", 130
	}
	if hasError {
		return "ERROR", 1
	}

	if report.RatchetDecision.Evaluated {
		switch report.RatchetDecision.Decision {
		case policy.DecisionInvalid:
			return "INVALID", 1
		case policy.DecisionBlock:
			return "BLOCK", 1
		case policy.DecisionReview:
			return "REVIEW", 1
		}
	}

	if hasFail || hasUnknownOrNotRun {
		return "FAIL", 1
	}
	if mode == ModeFast {
		return "PASS", 0
	}
	return "PASS", 0
}

func buildNextActions(stages []StageResult, diags []DiagnosticItem, ratchet RatchetSummary, overall string) []NextActionItem {
	var actions []NextActionItem
	seen := make(map[string]bool)
	add := func(act agc.NextAction, stage, ruleID, msg string) {
		k := string(act) + "|" + stage + "|" + ruleID + "|" + msg
		if seen[k] {
			return
		}
		seen[k] = true
		actions = append(actions, NextActionItem{
			Action:      act,
			SourceStage: stage,
			RuleID:      ruleID,
			Message:     msg,
		})
	}

	for _, d := range diags {
		if d.Severity == agc.SeverityError || d.Verdict == agc.VerdictViolated {
			act := d.NextAction
			if act == "" {
				act = agc.ActionFix
			}
			add(act, d.SourceStage, d.RuleID, d.Message)
		}
	}
	for _, r := range stages {
		switch r.Status {
		case StatusERROR:
			add(agc.ActionRetryEnvironment, r.StageID, "", cmp.Or(r.Error, "stage execution error"))
		case StatusBLOCKED:
			if strings.Contains(r.Summary, "isolation") {
				add(agc.ActionEscalateToHuman, r.StageID, "GOORT-VERIFY-ISOLATION", r.Error)
			} else {
				add(agc.ActionFix, r.StageID, "", cmp.Or(r.Error, r.Summary))
			}
		case StatusNOTRUN:
			if r.Required {
				add(agc.ActionEscalateToHuman, r.StageID, "", cmp.Or(r.Error, "required stage not run"))
			}
		case StatusFAIL:
			if ratchet.Evaluated && ratchet.Decision == policy.DecisionReview && (r.StageID == StageContractRatchet || r.StageID == StageContractEvalProvisional) {
				add(agc.ActionEscalateToHuman, r.StageID, "GOORT-RATCHET-REVIEW", r.Error)
			} else {
				add(agc.ActionFix, r.StageID, "", cmp.Or(r.Error, "stage failed"))
			}
		}
	}
	if len(actions) == 0 && overall == "PASS" {
		add(agc.ActionNone, "verify", "", "all applicable verification stages passed")
	}
	return actions
}

func sanitizedCommandEnv(tmpDir string) []string {
	return []string{
		"PATH=/usr/local/go/bin:/usr/bin:/bin",
		"HOME=" + tmpDir,
		"TMPDIR=" + tmpDir,
		"LC_ALL=C",
		"NO_COLOR=1",
	}
}

func buildGoToolEnv(tmpDir string) []string {
	goCache := cmp.Or(os.Getenv("GOCACHE"), filepath.Join(tmpDir, "gocache"))
	goModCache := cmp.Or(os.Getenv("GOMODCACHE"), filepath.Join(tmpDir, "gomodcache"))
	goPath := cmp.Or(os.Getenv("GOPATH"), filepath.Join(tmpDir, "gopath"))
	pathVal := cmp.Or(os.Getenv("PATH"), "/usr/local/go/bin:/usr/bin:/bin")
	return []string{
		"GOPACKAGESDRIVER=off",
		"GOFLAGS=",
		"GOENV=off",
		"GOTOOLCHAIN=local",
		"CGO_ENABLED=0",
		"GOWORK=off",
		"GOPROXY=off",
		"GOCACHE=" + goCache,
		"GOMODCACHE=" + goModCache,
		"GOPATH=" + goPath,
		"HOME=" + tmpDir,
		"TMPDIR=" + tmpDir,
		"PATH=" + pathVal,
	}
}
