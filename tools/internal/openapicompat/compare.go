package openapicompat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// DefaultCompareTimeout is the fallback deadline applied when Compare is called without one.
const DefaultCompareTimeout = 2 * time.Minute

// Compare executes Fresh AGC on both BaseDir and CandidateDir, evaluates full-repo
// Contract Ratchet, projects the selected App to OpenAPI 3.1.1, runs bidirectional
// oasdiff checks, and synthesizes a deterministic compatibility report.
func Compare(ctx context.Context, req Request) (CompareResult, error) {
	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DefaultCompareTimeout)
		defer cancel()
	}
	totalStart := time.Now()
	var execMeta ExecutionMeta

	if err := validateRequest(&req); err != nil {
		return CompareResult{}, err
	}

	baseAbs, err := filepath.Abs(req.BaseDir)
	if err != nil {
		return CompareResult{}, fmt.Errorf("resolve base-dir: %w", err)
	}
	candAbs, err := filepath.Abs(req.CandidateDir)
	if err != nil {
		return CompareResult{}, fmt.Errorf("resolve dir: %w", err)
	}
	if baseAbs == candAbs {
		return CompareResult{}, errors.New("--base-dir and --dir must point to distinct directories")
	}

	baseFPBefore, err := fingerprintGoSources(baseAbs)
	if err != nil {
		return CompareResult{}, fmt.Errorf("fingerprint base-dir: %w", err)
	}
	candFPBefore, err := fingerprintGoSources(candAbs)
	if err != nil {
		return CompareResult{}, fmt.Errorf("fingerprint candidate dir: %w", err)
	}

	polCfg := policy.BuiltinDefaultPolicy()
	polSource := "builtin"
	if req.PolicyPath != "" && req.PolicyPath != "builtin" {
		loaded, err := policy.LoadPolicyFile(req.PolicyPath)
		if err != nil {
			return CompareResult{}, fmt.Errorf("load policy: %w", err)
		}
		polCfg = loaded
		polSource = "file"
	}

	runner := req.Runner
	if runner == nil {
		runner = ExecRunner{
			BinaryPath:     req.OASDiffBin,
			ExpectedSHA256: req.ExpectedOASDiffSHA256,
		}
	}

	patterns := req.Patterns
	if req.Check {
		patterns = []string{"./..."}
	}

	svc := agc.NewService()

	tBase := time.Now()
	baseChk := svc.Check(ctx, agc.CommonRequest{
		Dir:        baseAbs,
		Patterns:   patterns,
		BuildFlags: req.BuildFlags,
		NoCache:    true,
	})
	execMeta.BaseAGCMS = float64(time.Since(tBase).Microseconds()) / 1000.0
	if ctx.Err() != nil {
		return CompareResult{BaseAGC: baseChk}, ctx.Err()
	}

	tCand := time.Now()
	candChk := svc.Check(ctx, agc.CommonRequest{
		Dir:        candAbs,
		Patterns:   patterns,
		BuildFlags: req.BuildFlags,
		NoCache:    true,
	})
	execMeta.CandidateAGCMS = float64(time.Since(tCand).Microseconds()) / 1000.0
	if ctx.Err() != nil {
		return CompareResult{BaseAGC: baseChk, CandidateAGC: candChk}, ctx.Err()
	}

	res := CompareResult{
		BaseAGC:      baseChk,
		CandidateAGC: candChk,
	}

	// Verify neither source tree mutated during analysis (A07).
	baseFPAfter, err := fingerprintGoSources(baseAbs)
	if err != nil || baseFPAfter != baseFPBefore {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, "base source modified during comparison"), nil
	}
	candFPAfter, err := fingerprintGoSources(candAbs)
	if err != nil || candFPAfter != candFPBefore {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, "candidate source modified during comparison"), nil
	}

	if baseChk.Analysis.LoadErr != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, fmt.Sprintf("base AGC load error: %v", baseChk.Analysis.LoadErr)), nil
	}
	if candChk.Analysis.LoadErr != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, fmt.Sprintf("candidate AGC load error: %v", candChk.Analysis.LoadErr)), nil
	}
	if hasAGCError(baseChk) {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, "base static analysis reported ERROR diagnostics"), nil
	}
	if hasAGCError(candChk) {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, "candidate static analysis reported ERROR diagnostics"), nil
	}

	baseSet, err := contracts.BuildSnapshotSet(baseChk.Analysis)
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, fmt.Sprintf("build base SnapshotSet: %v", err)), nil
	}
	candSet, err := contracts.BuildSnapshotSet(candChk.Analysis)
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, fmt.Sprintf("build candidate SnapshotSet: %v", err)), nil
	}

	// Evaluate full-repo semantic diff and Policy BEFORE any App-level filtering (A04, D06).
	fullDiff := contracts.DiffSnapshotSets(baseSet, candSet)
	polRes := policy.Evaluate(fullDiff, polCfg, polSource)
	if polRes.Validity != "VALID" {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, "contract diff or policy evaluation marked INVALID"), nil
	}

	baselineVerif, snapErr := verifySnapshots(req, baseAbs, candAbs, baseSet, candSet)
	if snapErr != nil && req.Check {
		rep := buildBaseReport(req, baseSet, candSet, fullDiff, polCfg, polRes, polSource, ToolMeta{}, baselineVerif)
		rep.Decisions.LocalDecision = DecisionInvalid
		rep.Decisions.Reasons = append(rep.Decisions.Reasons, snapErr.Error())
		rep.NextAction = agc.ActionFix
		rep.Verification.StaticAnalysis = "FAIL"
		return finalizeReport(res, rep, execMeta, totalStart)
	}

	selectedEp, allEps, basePresent, candPresent, err := resolveTargetEntrypoint(baseSet, candSet, req.Entrypoint)
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, err.Error()), nil
	}

	toolMeta, err := runner.Probe(ctx)
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, ToolMeta{}, fmt.Sprintf("oasdiff probe failed: %v", err)), nil
	}

	rep := buildBaseReport(req, baseSet, candSet, fullDiff, polCfg, polRes, polSource, toolMeta, baselineVerif)
	rep.Scope.SelectedEntrypoint = selectedEp
	rep.Scope.EvaluatedEntrypoints = allEps
	rep.Scope.BaseAppPresent = basePresent
	rep.Scope.CandidateAppPresent = candPresent
	for _, ep := range allEps {
		if ep != selectedEp {
			rep.Scope.UncomparedEntrypoints = append(rep.Scope.UncomparedEntrypoints, ep)
		}
	}

	baseAuth := req.BaseAuthScheme
	if baseAuth == "" {
		baseAuth = req.AuthScheme
	}
	baseCookie := req.BaseAuthCookieName
	if baseCookie == "" {
		baseCookie = req.AuthCookieName
	}
	rep.Inputs.BaseAuthScheme = baseAuth
	rep.Inputs.CandidateAuthScheme = req.AuthScheme

	if !basePresent || !candPresent {
		// App added or removed/renamed: do NOT fabricate an empty OpenAPI spec (A05).
		rep.Directions.Forward = DirectionReport{
			Direction:            "base->candidate",
			Status:               "NOT_APPLICABLE",
			ExecutionStatus:      "NOT_RUN",
			CompatibilityMeaning: "OldClient -> NewServer (app not present on both sides)",
			Findings:             []Finding{},
			Coverage:             "app_presence_asymmetric",
		}
		rep.Directions.Reverse = DirectionReport{
			Direction:            "candidate->base",
			Status:               "NOT_APPLICABLE",
			ExecutionStatus:      "NOT_RUN",
			CompatibilityMeaning: "NewClient -> OldServer (app not present on both sides)",
			Findings:             []Finding{},
			Coverage:             "app_presence_asymmetric",
		}
		rep.Decisions.OpenAPIDecision = "NOT_APPLICABLE"
		rep.Decisions.CoverageNotes = append(rep.Decisions.CoverageNotes, "OpenAPI diff skipped because selected entrypoint is missing on one side; relying on full-repo Contract Ratchet.")
		synthesizeDecisions(&rep, baseAuth != req.AuthScheme || baseCookie != req.AuthCookieName)
		return finalizeReport(res, rep, execMeta, totalStart)
	}

	tProj := time.Now()
	baseProj, err := openapi.Project(baseChk.Analysis, openapi.Options{
		Entrypoint:     selectedEp,
		AuthScheme:     baseAuth,
		AuthCookieName: baseCookie,
	})
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("project base OpenAPI: %v", err)), nil
	}
	candProj, err := openapi.Project(candChk.Analysis, openapi.Options{
		Entrypoint:     selectedEp,
		AuthScheme:     req.AuthScheme,
		AuthCookieName: req.AuthCookieName,
	})
	if err != nil {
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("project candidate OpenAPI: %v", err)), nil
	}
	execMeta.ProjectionMS = float64(time.Since(tProj).Microseconds()) / 1000.0

	res.BaseOpenAPI = baseProj.JSON
	res.CandOpenAPI = candProj.JSON
	rep.Inputs.BaseEntrypointDigest = baseProj.EntrypointDigest
	rep.Inputs.CandidateEntrypointDigest = candProj.EntrypointDigest
	rep.Inputs.BaseOpenAPISHA256 = baseProj.SHA256
	rep.Inputs.CandidateOpenAPISHA256 = candProj.SHA256

	// Independent offline OAS 3.1.1 + external-ref validation on both sides.
	for _, side := range []struct {
		name string
		raw  []byte
	}{
		{"base", baseProj.JSON},
		{"candidate", candProj.JSON},
	} {
		if err := openapi.ValidateNoExternalRefs(side.raw); err != nil {
			return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("%s external ref check: %v", side.name, err)), nil
		}
		if err := openapi.ValidateOAS311Bytes(side.raw); err != nil {
			return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("%s OAS 3.1.1 validation: %v", side.name, err)), nil
		}
	}

	tOAS := time.Now()
	if err := runner.Validate(ctx, baseProj.JSON); err != nil {
		execMeta.OASDiffMS = float64(time.Since(tOAS).Microseconds()) / 1000.0
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("oasdiff validate base: %v", err)), nil
	}
	if err := runner.Validate(ctx, candProj.JSON); err != nil {
		execMeta.OASDiffMS = float64(time.Since(tOAS).Microseconds()) / 1000.0
		return finalizeInvalid(res, execMeta, totalStart, req, polCfg, polSource, toolMeta, fmt.Sprintf("oasdiff validate candidate: %v", err)), nil
	}

	fwdRes, fwdErr := runner.Breaking(ctx, baseProj.JSON, candProj.JSON)
	revRes, revErr := runner.Breaking(ctx, candProj.JSON, baseProj.JSON)
	execMeta.OASDiffMS = float64(time.Since(tOAS).Microseconds()) / 1000.0

	rep.Directions.Forward = buildDirectionReport("base->candidate", "OldClient -> NewServer", fwdRes, fwdErr)
	rep.Directions.Reverse = buildDirectionReport("candidate->base", "NewClient -> OldServer", revRes, revErr)

	if fwdErr != nil || revErr != nil {
		rep.Decisions.OpenAPIDecision = DecisionInvalid
		rep.Decisions.LocalDecision = DecisionInvalid
		if fwdErr != nil {
			rep.Decisions.Reasons = append(rep.Decisions.Reasons, "forward oasdiff failed: "+fwdErr.Error())
		}
		if revErr != nil {
			rep.Decisions.Reasons = append(rep.Decisions.Reasons, "reverse oasdiff failed: "+revErr.Error())
		}
		rep.NextAction = agc.ActionFix
		rep.Verification.StaticAnalysis = "FAIL"
		return finalizeReport(res, rep, execMeta, totalStart)
	}

	synthesizeDecisions(&rep, baseAuth != req.AuthScheme || baseCookie != req.AuthCookieName)
	return finalizeReport(res, rep, execMeta, totalStart)
}

