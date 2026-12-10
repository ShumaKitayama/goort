package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"
	"runtime/debug"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/ratchet"
)

const ExitCancelled = 130

// Run executes the goort CLI with the given args (excluding argv[0]) and returns an exit code.
func Run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printHelp(stdout)
		return 0
	}

	sub := args[0]
	rest := args[1:]
	switch sub {
	case "help", "-h", "--help":
		printHelp(stdout)
		return 0
	case "version":
		return runVersion(rest, stdout, stderr)
	case "check":
		return runCheck(ctx, rest, stdout, stderr)
	case "graph":
		return runGraph(ctx, rest, stdout, stderr)
	case "impact":
		return runImpact(ctx, rest, stdout, stderr)
	case "explain":
		return runExplain(rest, stdout, stderr)
	case "cache":
		return runCache(rest, stdout, stderr)
	case "snapshot":
		return runSnapshot(ctx, rest, stdout, stderr)
	case "diff":
		return runDiff(ctx, rest, stdout, stderr)
	case "gate":
		return runGate(ctx, rest, stdout, stderr)
	case "gen":
		return runGen(ctx, rest, stdout, stderr)
	case "verify":
		return runVerify(ctx, rest, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "goort: unknown command %q\nRun 'goort help' for usage.\n", sub)
		return 2
	}
}

type commonFlags struct {
	format        string
	jsonFlag      bool
	dir           string
	entrypoint    string
	noCache       bool
	tags          string
	timeout       time.Duration
	maxCacheBytes int64
}

func registerCommonFlags(fs *flag.FlagSet, cf *commonFlags) {
	fs.StringVar(&cf.format, "format", "text", "output format (text|json)")
	fs.BoolVar(&cf.jsonFlag, "json", false, "output JSON (alias for --format=json)")
	fs.StringVar(&cf.dir, "dir", ".", "workspace directory")
	fs.StringVar(&cf.entrypoint, "entrypoint", "", "filter by entrypointId")
	fs.BoolVar(&cf.noCache, "no-cache", false, "disable AGC cache read/write")
	fs.StringVar(&cf.tags, "tags", "", "build tags")
	fs.DurationVar(&cf.timeout, "timeout", 0, "analysis timeout (e.g. 30s)")
	fs.Int64Var(&cf.maxCacheBytes, "max-bytes", 0, "max AGC cache size in bytes")
}

func (cf *commonFlags) resolveFormat() (string, error) {
	if cf.jsonFlag {
		if cf.format != "text" && cf.format != "json" {
			return "", fmt.Errorf("invalid --format %q", cf.format)
		}
		cf.format = "json"
	}
	if cf.format != "text" && cf.format != "json" {
		return "", fmt.Errorf("unsupported --format %q (expected text or json)", cf.format)
	}
	return cf.format, nil
}

func (cf *commonFlags) buildFlags() []string {
	if strings.TrimSpace(cf.tags) == "" {
		return nil
	}
	return []string{"-tags=" + strings.TrimSpace(cf.tags)}
}

func (cf *commonFlags) validateTimeout(fs *flag.FlagSet, defaultTimeout time.Duration) error {
	var set bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "timeout" {
			set = true
		}
	})
	if cf.timeout < 0 {
		return fmt.Errorf("invalid --timeout %s: must be positive", cf.timeout)
	}
	if defaultTimeout > 0 {
		if set && cf.timeout <= 0 {
			return fmt.Errorf("invalid --timeout %s: must be positive", cf.timeout)
		}
		if !set {
			cf.timeout = defaultTimeout
		}
	}
	return nil
}

func (cf *commonFlags) withTimeout(ctx context.Context) (context.Context, context.CancelFunc) {
	if cf.timeout > 0 {
		return context.WithTimeout(ctx, cf.timeout)
	}
	return ctx, func() {}
}

// reorderFlagsFirst allows flags to appear after positional arguments (e.g. `explain RULE --format=json`).
func reorderFlagsFirst(args []string, boolFlags map[string]bool) []string {
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			pos = append(pos, args[i+1:]...)
			break
		}
		if strings.HasPrefix(a, "-") && a != "-" {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if eq := strings.IndexByte(name, '='); eq >= 0 {
				continue
			}
			if !boolFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
		} else {
			pos = append(pos, a)
		}
	}
	return append(flags, pos...)
}

