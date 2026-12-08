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
	"github.com/ShumaKitayama/goort/tools/internal/sdkgen"
)

func runGenSDK(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var outDir, title, apiVersion, authScheme, authCookieName, toolchainDir, nodeBin string
	var checkFlag bool

	fs := flag.NewFlagSet("gen sdk", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&outDir, "out", "", "target TypeScript SDK directory (required; stdout '-' forbidden)")
	fs.BoolVar(&checkFlag, "check", false, "verify existing SDK directory matches Fresh AGC projection without writing")
	fs.StringVar(&title, "title", "", "OpenAPI info.title override")
	fs.StringVar(&apiVersion, "api-version", "0.1.0", "OpenAPI info.version")
	fs.StringVar(&authScheme, "auth-scheme", "", "auth scheme assumption (bearer or cookie)")
	fs.StringVar(&authCookieName, "auth-cookie-name", "", "cookie name when --auth-scheme=cookie")
	fs.StringVar(&toolchainDir, "toolchain-dir", "", "explicit path to pinned sdkgen toolchain directory (or GOORT_SDKGEN_DIR)")
	fs.StringVar(&nodeBin, "node-bin", "", "explicit path to node binary")

	boolFlags := map[string]bool{
		"json":     true,
		"no-cache": true,
		"check":    true,
		"h":        true,
		"help":     true,
	}
	if err := parseFlags(fs, args, boolFlags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printGenSDKHelp(stdout)
			return 0
		}
		return failArgs("gen sdk", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("gen sdk", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, sdkgen.DefaultGenerateTimeout); err != nil {
		return failArgs("gen sdk", format, err, stdout, stderr)
	}
	if strings.TrimSpace(outDir) == "" {
		return failArgs("gen sdk", format, errors.New("--out is required (dedicated directory path)"), stdout, stderr)
	}
	if outDir == "-" {
		return failArgs("gen sdk", format, errors.New("--out=- (stdout) is forbidden for goort gen sdk"), stdout, stderr)
	}
	patterns := fs.Args()
	if len(patterns) > 0 && !(len(patterns) == 1 && patterns[0] == "./...") {
		return failArgs("gen sdk", format, errors.New("package pattern filtering is forbidden for goort gen sdk; full-module evaluation (./...) is required"), stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	res, err := sdkgen.Generate(runCtx, sdkgen.Request{
		Dir:            cf.dir,
		Entrypoint:     cf.entrypoint,
		Patterns:       patterns,
		OutDir:         outDir,
		Check:          checkFlag,
		Title:          title,
		APIVersion:     apiVersion,
		AuthScheme:     authScheme,
		AuthCookieName: authCookieName,
		BuildFlags:     cf.buildFlags(),
		ToolchainDir:   toolchainDir,
		NodeBin:        nodeBin,
	})
	if err != nil {
		if runCtx.Err() != nil {
			return handleLoadError(runCtx, "gen sdk", format, err, &res.AGCResult.Report, stdout, stderr)
		}
		return failGenSDK(format, res, err, stdout, stderr)
	}

	if format == "json" {
		env := protocol.NewEnvelope("gen sdk")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Scope = &protocol.ScopeInfo{
			Kind:        "typescript_sdk",
			Entrypoints: []string{res.Report.EntrypointID},
			Projection:  sdkgen.ReportVersion,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        res.Report.Verification.StaticAnalysis,
			RuntimeRegistryParity: res.Report.Verification.RuntimeRegistryParity,
			BusinessAuthorization: res.Report.Verification.BusinessAuthorization,
		}
		env.Diagnostics = res.AGCResult.Diagnostics
		env.Data = map[string]any{
			"report":    res.Report,
			"execution": res.Execution,
		}
		env.Execution = &res.AGCResult.Report
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}

	action := "generated"
	if checkFlag {
		action = "verified"
	}
	fmt.Fprintf(stdout, "goort gen sdk (%s): PASS entrypoint=%s ops=%d files=%d digest=%s runtimeValidation=%s\n",
		action, res.Report.EntrypointID, res.Report.Output.OperationCount, res.Report.Output.FileCount,
		res.Report.Output.AggregateDigest, res.Report.Verification.RuntimeResponseValidation)
	return 0
}

func failGenSDK(format string, res sdkgen.Result, err error, stdout, stderr io.Writer) int {
	if format == "json" {
		env := protocol.NewEnvelope("gen sdk")
		env.Status = "FAIL"
		env.ExitCode = 1
		if res.Report.EntrypointID != "" {
			env.Scope = &protocol.ScopeInfo{
				Kind:        "typescript_sdk",
				Entrypoints: []string{res.Report.EntrypointID},
				Projection:  sdkgen.ReportVersion,
			}
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        res.Report.Verification.StaticAnalysis,
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = res.AGCResult.Diagnostics
		env.Data = map[string]any{
			"report":    res.Report,
			"execution": res.Execution,
		}
		if len(res.AGCResult.Diagnostics) > 0 || res.AGCResult.Report.CacheMode != "" {
			env.Execution = &res.AGCResult.Report
		}
		env.Error = err.Error()
		_ = protocol.EncodeJSON(stdout, env)
		return 1
	}
	for _, d := range res.AGCResult.Diagnostics {
		if d.Severity == agc.SeverityError {
			fmt.Fprintf(stderr, "  [%s] %s (%s:%d): %s\n", d.Severity, d.RuleID, d.SourceLocation.File, d.SourceLocation.Line, d.Message)
		}
	}
	fmt.Fprintf(stderr, "goort gen sdk: %v\n", err)
	return 1
}

func printGenSDKHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: goort gen sdk [flags]

Flags:
  --dir string               Target Go module directory (default ".")
  --entrypoint string        Entrypoint ID (required when multiple entrypoints exist)
  --out string               Target TypeScript SDK directory (required; '-' forbidden)
  --check                    Verify existing SDK directory matches Fresh AGC projection
  --title string             OpenAPI info.title override
  --api-version string       OpenAPI info.version (default "0.1.0")
  --auth-scheme string       Auth scheme assumption (bearer or cookie)
  --auth-cookie-name string  Cookie name when --auth-scheme=cookie
  --toolchain-dir string     Pinned sdkgen toolchain directory (or GOORT_SDKGEN_DIR)
  --node-bin string          Explicit node binary path
  --tags string              Build tags passed to go/packages
  --timeout duration         Generation timeout (default 2m)
  --format string            Output format: text or json (default "text")
  --json                     Alias for --format=json`)
}