func validateRequest(req *Request) error {
	if strings.TrimSpace(req.BaseDir) == "" {
		return errors.New("--base-dir is required")
	}
	if strings.TrimSpace(req.CandidateDir) == "" {
		return errors.New("--dir is required")
	}
	if req.CompatMode == "" {
		req.CompatMode = CompatModeBackward
	}
	if req.CompatMode != CompatModeBackward && req.CompatMode != CompatModeRolling {
		return fmt.Errorf("invalid --compat-mode %q (expected backward or rolling)", req.CompatMode)
	}
	if req.Check && len(req.Patterns) > 0 && !(len(req.Patterns) == 1 && req.Patterns[0] == "./...") {
		return errors.New("--check requires full-module evaluation (./...) so Contract Ratchet evaluates all Apps; narrowed package patterns are not allowed")
	}
	return nil
}

func hasAGCError(chk agc.CheckResult) bool {
	if chk.Analysis.HasMandatoryUnknown {
		return true
	}
	for _, d := range chk.Diagnostics {
		if d.Severity == agc.SeverityError {
			return true
		}
	}
	return false
}

func verifySnapshots(req Request, baseAbs, candAbs string, baseFresh, candFresh contracts.SnapshotSet) (string, error) {
	baseDir := req.BaseContractsDir
	if baseDir == "" {
		baseDir = filepath.Join(baseAbs, ".goort", "contracts")
	}
	candDir := req.CandidateContractsDir
	if candDir == "" {
		candDir = filepath.Join(candAbs, ".goort", "contracts")
	}
	baseSnap, bErr := contracts.LoadSnapshotDir(baseDir)
	candSnap, cErr := contracts.LoadSnapshotDir(candDir)
	if bErr != nil || cErr != nil {
		if !req.Check {
			return BaselineSourceOnly, nil
		}
		if bErr != nil {
			return BaselineMismatch, fmt.Errorf("base snapshot check failed (%s): %w", baseDir, bErr)
		}
		return BaselineMismatch, fmt.Errorf("candidate snapshot check failed (%s): %w", candDir, cErr)
	}
	if len(baseSnap.NonCanonicalFiles) > 0 || baseSnap.AggregateDigest != baseFresh.AggregateDigest {
		return BaselineMismatch, fmt.Errorf("base snapshot out of sync with Fresh AGC (snapshot=%s fresh=%s nonCanonical=%d)",
			baseSnap.AggregateDigest, baseFresh.AggregateDigest, len(baseSnap.NonCanonicalFiles))
	}
	if len(candSnap.NonCanonicalFiles) > 0 || candSnap.AggregateDigest != candFresh.AggregateDigest {
		return BaselineMismatch, fmt.Errorf("candidate snapshot out of sync with Fresh AGC (snapshot=%s fresh=%s nonCanonical=%d)",
			candSnap.AggregateDigest, candFresh.AggregateDigest, len(candSnap.NonCanonicalFiles))
	}
	return BaselineMatchSnapshot, nil
}