var commonBoolFlags = map[string]bool{
	"json":     true,
	"no-cache": true,
	"all":      true,
	"h":        true,
	"help":     true,
}

func parseFlags(fs *flag.FlagSet, args []string, boolFlags map[string]bool) error {
	fs.SetOutput(io.Discard)
	reordered := reorderFlagsFirst(args, boolFlags)
	return fs.Parse(reordered)
}

func failArgs(command, format string, err error, stdout, stderr io.Writer) int {
	if format == "json" {
		env := protocol.NewEnvelope(command)
		env.Status = "ERROR"
		env.ExitCode = 2
		env.Error = err.Error()
		_ = protocol.EncodeJSON(stdout, env)
		return 2
	}
	fmt.Fprintf(stderr, "goort %s: %v\n", command, err)
	return 2
}

func handleLoadError(ctx context.Context, command, format string, err error, rep *agc.ExecutionReport, stdout, stderr io.Writer) int {
	code := 2
	status := "ERROR"
	staticStatus := "ERROR"
	if ctx.Err() != nil && errors.Is(ctx.Err(), context.Canceled) {
		code = ExitCancelled
		status = "CANCELLED"
		staticStatus = "CANCELLED"
	}
	if format == "json" {
		env := protocol.NewEnvelope(command)
		env.Status = status
		env.ExitCode = code
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        staticStatus,
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Execution = rep
		env.Error = err.Error()
		_ = protocol.EncodeJSON(stdout, env)
		return code
	}
	fmt.Fprintf(stderr, "goort %s: %v\n", command, err)
	return code
}

func hasErrorDiag(diags []agc.Diagnostic, hasMandUnknown bool) bool {
	if hasMandUnknown {
		return true
	}
	for _, d := range diags {
		if d.Severity == agc.SeverityError {
			return true
		}
	}
	return false
}

