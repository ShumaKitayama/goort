package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func runSnapshot(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var checkFlag, writeFlag, migrateFlag, migrateAutoFlag bool
	var contractsDir, fromDir, toDir string
	fs := flag.NewFlagSet("snapshot", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.BoolVar(&checkFlag, "check", false, "verify committed snapshots match Fresh AGC (default)")
	fs.BoolVar(&writeFlag, "write", false, "write canonical snapshots from Fresh AGC")
	fs.BoolVar(&migrateFlag, "migrate-v1-to-v2", false, "explicitly migrate goort.snapshot/v1 baseline to goort.snapshot/v2")
	fs.BoolVar(&migrateAutoFlag, "migrate", false, "explicitly migrate v1 or pre-Rev2 v2 baseline to current goort.snapshot/v2")
	fs.StringVar(&contractsDir, "contracts-dir", "", "contracts snapshot directory (default: <dir>/.goort/contracts)")
	fs.StringVar(&fromDir, "from", "", "source snapshot directory (for --migrate / --migrate-v1-to-v2)")
	fs.StringVar(&toDir, "to", "", "destination v2 snapshot directory (for --migrate / --migrate-v1-to-v2)")

	boolFlags := map[string]bool{
		"json": true, "no-cache": true, "check": true, "write": true, "migrate-v1-to-v2": true, "migrate": true, "h": true, "help": true,
	}
	if err := parseFlags(fs, args, boolFlags); err != nil {
		return failArgs("snapshot", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("snapshot", "text", err, stdout, stderr)
	}
	if migrateFlag || migrateAutoFlag {
		if checkFlag || writeFlag {
			return failArgs("snapshot", format, errors.New("--migrate / --migrate-v1-to-v2 cannot be combined with --check or --write"), stdout, stderr)
		}
		var rep contracts.MigrationReport
		if migrateFlag {
			rep, err = contracts.MigrateV1ToV2(fromDir, toDir)
		} else {
			rep, err = contracts.MigrateToCurrentV2(fromDir, toDir)
		}
		if err != nil {
			return failArgs("snapshot", format, err, stdout, stderr)
		}
		if format == "json" {
			env := protocol.NewEnvelope("snapshot")
			env.Status = "REVIEW"
			env.ExitCode = 0
			env.Data = map[string]any{"migration": rep}
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		fmt.Fprintf(stdout, "goort snapshot --migrate-v1-to-v2: OK apps=%d ops=%d unknownFields=%d v1=%s v2=%s (approvalRequired=%v)\n",
			rep.AppCount, rep.OperationCount, rep.UnclassifiedFieldsMarkedAsUnknown, rep.V1AggregateDigest, rep.V2AggregateDigest, rep.ApprovalRequired)
		return 0
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("snapshot", format, err, stdout, stderr)
	}
	if checkFlag && writeFlag {
		return failArgs("snapshot", format, errors.New("--check and --write cannot be used together"), stdout, stderr)
	}
	if !checkFlag && !writeFlag {
		checkFlag = true
	}
	if contractsDir == "" {
		contractsDir = filepath.Join(cf.dir, ".goort", "contracts")
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	// §12: Snapshot generation/checking MUST use Fresh AGC without reading/writing AGC cache.
	svc := agc.NewService()
	chk := svc.Check(runCtx, agc.CommonRequest{
		Dir:        cf.dir,
		Patterns:   fs.Args(),
		BuildFlags: cf.buildFlags(),
		NoCache:    true,
	})
	if chk.Analysis.LoadErr != nil {
		return handleLoadError(runCtx, "snapshot", format, chk.Analysis.LoadErr, &chk.Report, stdout, stderr)
	}

	candSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		if format == "json" {
			env := protocol.NewEnvelope("snapshot")
			env.Status = "INVALID"
			env.ExitCode = 1
			env.Verification = &protocol.VerificationSummary{
				StaticAnalysis:        "FAIL",
				RuntimeRegistryParity: "NOT_RUN",
				BusinessAuthorization: "UNKNOWN",
			}
			env.Diagnostics = chk.Diagnostics
			env.Execution = &chk.Report
			env.Error = err.Error()
			_ = protocol.EncodeJSON(stdout, env)
			return 1
		}
		fmt.Fprintf(stderr, "goort snapshot: %v\n", err)
		return 1
	}

	if writeFlag {
		plan, err := contracts.WriteSnapshotDir(contractsDir, candSet)
		if err != nil {
			return failArgs("snapshot", format, err, stdout, stderr)
		}
		data := map[string]any{
			"mode":            "write",
			"contractsDir":    contractsDir,
			"appCount":        len(candSet.Apps),
			"operationCount":  len(candSet.Operations),
			"aggregateDigest": candSet.AggregateDigest,
			"plan":            plan,
		}
		if format == "json" {
			env := protocol.NewEnvelope("snapshot")
			env.Status = "PASS"
			env.ExitCode = 0
			env.Scope = &protocol.ScopeInfo{Kind: "snapshot_write", Entrypoints: chk.Entrypoints}
			env.Verification = &protocol.VerificationSummary{
				StaticAnalysis:        "PASS",
				RuntimeRegistryParity: "NOT_RUN",
				BusinessAuthorization: "UNKNOWN",
			}
			env.Diagnostics = chk.Diagnostics
			env.Data = data
			env.Execution = &chk.Report
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		fmt.Fprintf(stdout, "goort snapshot --write: PASS apps=%d ops=%d added=%d updated=%d deleted=%d unchanged=%d digest=%s\n",
			len(candSet.Apps), len(candSet.Operations), len(plan.Added), len(plan.Updated), len(plan.Deleted), len(plan.Unchanged), candSet.AggregateDigest)
		return 0
	}

	// --check (read-only)
	baseSet, err := contracts.LoadSnapshotDir(contractsDir)
	if err != nil {
		bootstrap := errors.Is(err, contracts.ErrSnapshotDirNotFound)
		if format == "json" {
			env := protocol.NewEnvelope("snapshot")
			env.Status = "INVALID"
			env.ExitCode = 1
			env.Scope = &protocol.ScopeInfo{Kind: "snapshot_check", Entrypoints: chk.Entrypoints}
			env.Verification = &protocol.VerificationSummary{
				StaticAnalysis:        "PASS",
				RuntimeRegistryParity: "NOT_RUN",
				BusinessAuthorization: "UNKNOWN",
			}
			env.Diagnostics = chk.Diagnostics
			env.Data = map[string]any{
				"mode":              "check",
				"contractsDir":      contractsDir,
				"bootstrapRequired": bootstrap,
				"candidateDigest":   candSet.AggregateDigest,
				"inSync":            false,
			}
			env.Execution = &chk.Report
			env.Error = err.Error()
			_ = protocol.EncodeJSON(stdout, env)
			return 1
		}
		fmt.Fprintf(stderr, "goort snapshot --check: %v\n", err)
		return 1
	}

	inSync := baseSet.AggregateDigest == candSet.AggregateDigest && len(baseSet.NonCanonicalFiles) == 0
	exitCode := 0
	status := "PASS"
	var diffOut *contracts.DiffResult
	if !inSync {
		exitCode = 1
		status = "VIOLATED"
		d := contracts.DiffSnapshotSets(baseSet, candSet)
		diffOut = &d
	}

	if format == "json" {
		env := protocol.NewEnvelope("snapshot")
		env.Status = status
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{Kind: "snapshot_check", Entrypoints: chk.Entrypoints}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "PASS",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = chk.Diagnostics
		env.Data = map[string]any{
			"mode":              "check",
			"contractsDir":      contractsDir,
			"inSync":            inSync,
			"baselineDigest":    baseSet.AggregateDigest,
			"candidateDigest":   candSet.AggregateDigest,
			"nonCanonicalFiles": baseSet.NonCanonicalFiles,
			"diff":              diffOut,
		}
		env.Execution = &chk.Report
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort snapshot --check: %s inSync=%v baseline=%s candidate=%s\n",
		status, inSync, baseSet.AggregateDigest, candSet.AggregateDigest)
	return exitCode
}

func runDiff(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 && args[0] == "openapi" {
		return runDiffOpenAPI(ctx, args[1:], stdout, stderr)
	}
	var cf commonFlags
	var baseDir, candDir, operation, policyPath string
	fs := flag.NewFlagSet("diff", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&baseDir, "base", "", "baseline snapshot directory")
	fs.StringVar(&candDir, "candidate", "", "candidate snapshot directory (default: <dir>/.goort/contracts)")
	fs.StringVar(&operation, "operation", "", "filter displayed changes by operationId")
	fs.StringVar(&policyPath, "policy", "", "optional policy evaluation (builtin or path to .goort/policy.json)")

	if err := parseFlags(fs, args, commonBoolFlags); err != nil {
		return failArgs("diff", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("diff", "text", err, stdout, stderr)
	}
	if strings.TrimSpace(baseDir) == "" {
		return failArgs("diff", format, errors.New("--base=<snapshot-dir> is required (Git refs are not supported in P0d-1)"), stdout, stderr)
	}
	if candDir == "" {
		candDir = filepath.Join(cf.dir, ".goort", "contracts")
	}
	if ctx.Err() != nil {
		return handleLoadError(ctx, "diff", format, ctx.Err(), nil, stdout, stderr)
	}

	baseSet, bErr := contracts.LoadSnapshotDir(baseDir)
	if bErr != nil {
		return emitDiffInvalid(format, "baseline", bErr, stdout, stderr)
	}
	candSet, cErr := contracts.LoadSnapshotDir(candDir)
	if cErr != nil {
		return emitDiffInvalid(format, "candidate", cErr, stdout, stderr)
	}

	fullDiff := contracts.DiffSnapshotSets(baseSet, candSet)

	var polRes *policy.PolicyResult
	if policyPath != "" {
		cfg := policy.BuiltinDefaultPolicy()
		src := "builtin"
		if policyPath != "builtin" {
			loaded, err := policy.LoadPolicyFile(policyPath)
			if err != nil {
				return emitDiffInvalid(format, "policy", err, stdout, stderr)
			}
			cfg = loaded
			src = "file"
		}
		pr := policy.Evaluate(fullDiff, cfg, src)
		polRes = &pr
		fullDiff.PolicyEvaluation = string(pr.Decision)
		if pr.Validity != "VALID" {
			return emitDiffInvalid(format, "policy", errors.New("policy evaluation marked diff INVALID"), stdout, stderr)
		}
	}

	// Filter only displayed events if --entrypoint or --operation is specified;
	// fullDiff.ChangeSetDigest, BaselineDigest, CandidateDigest, and Compatibility remain over full sets.
	if cf.entrypoint != "" || operation != "" {
		filtered := make([]contracts.ChangeEvent, 0)
		for _, ch := range fullDiff.Changes {
			if cf.entrypoint != "" && ch.EntrypointID != cf.entrypoint {
				continue
			}
			if operation != "" && ch.OperationID != operation {
				continue
			}
			filtered = append(filtered, ch)
		}
		fullDiff.Changes = filtered
	}

	var dataOut any = fullDiff
	if polRes != nil {
		dataOut = map[string]any{
			"validity":         fullDiff.Validity,
			"baselineDigest":   fullDiff.BaselineDigest,
			"candidateDigest":  fullDiff.CandidateDigest,
			"changeSetDigest":  fullDiff.ChangeSetDigest,
			"hasChanges":       fullDiff.HasChanges,
			"compatibility":    fullDiff.Compatibility,
			"policyEvaluation": fullDiff.PolicyEvaluation,
			"changes":          fullDiff.Changes,
			"renameCandidates": fullDiff.RenameCandidates,
			"policy":           polRes,
		}
	}

	if format == "json" {
		env := protocol.NewEnvelope("diff")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Scope = &protocol.ScopeInfo{
			Kind:        "semantic_diff",
			Entrypoints: collectSnapshotEntrypoints(candSet),
			OperationID: operation,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "PASS",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Data = dataOut
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}

	fmt.Fprintf(stdout, "goort diff: validity=%s hasChanges=%v old->new=%s new->old=%s changes=%d renames=%d policy=%s\n",
		fullDiff.Validity, fullDiff.HasChanges, fullDiff.Compatibility.OldClientToNewServer,
		fullDiff.Compatibility.NewClientToOldServer, len(fullDiff.Changes), len(fullDiff.RenameCandidates), fullDiff.PolicyEvaluation)
	for _, ch := range fullDiff.Changes {
		fmt.Fprintf(stdout, "  [%s] %s/%s %s (%s -> %s)\n",
			ch.Kind, ch.EntrypointID, ch.OperationID, ch.ContractPath, ch.Compatibility.OldClientToNewServer, ch.Compatibility.NewClientToOldServer)
	}
	return 0
}

func emitDiffInvalid(format, side string, err error, stdout, stderr io.Writer) int {
	if format == "json" {
		env := protocol.NewEnvelope("diff")
		env.Status = "INVALID"
		env.ExitCode = 1
		env.Data = map[string]any{
			"validity":         "INVALID",
			"invalidSide":      side,
			"policyEvaluation": "NOT_RUN",
		}
		env.Error = err.Error()
		_ = protocol.EncodeJSON(stdout, env)
		return 1
	}
	fmt.Fprintf(stderr, "goort diff (%s invalid): %v\n", side, err)
	return 1
}

func collectSnapshotEntrypoints(set contracts.SnapshotSet) []string {
	out := make([]string, 0, len(set.Apps))
	for _, a := range set.Apps {
		out = append(out, a.EntrypointID)
	}
	return out
}