func resolveTargetEntrypoint(baseSet, candSet contracts.SnapshotSet, requested string) (string, []string, bool, bool, error) {
	seen := make(map[string]bool)
	baseHas := make(map[string]bool)
	candHas := make(map[string]bool)
	for _, a := range baseSet.Apps {
		seen[a.EntrypointID] = true
		baseHas[a.EntrypointID] = true
	}
	for _, a := range candSet.Apps {
		seen[a.EntrypointID] = true
		candHas[a.EntrypointID] = true
	}
	all := make([]string, 0, len(seen))
	for ep := range seen {
		all = append(all, ep)
	}
	slices.Sort(all)

	if len(all) == 0 {
		return "", nil, false, false, errors.New("no GOort entrypoints found in base or candidate")
	}
	if strings.TrimSpace(requested) == "" {
		if len(all) > 1 {
			return "", all, false, false, fmt.Errorf("multiple entrypoints found (%s); --entrypoint is required", strings.Join(all, ", "))
		}
		ep := all[0]
		return ep, all, baseHas[ep], candHas[ep], nil
	}
	if !seen[requested] {
		return "", all, false, false, fmt.Errorf("requested entrypoint %q not found in base or candidate (available: %s)", requested, strings.Join(all, ", "))
	}
	return requested, all, baseHas[requested], candHas[requested], nil
}