func runCheck(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var ratchetFlag, bootstrapFlag bool
	var baseDir, candDir, policyPath string
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.BoolVar(&ratchetFlag, "ratchet", false, "enable P0d-2 Contract Ratchet 3-way reconciliation & policy check")
	fs.BoolVar(&bootstrapFlag, "bootstrap", false, "explicit initial baseline bootstrap (REVIEW)")
	fs.StringVar(&baseDir, "base", "", "baseline snapshot directory (required for --ratchet unless --bootstrap)")
	fs.StringVar(&candDir, "candidate", "", "candidate snapshot directory (default: <dir>/.goort/contracts)")
	fs.StringVar(&policyPath, "policy", "builtin", "policy source (builtin or path to .goort/policy.json)")

	checkBoolFlags := map[string]bool{
		"json": true, "no-cache": true, "ratchet": true, "bootstrap": true, "h": true, "help": true,
	}
	if err := parseFlags(fs, args, checkBoolFlags); err != nil {
		return failArgs("check", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("check", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("check", format, err, stdout, stderr)
	}
	patterns := fs.Args()

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	if ratchetFlag {
		if cf.entrypoint != "" || len(patterns) > 0 {
			return failArgs("check", format, errors.New("--ratchet requires full workspace scope (--entrypoint and package filters are forbidden)"), stdout, stderr)
		}
		ratRes, chk, exitCode := ratchet.EvaluateLocalRatchet(runCtx, ratchet.ReconcileRequest{
			Dir:          cf.dir,
			BuildFlags:   cf.buildFlags(),
			BaseDir:      baseDir,
			CandidateDir: candDir,
			PolicyPath:   policyPath,
			Bootstrap:    bootstrapFlag,
		})
		if exitCode == 2 || exitCode == ExitCancelled {
			if ratRes.Error != "" && format == "json" {
				return handleLoadError(runCtx, "check", format, errors.New(ratRes.Error), &chk.Report, stdout, stderr)
			}
			return failArgs("check", format, errors.New(ratRes.Error), stdout, stderr)
		}
		status := "PASS"
		staticVerdict := "PASS"
		if exitCode != 0 {
			status = "FAIL"
			if ratRes.Validity != "VALID" {
				staticVerdict = "FAIL"
			}
		}
		if format == "json" {
			env := protocol.NewEnvelope("check")
			env.Status = status
			env.ExitCode = exitCode
			env.Scope = &protocol.ScopeInfo{Kind: "contract_ratchet", Entrypoints: chk.Entrypoints}
			env.Verification = &protocol.VerificationSummary{
				StaticAnalysis:        staticVerdict,
				RuntimeRegistryParity: "NOT_RUN",
				BusinessAuthorization: "UNKNOWN",
			}
			env.Diagnostics = chk.Diagnostics
			env.Data = map[string]any{"ratchet": ratRes}
			env.Execution = &chk.Report
			if ratRes.Error != "" {
				env.Error = ratRes.Error
			}
			_ = protocol.EncodeJSON(stdout, env)
			return exitCode
		}
		fmt.Fprintf(stdout, "goort check --ratchet: validity=%s decision=%s approval=%s trustTier=%d\n",
			ratRes.Validity, ratRes.Decision, ratRes.ApprovalState, ratRes.TrustTier)
		if ratRes.Error != "" {
			fmt.Fprintf(stderr, "  error: %s\n", ratRes.Error)
		}
		return exitCode
	}

	svc := agc.NewService()
	res := svc.Check(runCtx, agc.CommonRequest{
		Dir:           cf.dir,
		Patterns:      patterns,
		BuildFlags:    cf.buildFlags(),
		EntrypointID:  cf.entrypoint,
		NoCache:       cf.noCache,
		MaxCacheBytes: cf.maxCacheBytes,
	})
	if res.Analysis.LoadErr != nil {
		return handleLoadError(runCtx, "check", format, res.Analysis.LoadErr, &res.Report, stdout, stderr)
	}

	exitCode := 0
	status := "PASS"
	staticVerdict := "PASS"
	if hasErrorDiag(res.Diagnostics, res.Analysis.HasMandatoryUnknown) {
		exitCode = 1
		status = "VIOLATED"
		staticVerdict = "FAIL"
	}

	if format == "json" {
		env := protocol.NewEnvelope("check")
		env.Status = status
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{
			Kind:        "static_analysis",
			Entrypoints: res.Entrypoints,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        staticVerdict,
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = res.Diagnostics
		env.Execution = &res.Report
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort check: %s (entrypoints=%d, diagnostics=%d, parity=NOT_RUN, mode=%s, %.1fms)\n",
		status, len(res.Entrypoints), len(res.Diagnostics), res.Report.CacheMode, res.Report.Phases.TotalMs)
	for _, d := range res.Diagnostics {
		fmt.Fprintf(stdout, "  [%s] %s (%s:%d): %s -> %s\n", d.Severity, d.RuleID, d.SourceLocation.File, d.SourceLocation.Line, d.Message, d.NextAction)
	}
	return exitCode
}

func runGraph(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var projection, operation string
	var limit int
	fs := flag.NewFlagSet("graph", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&projection, "projection", "all", "projection (all|contract|structure|evidence)")
	fs.StringVar(&operation, "operation", "", "single operationId")
	fs.IntVar(&limit, "limit", 0, "max operations to return (0 = unlimited)")

	if err := parseFlags(fs, args, commonBoolFlags); err != nil {
		return failArgs("graph", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("graph", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("graph", format, err, stdout, stderr)
	}
	patterns := fs.Args()

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	svc := agc.NewService()
	resp := svc.Graph(runCtx, agc.GraphRequest{
		CommonRequest: agc.CommonRequest{
			Dir:           cf.dir,
			Patterns:      patterns,
			BuildFlags:    cf.buildFlags(),
			EntrypointID:  cf.entrypoint,
			NoCache:       cf.noCache,
			MaxCacheBytes: cf.maxCacheBytes,
		},
		Projection: projection,
		Operation:  operation,
		Limit:      limit,
	})
	if resp.Analysis.LoadErr != nil {
		return handleLoadError(runCtx, "graph", format, resp.Analysis.LoadErr, &resp.Report, stdout, stderr)
	}

	exitCode := 0
	status := "PASS"
	staticVerdict := "PASS"
	if hasErrorDiag(resp.Diagnostics, resp.Analysis.HasMandatoryUnknown) {
		exitCode = 1
		status = "INCOMPLETE"
		staticVerdict = "FAIL"
	}

	if format == "json" {
		env := protocol.NewEnvelope("graph")
		env.Status = status
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{
			Kind:        "static_analysis",
			Entrypoints: resp.Entrypoints,
			OperationID: operation,
			Projection:  projection,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        staticVerdict,
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = resp.Diagnostics
		env.Data = resp.Page
		env.Execution = &resp.Report
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort graph: %s projection=%s entrypoints=%d operations=%d/%d truncated=%v (%.1fms)\n",
		status, resp.Page.Projection, len(resp.Entrypoints), resp.Page.ReturnedCount, resp.Page.TotalCount, resp.Page.Truncated, resp.Report.Phases.TotalMs)
	for _, d := range resp.Diagnostics {
		fmt.Fprintf(stdout, "  [%s] %s: %s\n", d.Severity, d.RuleID, d.Message)
	}
	return exitCode
}

func runImpact(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var target string
	fs := flag.NewFlagSet("impact", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&target, "target", "", "impact target: operation:<id> | package:<pkg> | type:<pkg.Type>")

	if err := parseFlags(fs, args, commonBoolFlags); err != nil {
		return failArgs("impact", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("impact", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("impact", format, err, stdout, stderr)
	}

	kind, id, ok := strings.Cut(target, ":")
	if !ok || kind == "" || id == "" {
		return failArgs("impact", format, fmt.Errorf("invalid --target %q (expected operation:<id>, package:<pkg>, or type:<pkg.Type>)", target), stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	svc := agc.NewService()
	resp := svc.Impact(runCtx, agc.ImpactRequest{
		CommonRequest: agc.CommonRequest{
			Dir:           cf.dir,
			Patterns:      fs.Args(),
			BuildFlags:    cf.buildFlags(),
			EntrypointID:  cf.entrypoint,
			NoCache:       cf.noCache,
			MaxCacheBytes: cf.maxCacheBytes,
		},
		TargetKind: kind,
		TargetID:   id,
	})
	if resp.Analysis.LoadErr != nil {
		return handleLoadError(runCtx, "impact", format, resp.Analysis.LoadErr, &resp.Report, stdout, stderr)
	}

	exitCode := 0
	status := "PASS"
	staticVerdict := "PASS"
	if hasErrorDiag(resp.Diagnostics, false) {
		exitCode = 1
		status = "INCOMPLETE"
		staticVerdict = "FAIL"
	}

	if format == "json" {
		env := protocol.NewEnvelope("impact")
		env.Status = status
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{
			Kind:        "static_impact",
			Entrypoints: resp.Entrypoints,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        staticVerdict,
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = resp.Diagnostics
		env.Data = resp.Impact
		env.Execution = &resp.Report
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort impact: target=%s:%s affectedOps=%d affectedPkgs=%d complete=%v\n",
		kind, id, len(resp.Impact.AffectedOperations), len(resp.Impact.AffectedPackages), resp.Impact.Complete)
	for _, op := range resp.Impact.AffectedOperations {
		fmt.Fprintf(stdout, "  op %s/%s (%s)\n", op.EntrypointID, op.OperationID, op.DependencyKind)
	}
	for _, d := range resp.Diagnostics {
		fmt.Fprintf(stdout, "  [%s] %s: %s\n", d.Severity, d.RuleID, d.Message)
	}
	return exitCode
}

func runExplain(args []string, stdout, stderr io.Writer) int {
	var format string
	var jsonFlag, allFlag bool
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.StringVar(&format, "format", "text", "output format (text|json)")
	fs.BoolVar(&jsonFlag, "json", false, "output JSON")
	fs.BoolVar(&allFlag, "all", false, "list all rules")

	if err := parseFlags(fs, args, commonBoolFlags); err != nil {
		return failArgs("explain", "text", err, stdout, stderr)
	}
	if jsonFlag {
		format = "json"
	}
	if format != "text" && format != "json" {
		return failArgs("explain", "text", fmt.Errorf("unsupported --format %q", format), stdout, stderr)
	}

	if allFlag {
		agcRules := agc.AllRules()
		ratchetRules := policy.AllRatchetRules()
		if format == "json" {
			combined := make([]any, 0, len(agcRules)+len(ratchetRules))
			for _, r := range agcRules {
				combined = append(combined, r)
			}
			for _, r := range ratchetRules {
				combined = append(combined, r)
			}
			env := protocol.NewEnvelope("explain")
			env.Status = "PASS"
			env.ExitCode = 0
			env.Data = combined
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		for _, r := range agcRules {
			fmt.Fprintf(stdout, "%-22s [%-5s] %s\n", r.RuleID, r.DefaultSeverity, r.Title)
		}
		for _, r := range ratchetRules {
			fmt.Fprintf(stdout, "%-22s [%-5s] %s\n", r.RuleID, r.DefaultDecision, r.Title)
		}
		return 0
	}

	pos := fs.Args()
	if len(pos) != 1 {
		return failArgs("explain", format, fmt.Errorf("expected exactly one <ruleId> or --all"), stdout, stderr)
	}
	ruleID := pos[0]
	if rSpec, ok := policy.LookupRatchetRule(ruleID); ok {
		if format == "json" {
			env := protocol.NewEnvelope("explain")
			env.Status = "PASS"
			env.ExitCode = 0
			env.Data = rSpec
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		fmt.Fprintf(stdout, "%s — %s (%s / %s)\n  Description: %s\n  Rationale: %s\n  Remediation: %s\n  NextAction: %s\n",
			rSpec.RuleID, rSpec.Title, rSpec.Axis, rSpec.DefaultDecision, rSpec.Description, rSpec.Rationale, rSpec.Remediation, rSpec.NextAction)
		return 0
	}
	spec, ok := agc.NewService().Explain(ruleID)
	if !ok {
		diag := agc.Diagnostic{
			SchemaVersion: agc.GraphVersion,
			RuleID:        "GOORT-EXPLAIN-001",
			Severity:      agc.SeverityError,
			Axis:          "structure",
			Verdict:       agc.VerdictUnknown,
			Evidence:      agc.Evidence{Kind: agc.EvidenceStatic, Enforcement: agc.EnforcementUnknown, Coverage: "rule_catalog"},
			Message:       fmt.Sprintf("Unknown ruleId %q.", ruleID),
			Remediation:   "Run 'goort explain --all' to list all supported rules.",
			NextAction:    agc.ActionFix,
		}
		if format == "json" {
			env := protocol.NewEnvelope("explain")
			env.Status = "ERROR"
			env.ExitCode = 1
			env.Diagnostics = []agc.Diagnostic{diag}
			_ = protocol.EncodeJSON(stdout, env)
			return 1
		}
		fmt.Fprintf(stderr, "goort explain: unknown ruleId %q\n", ruleID)
		return 1
	}

	if format == "json" {
		env := protocol.NewEnvelope("explain")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Data = spec
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}
	fmt.Fprintf(stdout, "%s — %s (%s / %s)\n  Description: %s\n  Scope: %s\n  Condition: %s\n  Safe Pattern: %s\n  NextAction: %s\n",
		spec.RuleID, spec.Title, spec.Axis, spec.DefaultSeverity, spec.Description, spec.Scope, spec.DetectionCondition, spec.SafePattern, spec.NextAction)
	return 0
}

func runCache(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return failArgs("cache", "text", fmt.Errorf("expected subcommand 'status' or 'clear'"), stdout, stderr)
	}
	sub := args[0]
	var cf commonFlags
	fs := flag.NewFlagSet("cache "+sub, flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	if err := parseFlags(fs, args[1:], commonBoolFlags); err != nil {
		return failArgs("cache", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("cache", "text", err, stdout, stderr)
	}

	svc := agc.NewService()
	switch sub {
	case "status":
		info, err := svc.CacheStatus(cf.dir, cf.maxCacheBytes)
		if err != nil {
			return failArgs("cache", format, err, stdout, stderr)
		}
		if format == "json" {
			env := protocol.NewEnvelope("cache.status")
			env.Status = "PASS"
			env.ExitCode = 0
			env.Data = info
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		fmt.Fprintf(stdout, "cache path=%s exists=%v files=%d size=%dB max=%dB overLimit=%v\n",
			info.Path, info.Exists, info.FileCount, info.SizeBytes, info.MaxBytes, info.OverLimit)
		return 0
	case "clear":
		clearedPath, err := svc.CacheClear(cf.dir)
		if err != nil {
			return failArgs("cache", format, err, stdout, stderr)
		}
		if format == "json" {
			env := protocol.NewEnvelope("cache.clear")
			env.Status = "PASS"
			env.ExitCode = 0
			env.Data = map[string]any{"clearedPath": clearedPath, "cleared": true}
			_ = protocol.EncodeJSON(stdout, env)
			return 0
		}
		fmt.Fprintf(stdout, "cleared AGC cache at %s\n", clearedPath)
		return 0
	default:
		return failArgs("cache", format, fmt.Errorf("unknown cache subcommand %q (expected status or clear)", sub), stdout, stderr)
	}
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	var format string
	var jsonFlag bool
	fs := flag.NewFlagSet("version", flag.ContinueOnError)
	fs.StringVar(&format, "format", "text", "output format (text|json)")
	fs.BoolVar(&jsonFlag, "json", false, "output JSON")
	if err := parseFlags(fs, args, commonBoolFlags); err != nil {
		return failArgs("version", "text", err, stdout, stderr)
	}
	if jsonFlag {
		format = "json"
	}

	commit := "unknown"
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && s.Value != "" {
				commit = s.Value
			}
		}
	}

	info := map[string]string{
		"cliVersion":      protocol.CLIVersion,
		"agcVersion":      agc.GraphVersion,
		"protocolVersion": protocol.ProtocolVersion,
		"schemaIRVersion": agc.SchemaIRVersion,
		"ruleSetVersion":  agc.RuleSetVersion,
		"cacheVersion":    agc.CacheSchemaVersion,
		"goVersion":       runtime.Version(),
		"commit":          commit,
	}

	if format == "json" {
		env := protocol.NewEnvelope("version")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Data = info
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}
	fmt.Fprintf(stdout, "goort %s (agc=%s protocol=%s schema=%s rules=%s cache=%s go=%s commit=%s)\n",
		info["cliVersion"], info["agcVersion"], info["protocolVersion"], info["schemaIRVersion"],
		info["ruleSetVersion"], info["cacheVersion"], info["goVersion"], info["commit"])
	return 0
}

func printHelp(w io.Writer) {
	fmt.Fprint(w, `goort — Harness-Native Fullstack Framework CLI (v0.1-P0c-3)

Usage:
  goort <command> [flags] [packages]

Commands:
  check         Verify static contracts, schemas, auth, privacy, and reliability rules
  graph         Retrieve Canonical Application Graph (all/contract/structure/evidence/operation)
  impact        Analyze static impact for operation:<id>, package:<pkg>, or type:<pkg.Type>
  explain       Explain a diagnostic ruleId from the canonical Rule Catalog
  cache status  Show AGC cache usage and capacity status
  cache clear   Safely remove GOort-managed AGC cache
  snapshot      Check (--check) or write (--write) canonical contract snapshots
  diff          Compare baseline and candidate contract snapshot directories
  gate          Run Independent Outer Harness Gate verification
  gen           Generate artifacts from Fresh AGC (e.g. 'goort gen openapi')
  verify        Run Unified Verification Harness (--fast or --full)
  version       Show CLI, AGC, Protocol, Schema IR, Rule Set, and Cache versions
  help          Show this help message

Common Flags:
  --format=text|json   Output format (default: text; --json is an alias)
  --dir=<path>         Workspace directory (default: .)
  --entrypoint=<id>    Filter by entrypointId
  --no-cache           Disable AGC cache read/write
  --tags=<tags>        Go build tags
  --timeout=<dur>      Analysis timeout (e.g. 30s)

Exit Codes:
  0    Success (no ERROR diagnostics or mandatory UNKNOWN)
  1    Static violation, mandatory UNKNOWN, or missing/ambiguous target
  2    Invalid arguments, toolchain/load error, or timeout
  130  Interrupted (SIGINT/SIGTERM)
`)
}
