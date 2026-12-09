package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/verify"
)

var forbiddenVerifyFlags = []string{
	"trusted",
	"tier",
	"trust-tier",
	"approved",
	"skip-required-verification",
	"parity-result",
}

func runVerify(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	// §9 / D01: Reject self-attested trust/approval/parity flags before parsing.
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		trimmed := strings.TrimLeft(arg, "-")
		name, _, _ := strings.Cut(trimmed, "=")
		lower := strings.ToLower(name)
		for _, forb := range forbiddenVerifyFlags {
			if lower == forb {
				return failArgs("verify", detectFormatHint(args), fmt.Errorf("forbidden self-attested flag --%s is not permitted", name), stdout, stderr)
			}
		}
	}

	var cf commonFlags
	var fastFlag, fullFlag, bootstrapFlag, sequentialFlag bool
	var contractsDir, baseContractsDir, baseDir, policyPath string
	var openAPIPath, sdkDir, authScheme, authCookieName string
	var oasdiffBin, oasdiffSHA256, toolchainDir, nodeBin string
	var candidateTrust, requireStages, excludeStages string

	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.BoolVar(&fastFlag, "fast", false, "run Fast verification (incremental AGC + provisional checks)")
	fs.BoolVar(&fullFlag, "full", false, "run Full verification (Fresh AGC + Snapshot + Go tests + configured checks)")
	fs.BoolVar(&sequentialFlag, "sequential", false, "disable parallel stage execution in Full mode")
	fs.StringVar(&contractsDir, "contracts", "", "candidate contracts snapshot directory (default: <dir>/.goort/contracts)")
	fs.StringVar(&baseContractsDir, "base-contracts", "", "baseline contracts snapshot directory")
	fs.StringVar(&baseDir, "base-dir", "", "baseline Go module directory for OpenAPI compatibility")
	fs.StringVar(&policyPath, "policy", "builtin", "policy source ('builtin' or path to .goort/policy.json)")
	fs.BoolVar(&bootstrapFlag, "bootstrap", false, "explicit initial contract bootstrap (REVIEW)")
	fs.StringVar(&openAPIPath, "openapi", "", "committed OpenAPI JSON file for drift check")
	fs.StringVar(&sdkDir, "sdk-dir", "", "committed TypeScript SDK directory for drift/typecheck")
	fs.StringVar(&authScheme, "auth-scheme", "", "auth scheme assumption (bearer|cookie)")
	fs.StringVar(&authCookieName, "auth-cookie-name", "", "cookie name when --auth-scheme=cookie")
	fs.StringVar(&oasdiffBin, "oasdiff-bin", "", "pinned oasdiff binary path (or GOORT_OASDIFF_BIN)")
	fs.StringVar(&oasdiffSHA256, "oasdiff-sha256", "", "expected SHA-256 of pinned oasdiff binary (or GOORT_OASDIFF_SHA256)")
	fs.StringVar(&toolchainDir, "toolchain-dir", "", "pinned sdkgen toolchain directory (or GOORT_SDKGEN_DIR)")
	fs.StringVar(&nodeBin, "node-bin", "", "explicit node binary path")
	fs.StringVar(&candidateTrust, "candidate-trust", "trusted", "candidate trust classification (trusted|untrusted)")
	fs.StringVar(&requireStages, "require-stage", "", "comma-separated stageIds to require")
	fs.StringVar(&excludeStages, "exclude-stage", "", "comma-separated optional stageIds to exclude")

	verifyBoolFlags := map[string]bool{
		"json":       true,
		"no-cache":   true,
		"fast":       true,
		"full":       true,
		"bootstrap":  true,
		"sequential": true,
		"h":          true,
		"help":       true,
	}
	if err := parseFlags(fs, args, verifyBoolFlags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printVerifyHelp(stdout)
			return 0
		}
		return failArgs("verify", detectFormatHint(args), err, stdout, stderr)
	}

	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("verify", "text", err, stdout, stderr)
	}

	if fastFlag && fullFlag {
		return failArgs("verify", format, errors.New("--fast and --full cannot be used together"), stdout, stderr)
	}
	if !fastFlag && !fullFlag {
		return failArgs("verify", format, errors.New("verification mode is required: pass either --fast or --full"), stdout, stderr)
	}

	mode := verify.ModeFast
	defaultTimeout := verify.DefaultFastTimeout
	if fullFlag {
		mode = verify.ModeFull
		defaultTimeout = verify.DefaultFullTimeout
	}
	if err := cf.validateTimeout(fs, defaultTimeout); err != nil {
		return failArgs("verify", format, err, stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	report, exitCode := verify.Run(runCtx, verify.Request{
		Dir:                   cf.dir,
		Mode:                  mode,
		Entrypoint:            cf.entrypoint,
		Patterns:              fs.Args(),
		BuildFlags:            cf.buildFlags(),
		NoCache:               cf.noCache,
		MaxCacheBytes:         cf.maxCacheBytes,
		Timeout:               cf.timeout,
		Sequential:            sequentialFlag,
		ContractsDir:          contractsDir,
		BaseContractsDir:      baseContractsDir,
		BaseDir:               baseDir,
		PolicyPath:            policyPath,
		Bootstrap:             bootstrapFlag,
		OpenAPIPath:           openAPIPath,
		SDKDir:                sdkDir,
		AuthScheme:            authScheme,
		AuthCookieName:        authCookieName,
		OASDiffBin:            oasdiffBin,
		ExpectedOASDiffSHA256: oasdiffSHA256,
		ToolchainDir:          toolchainDir,
		NodeBin:               nodeBin,
		CandidateTrust:        candidateTrust,
		RequireStages:         splitCommaList(requireStages),
		ExcludeStages:         splitCommaList(excludeStages),
	})

	if format == "json" {
		env := protocol.NewEnvelope("verify")
		env.Status = report.OverallStatus
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{
			Kind:        report.VerificationScope.Kind,
			Entrypoints: report.VerificationScope.Entrypoints,
			Projection:  verify.ReportVersion,
		}
		env.Verification = buildVerifySummary(report)
		diags := make([]agc.Diagnostic, 0, len(report.Diagnostics))
		for _, d := range report.Diagnostics {
			diags = append(diags, d.Diagnostic)
		}
		env.Diagnostics = diags
		env.Data = report
		env.Execution = report.Execution.AGCReport
		if report.Error != "" {
			env.Error = report.Error
		}
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort verify (%s): %s trustTier=%d ratchet=%s stages=%d total=%.1fms\n",
		report.VerificationMode, report.OverallStatus, report.TrustTier,
		report.RatchetDecision.Decision, len(report.StageResults), report.Execution.TotalMs)
	for _, sr := range report.StageResults {
		fmt.Fprintf(stdout, "  [%s] %s (%s, %.1fms)%s\n",
			sr.Status, sr.StageID, sr.ExecutionMode, sr.DurationMs,
			formatStageDetail(sr.Summary, sr.Error))
	}
	for _, na := range report.NextActions {
		fmt.Fprintf(stdout, "  nextAction=%s stage=%s: %s\n", na.Action, na.SourceStage, na.Message)
	}
	if report.Error != "" {
		fmt.Fprintf(stderr, "goort verify: %s\n", report.Error)
	}
	return exitCode
}

func formatStageDetail(summary, errMsg string) string {
	if errMsg != "" {
		return " — " + errMsg
	}
	if summary != "" {
		return " — " + summary
	}
	return ""
}

func buildVerifySummary(rep verify.VerificationReport) *protocol.VerificationSummary {
	staticStatus := "NOT_RUN"
	parityStatus := "NOT_RUN"
	for _, r := range rep.StageResults {
		switch r.StageID {
		case verify.StageStaticDiagnostics:
			staticStatus = string(r.Status)
		case verify.StageRuntimeRegistryParity:
			parityStatus = string(r.Status)
		}
	}
	return &protocol.VerificationSummary{
		StaticAnalysis:        staticStatus,
		RuntimeRegistryParity: parityStatus,
		BusinessAuthorization: "UNKNOWN",
	}
}

func splitCommaList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var out []string
	for part := range strings.SplitSeq(raw, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func detectFormatHint(args []string) string {
	for i, a := range args {
		if a == "--json" || a == "-json" || a == "--format=json" || a == "-format=json" {
			return "json"
		}
		if (a == "--format" || a == "-format") && i+1 < len(args) && args[i+1] == "json" {
			return "json"
		}
	}
	return "text"
}

func printVerifyHelp(w io.Writer) {
	fmt.Fprint(w, `Usage: goort verify --fast|--full [flags]

Modes (mutually exclusive, one required):
  --fast                 Incremental AGC + static diagnostics + impact + provisional checks
  --full                 Fresh AGC + snapshot check + Go build/vet/test + configured checks

Flags:
  --dir=<path>           Workspace directory (default: .)
  --entrypoint=<id>      Filter scope metadata (static analysis still checks all entrypoints)
  --contracts=<dir>      Candidate snapshots directory (default: <dir>/.goort/contracts)
  --base-contracts=<dir> Baseline snapshots directory for Ratchet
  --base-dir=<dir>       Baseline Go module directory for OpenAPI compatibility
  --policy=<path>        Policy source ('builtin' or path to policy.json)
  --bootstrap            Explicit initial baseline bootstrap (yields REVIEW)
  --openapi=<file>       Committed OpenAPI JSON file for drift check
  --sdk-dir=<dir>        Committed TypeScript SDK directory for drift/typecheck
  --sequential           Run Full stages sequentially instead of parallel waves
  --timeout=<dur>        Overall verification timeout
  --format=text|json     Output format (default: text; --json is an alias)
`)
}