func buildDirectionReport(dirName, meaning string, res DirectionRunResult, runErr error) DirectionReport {
	dr := DirectionReport{
		Direction:            dirName,
		CompatibilityMeaning: meaning,
		Findings:             []Finding{},
		Coverage:             "oasdiff_v1.42_oas31",
	}
	if runErr != nil {
		dr.Status = DecisionInvalid
		dr.ExecutionStatus = "FAILED"
		dr.Error = runErr.Error()
		return dr
	}
	dr.ExecutionStatus = "EXECUTED"
	for _, f := range res.Findings {
		f.Direction = dirName
		dr.Findings = append(dr.Findings, f)
		dr.Summary.Total++
		switch f.Severity {
		case "ERR":
			dr.Summary.Err++
		case "WARN":
			dr.Summary.Warn++
		case "INFO":
			dr.Summary.Info++
		default:
			dr.Summary.Unknown++
		}
	}
	if res.HasERR || dr.Summary.Err > 0 {
		dr.Status = "BREAKING"
	} else {
		dr.Status = "COMPATIBLE"
	}
	return dr
}

func synthesizeDecisions(rep *Report, authOptionChanged bool) {
	reasons := make([]string, 0)
	covNotes := make([]string, 0)

	fwdErr := rep.Directions.Forward.Summary.Err > 0
	revErr := rep.Directions.Reverse.Summary.Err > 0
	hasUnknownSev := rep.Directions.Forward.Summary.Unknown > 0 || rep.Directions.Reverse.Summary.Unknown > 0

	switch {
	case rep.Directions.Forward.Status == "NOT_APPLICABLE":
		rep.Decisions.OpenAPIDecision = "NOT_APPLICABLE"
	case fwdErr:
		rep.Decisions.OpenAPIDecision = DecisionBlock
	case rep.Inputs.CompatMode == CompatModeRolling && revErr:
		rep.Decisions.OpenAPIDecision = DecisionBlock
	case hasUnknownSev:
		rep.Decisions.OpenAPIDecision = DecisionReview
	default:
		rep.Decisions.OpenAPIDecision = "NO_BREAKING_CHANGE_DETECTED"
	}

	// §7.2 Decision synthesis (Ratchet floor can never be weakened by clean oasdiff).
	decision := DecisionPass
	nextAct := agc.ActionNone

	if rep.ContractDiff.Validity != "VALID" {
		decision = DecisionInvalid
		nextAct = agc.ActionFix
		reasons = append(reasons, "contract diff validity is not VALID")
	} else {
		if rep.Decisions.RatchetDecision == policy.DecisionBlock {
			decision = DecisionBlock
			nextAct = agc.ActionFix
			reasons = append(reasons, "Contract Ratchet Policy returned BLOCK")
		}
		if fwdErr {
			decision = DecisionBlock
			nextAct = agc.ActionFix
			reasons = append(reasons, fmt.Sprintf("forward oasdiff (OldClient -> NewServer) detected %d ERR findings", rep.Directions.Forward.Summary.Err))
		}
		if rep.Inputs.CompatMode == CompatModeRolling && revErr {
			decision = DecisionBlock
			nextAct = agc.ActionFix
			reasons = append(reasons, fmt.Sprintf("rolling compat-mode: reverse oasdiff (NewClient -> OldServer) detected %d ERR findings", rep.Directions.Reverse.Summary.Err))
		}
		if decision == DecisionPass {
			if rep.Decisions.RatchetDecision == policy.DecisionReview {
				decision = DecisionReview
				nextAct = agc.ActionEscalateToHuman
				reasons = append(reasons, "Contract Ratchet Policy requires REVIEW")
			}
			if authOptionChanged {
				decision = DecisionReview
				nextAct = agc.ActionEscalateToHuman
				reasons = append(reasons, "projection auth-scheme / cookie-name changed between base and candidate")
			}
			if hasUnknownSev {
				decision = DecisionReview
				nextAct = agc.ActionEscalateToHuman
				reasons = append(reasons, "oasdiff emitted finding(s) with UNKNOWN severity")
			}
			if rep.Directions.Forward.Status == "NOT_APPLICABLE" {
				decision = DecisionReview
				nextAct = agc.ActionEscalateToHuman
				reasons = append(reasons, "selected entrypoint is present on only one side; OpenAPI diff is NOT_APPLICABLE")
			}
		}
	}

	if rep.Inputs.CompatMode == CompatModeBackward && revErr {
		reasons = append(reasons, fmt.Sprintf("backward compat-mode allows reverse oasdiff ERR (%d findings); incompatible under rolling mode", rep.Directions.Reverse.Summary.Err))
	}
	if len(rep.Scope.UncomparedEntrypoints) > 0 {
		covNotes = append(covNotes, fmt.Sprintf("OpenAPI diff covers only %s; full-repo Ratchet evaluated all %d entrypoints (%s uncompared by OpenAPI)",
			rep.Scope.SelectedEntrypoint, len(rep.Scope.EvaluatedEntrypoints), strings.Join(rep.Scope.UncomparedEntrypoints, ", ")))
	}
	covNotes = append(covNotes, "oasdiff does not evaluate GOort extensions (x-goort-int64-range, x-goort-auth-assumption, x-goort-reliability, x-goort-implicit-head); Contract Ratchet remains authoritative for Security/Privacy/Reliability/int64.")

	rep.Decisions.LocalDecision = decision
	rep.Decisions.Reasons = reasons
	rep.Decisions.CoverageNotes = append(rep.Decisions.CoverageNotes, covNotes...)
	rep.NextAction = nextAct
}

