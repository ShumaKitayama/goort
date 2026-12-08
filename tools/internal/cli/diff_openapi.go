package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapicompat"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

const defaultDiffOpenAPITimeout = 2 * time.Minute

func runDiffOpenAPI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var baseDir, policyPath, oasdiffBin, oasdiffSHA256 string
	var authScheme, authCookieName string
	var baseAuthScheme, baseAuthCookieName string
	var baseContracts, candContracts string
	var compatMode string
	var checkFlag bool

	fs := flag.NewFlagSet("diff openapi", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&baseDir, "base-dir", "", "baseline Go module directory (required)")
	fs.StringVar(&policyPath, "policy", "builtin", "policy source ('builtin' or path to .goort/policy.json)")
	fs.StringVar(&oasdiffBin, "oasdiff-bin", "", "explicit path to pinned oasdiff binary (or GOORT_OASDIFF_BIN)")
	fs.StringVar(&oasdiffSHA256, "oasdiff-sha256", "", "expected SHA-256 of pinned oasdiff binary (required, or GOORT_OASDIFF_SHA256)")
	fs.StringVar(&authScheme, "auth-scheme", "", "candidate auth scheme assumption (bearer|cookie)")
	fs.StringVar(&authCookieName, "auth-cookie-name", "", "candidate cookie name when --auth-scheme=cookie")
	fs.StringVar(&baseAuthScheme, "base-auth-scheme", "", "baseline auth scheme override (defaults to --auth-scheme)")
	fs.StringVar(&baseAuthCookieName, "base-auth-cookie-name", "", "baseline cookie name override")
	fs.StringVar(&baseContracts, "base-contracts", "", "baseline snapshot directory (default: <base-dir>/.goort/contracts)")
	fs.StringVar(&candContracts, "candidate-contracts", "", "candidate snapshot directory (default: <dir>/.goort/contracts)")
	fs.StringVar(&compatMode, "compat-mode", openapicompat.CompatModeBackward, "compatibility mode (backward|rolling)")
	fs.BoolVar(&checkFlag, "check", false, "return exit 1 on BLOCK, REVIEW, or INVALID and enforce snapshot sync")

	boolFlags := map[string]bool{
		"json":     true,
		"no-cache": true,
		"check":    true,
		"h":        true,
		"help":     true,
	}
	if err := parseFlags(fs, args, boolFlags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printDiffOpenAPIHelp(stdout)
			return 0
		}
		return failArgs("diff openapi", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("diff openapi", "text", err, stdout, stderr)
	}
	if baseDir == "" {
		return failArgs("diff openapi", format, errors.New("--base-dir is required"), stdout, stderr)
	}
	if cf.dir == "" {
		return failArgs("diff openapi", format, errors.New("--dir is required"), stdout, stderr)
	}
	if compatMode != openapicompat.CompatModeBackward && compatMode != openapicompat.CompatModeRolling {
		return failArgs("diff openapi", format, fmt.Errorf("invalid --compat-mode %q (expected backward or rolling)", compatMode), stdout, stderr)
	}
	if oasdiffBin == "" {
		oasdiffBin = os.Getenv("GOORT_OASDIFF_BIN")
	}
	if oasdiffBin == "" {
		return failArgs("diff openapi", format, errors.New("--oasdiff-bin is required (or set GOORT_OASDIFF_BIN)"), stdout, stderr)
	}
	if oasdiffSHA256 == "" {
		oasdiffSHA256 = os.Getenv("GOORT_OASDIFF_SHA256")
	}
	if strings.TrimSpace(oasdiffSHA256) == "" {
		return failArgs("diff openapi", format, errors.New("--oasdiff-sha256 is required (or set GOORT_OASDIFF_SHA256)"), stdout, stderr)
	}
	patterns := fs.Args()
	if checkFlag && len(patterns) > 0 && !(len(patterns) == 1 && patterns[0] == "./...") {
		return failArgs("diff openapi", format, errors.New("--check requires full-module evaluation (./...) so Contract Ratchet evaluates all Apps; narrowed package patterns are not allowed"), stdout, stderr)
	}
	if err := cf.validateTimeout(fs, defaultDiffOpenAPITimeout); err != nil {
		return failArgs("diff openapi", format, err, stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	res, err := openapicompat.Compare(runCtx, openapicompat.Request{
		BaseDir:               baseDir,
		CandidateDir:          cf.dir,
		Entrypoint:            cf.entrypoint,
		Patterns:              patterns,
		BuildFlags:            cf.buildFlags(),
		PolicyPath:            policyPath,
		OASDiffBin:            oasdiffBin,
		ExpectedOASDiffSHA256: oasdiffSHA256,
		AuthScheme:            authScheme,
		AuthCookieName:        authCookieName,
		BaseAuthScheme:        baseAuthScheme,
		BaseAuthCookieName:    baseAuthCookieName,
		BaseContractsDir:      baseContracts,
		CandidateContractsDir: candContracts,
		CompatMode:            compatMode,
		Check:                 checkFlag,
	})
	if err != nil {
		if runCtx.Err() != nil {
			return handleLoadError(runCtx, "diff openapi", format, err, nil, stdout, stderr)
		}
		return failArgs("diff openapi", format, err, stdout, stderr)
	}

	rep := res.Report
	exitCode := 0
	if rep.Decisions.LocalDecision == openapicompat.DecisionInvalid {
		exitCode = 1
	} else if checkFlag && rep.Decisions.LocalDecision != openapicompat.DecisionPass {
		exitCode = 1
	}

	diags := append([]agc.Diagnostic{}, res.BaseAGC.Diagnostics...)
	diags = append(diags, res.CandidateAGC.Diagnostics...)

	if format == "json" {
		env := protocol.NewEnvelope("diff openapi")
		env.Status = rep.Decisions.LocalDecision
		env.ExitCode = exitCode
		env.Scope = &protocol.ScopeInfo{
			Kind:        "openapi_compatibility",
			Entrypoints: []string{rep.Scope.SelectedEntrypoint},
			Projection:  openapicompat.ReportVersion,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        rep.Verification.StaticAnalysis,
			RuntimeRegistryParity: rep.Verification.RuntimeRegistryParity,
			BusinessAuthorization: rep.Verification.BusinessAuthorization,
		}
		env.Diagnostics = diags
		env.Data = map[string]any{
			"report":    rep,
			"execution": res.Execution,
		}
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "goort diff openapi (%s): %s ratchet=%s openapi=%s forward=%s(%d) reverse=%s(%d) baseline=%s digest=%s\n",
		compatMode,
		rep.Decisions.LocalDecision,
		rep.Decisions.RatchetDecision,
		rep.Decisions.OpenAPIDecision,
		rep.Directions.Forward.Status, rep.Directions.Forward.Summary.Total,
		rep.Directions.Reverse.Status, rep.Directions.Reverse.Summary.Total,
		rep.BaselineVerification,
		rep.SemanticDigest,
	)
	for _, r := range rep.Decisions.Reasons {
		fmt.Fprintf(stdout, "  reason: %s\n", r)
	}
	return exitCode
}

func printDiffOpenAPIHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: goort diff openapi [flags] [packages...]

Flags:
  --base-dir string                Baseline Go module directory (required)
  --dir string                     Candidate Go module directory (default ".")
  --entrypoint string              Entrypoint ID (required when multiple exist)
  --policy string                  Policy source: 'builtin' or path to policy.json (default "builtin")
  --oasdiff-bin string             Explicit path to pinned oasdiff binary (or GOORT_OASDIFF_BIN)
  --oasdiff-sha256 string          Expected SHA-256 of pinned oasdiff binary (required, or GOORT_OASDIFF_SHA256)
  --compat-mode string             Compatibility mode: backward or rolling (default "backward")
  --check                          Enforce snapshot sync and return exit 1 on BLOCK/REVIEW/INVALID
  --auth-scheme string             Candidate auth scheme assumption (bearer|cookie)
  --auth-cookie-name string        Candidate cookie name when --auth-scheme=cookie
  --base-auth-scheme string        Baseline auth scheme override
  --base-auth-cookie-name string   Baseline cookie name override
  --base-contracts string          Baseline snapshot directory
  --candidate-contracts string     Candidate snapshot directory
  --tags string                    Build tags passed to go/packages
  --timeout duration               Analysis and comparison timeout
  --format string                  Output format: text or json (default "text")
  --json                           Alias for --format=json`)
}
