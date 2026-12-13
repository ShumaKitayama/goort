package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/agentdoc"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func runGenAgents(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var outPath, contractsDir, openAPIList, sdkDirList, workflowDoc, readmePath, authScheme, authCookieName string
	var checkFlag bool
	var maxLines int

	fs := flag.NewFlagSet("gen agents", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&outPath, "out", "", "target AGENTS.md path (required; stdout '-' forbidden)")
	fs.BoolVar(&checkFlag, "check", false, "verify existing AGENTS.md without writing")
	fs.StringVar(&contractsDir, "contracts", "", "canonical contracts snapshot directory")
	fs.StringVar(&openAPIList, "openapi", "", "comma-separated OpenAPI JSON paths")
	fs.StringVar(&sdkDirList, "sdk-dir", "", "comma-separated generated TypeScript SDK directories")
	fs.StringVar(&workflowDoc, "workflow-doc", "", "path to AI workflow documentation")
	fs.StringVar(&readmePath, "readme", "", "path to example README.md")
	fs.StringVar(&authScheme, "auth-scheme", "", "auth scheme assumption for OpenAPI example commands (bearer or cookie)")
	fs.StringVar(&authCookieName, "auth-cookie-name", "", "cookie name when --auth-scheme=cookie")
	fs.IntVar(&maxLines, "max-lines", agentdoc.DefaultMaxLines, "maximum allowed lines in AGENTS.md (1..100)")

	boolFlags := map[string]bool{
		"json":     true,
		"no-cache": true,
		"check":    true,
		"h":        true,
		"help":     true,
	}
	if err := parseFlags(fs, args, boolFlags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printGenAgentsHelp(stdout)
			return 0
		}
		return failArgs("gen agents", detectFormatHint(args), err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("gen agents", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("gen agents", format, err, stdout, stderr)
	}
	if strings.TrimSpace(outPath) == "" {
		return failArgs("gen agents", format, errors.New("--out is required"), stdout, stderr)
	}
	if outPath == "-" {
		return failArgs("gen agents", format, errors.New("--out=- (stdout) is forbidden for goort gen agents"), stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	if checkFlag {
		chkRep, err := agentdoc.Check(runCtx, agentdoc.CheckRequest{
			Dir:        cf.dir,
			AgentsPath: outPath,
			Patterns:   fs.Args(),
			BuildFlags: cf.buildFlags(),
			MaxLines:   maxLines,
		})
		if err != nil {
			return handleLoadError(runCtx, "gen agents", format, err, &chkRep.AGCResult.Report, stdout, stderr)
		}
		if len(chkRep.Diagnostics) > 0 {
			return emitGenAgentsViolated(format, chkRep, stdout, stderr)
		}
	}

	res, err := agentdoc.Generate(runCtx, agentdoc.GenerateRequest{
		Dir:            cf.dir,
		OutPath:        outPath,
		Check:          checkFlag,
		Entrypoint:     cf.entrypoint,
		Patterns:       fs.Args(),
		BuildFlags:     cf.buildFlags(),
		ContractsDir:   contractsDir,
		OpenAPIPaths:   splitCommaList(openAPIList),
		SDKDirs:        splitCommaList(sdkDirList),
		WorkflowDoc:    workflowDoc,
		ReadmePath:     readmePath,
		AuthScheme:     authScheme,
		AuthCookieName: authCookieName,
		MaxLines:       maxLines,
	})
	if err != nil {
		if runCtx.Err() != nil {
			return handleLoadError(runCtx, "gen agents", format, err, &res.AGCResult.Report, stdout, stderr)
		}
		if format == "json" {
			env := protocol.NewEnvelope("gen agents")
			env.Status = "VIOLATED"
			env.ExitCode = 1
			env.Scope = &protocol.ScopeInfo{
				Kind:        "agent_doc",
				Entrypoints: res.Report.Entrypoints,
				Projection:  agentdoc.ReportVersion,
			}
			env.Verification = &protocol.VerificationSummary{
				StaticAnalysis:        "VIOLATED",
				RuntimeRegistryParity: "NOT_RUN",
				BusinessAuthorization: "UNKNOWN",
			}
			env.Diagnostics = res.AGCResult.Diagnostics
			env.Data = res.Report
			env.Execution = &res.AGCResult.Report
			env.Error = err.Error()
			_ = protocol.EncodeJSON(stdout, env)
			return 1
		}
		fmt.Fprintf(stderr, "goort gen agents: %v\n", err)
		return 1
	}

	if format == "json" {
		env := protocol.NewEnvelope("gen agents")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Scope = &protocol.ScopeInfo{
			Kind:        "agent_doc",
			Entrypoints: res.Report.Entrypoints,
			Projection:  agentdoc.ReportVersion,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "PASS",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = []agc.Diagnostic{}
		env.Data = res.Report
		env.Execution = &res.AGCResult.Report
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}

	action := "generated"
	if checkFlag {
		action = "verified"
	}
	fmt.Fprintf(stdout, "goort gen agents (%s): PASS out=%s lines=%d/%d ops=%d digest=%s\n",
		action, res.Report.OutPath, res.Report.LineCount, res.Report.MaxLines, res.Report.OperationCount, res.Report.ContentDigest)
	return 0
}

func emitGenAgentsViolated(format string, rep agentdoc.CheckReport, stdout, stderr io.Writer) int {
	if format == "json" {
		env := protocol.NewEnvelope("gen agents")
		env.Status = "VIOLATED"
		env.ExitCode = 1
		env.Scope = &protocol.ScopeInfo{
			Kind:        "agent_doc",
			Entrypoints: rep.Entrypoints,
			Projection:  agentdoc.ReportVersion,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "VIOLATED",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = rep.Diagnostics
		env.Data = rep
		env.Execution = &rep.AGCResult.Report
		_ = protocol.EncodeJSON(stdout, env)
		return 1
	}
	fmt.Fprintf(stdout, "goort gen agents: VIOLATED (%d diagnostics)\n", len(rep.Diagnostics))
	for _, d := range rep.Diagnostics {
		fmt.Fprintf(stdout, "  [%s] %s (%s:%d:%d): %s -> %s\n",
			d.Severity, d.RuleID, d.SourceLocation.File, d.SourceLocation.Line, d.SourceLocation.Column, d.Message, d.NextAction)
	}
	_ = stderr
	return 1
}

func printGenAgentsHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: goort gen agents --out=<AGENTS.md> [flags] [packages...]

Generate or check a thin AGENTS.md navigation guide (<= 100 lines) from Fresh AGC.

Flags:
  --out=<path>          Target AGENTS.md path (required)
  --check               Verify existing AGENTS.md without modifying files
  --contracts=<dir>     Canonical contracts snapshot directory
  --openapi=<paths>     Comma-separated OpenAPI JSON paths
  --sdk-dir=<paths>     Comma-separated generated TypeScript SDK directories
  --workflow-doc=<path> Path to AI workflow documentation
  --readme=<path>       Path to example README.md
  --max-lines=<n>       Maximum line budget (default 100)`)
}