func buildBaseReport(
	req Request,
	baseSet, candSet contracts.SnapshotSet,
	fullDiff contracts.DiffResult,
	polCfg policy.PolicyConfig,
	polRes policy.PolicyResult,
	polSource string,
	toolMeta ToolMeta,
	baselineVerif string,
) Report {
	flags := slices.Clone(req.BuildFlags)
	if flags == nil {
		flags = []string{}
	}
	changes := fullDiff.Changes
	if changes == nil {
		changes = []contracts.ChangeEvent{}
	}
	renames := fullDiff.RenameCandidates
	if renames == nil {
		renames = []contracts.RenameCandidate{}
	}
	polFindings := polRes.Findings
	if polFindings == nil {
		polFindings = []policy.Finding{}
	}

	return Report{
		ReportVersion: ReportVersion,
		Scope: ScopeSummary{
			SelectedEntrypoint:    req.Entrypoint,
			EvaluatedEntrypoints:  []string{},
			UncomparedEntrypoints: []string{},
		},
		Inputs: InputsSummary{
			GraphVersion:             agc.GraphVersion,
			SchemaIRVersion:          agc.SchemaIRVersion,
			ProjectionVersion:        openapi.ProjectionVersion,
			BaseAggregateDigest:      baseSet.AggregateDigest,
			CandidateAggregateDigest: candSet.AggregateDigest,
			BuildFlags:               flags,
			CompatMode:               req.CompatMode,
		},
		BaselineVerification: baselineVerif,
		Policy: PolicyMeta{
			ID:      polCfg.Profile,
			Version: polCfg.RuleSetVersion,
			Digest:  polRes.PolicyDigest,
			Source:  polSource,
		},
		Tool: toolMeta,
		ContractDiff: ContractDiffSummary{
			Validity:         fullDiff.Validity,
			ChangeSetDigest:  fullDiff.ChangeSetDigest,
			HasChanges:       fullDiff.HasChanges,
			Compatibility:    fullDiff.Compatibility,
			Changes:          changes,
			RenameCandidates: renames,
		},
		Decisions: DecisionsSummary{
			RatchetDecision: polRes.Decision,
			CompatMode:      req.CompatMode,
			Reasons:         []string{},
			CoverageNotes:   []string{},
			PolicyFindings:  polFindings,
		},
		Verification: VerificationScope{
			StaticAnalysis:        "PASS",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
			TrustTier:             "Tier 0 (local_untrusted)",
			Note:                  "Local check only; does not prove runtime registry parity, business authorization, or protected CI approval.",
		},
	}
}

func finalizeInvalid(
	res CompareResult,
	execMeta ExecutionMeta,
	totalStart time.Time,
	req Request,
	polCfg policy.PolicyConfig,
	polSource string,
	toolMeta ToolMeta,
	reason string,
) CompareResult {
	rep := buildBaseReport(req, contracts.SnapshotSet{}, contracts.SnapshotSet{}, contracts.DiffResult{Validity: "INVALID"}, polCfg, policy.PolicyResult{Decision: policy.DecisionInvalid}, polSource, toolMeta, BaselineSourceOnly)
	rep.Directions.Forward = DirectionReport{Direction: "base->candidate", Status: DecisionInvalid, ExecutionStatus: "NOT_RUN", Findings: []Finding{}}
	rep.Directions.Reverse = DirectionReport{Direction: "candidate->base", Status: DecisionInvalid, ExecutionStatus: "NOT_RUN", Findings: []Finding{}}
	rep.Decisions.OpenAPIDecision = DecisionInvalid
	rep.Decisions.LocalDecision = DecisionInvalid
	rep.Decisions.Reasons = []string{reason}
	rep.NextAction = agc.ActionFix
	rep.Verification.StaticAnalysis = "FAIL"
	out, _ := finalizeReport(res, rep, execMeta, totalStart)
	return out
}

func finalizeReport(res CompareResult, rep Report, execMeta ExecutionMeta, totalStart time.Time) (CompareResult, error) {
	execMeta.TotalMS = float64(time.Since(totalStart).Microseconds()) / 1000.0
	rep.SemanticDigest = ""
	b, err := schema.CanonicalJSON(rep)
	if err != nil {
		return res, err
	}
	sum := sha256.Sum256(b)
	rep.SemanticDigest = hex.EncodeToString(sum[:])
	res.Report = rep
	res.Execution = execMeta
	return res, nil
}

func fingerprintGoSources(root string) (string, error) {
	var rels []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if name == ".git" || name == ".goort" || name == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(name, ".go") || name == "go.mod" || name == "go.sum" {
			rel, err := filepath.Rel(root, p)
			if err != nil {
				return err
			}
			rels = append(rels, rel)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(rels)
	h := sha256.New()
	for _, rel := range rels {
		f, err := os.Open(filepath.Join(root, rel))
		if err != nil {
			return "", err
		}
		_, _ = fmt.Fprintf(h, "%s\x00", filepath.ToSlash(rel))
		_, copyErr := io.Copy(h, f)
		_ = f.Close()
		if copyErr != nil {
			return "", copyErr
		}
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
