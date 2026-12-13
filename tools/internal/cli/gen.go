package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/openapi"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func runGen(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return failArgs("gen", "text", errors.New("missing subcommand (expected: openapi)"), stdout, stderr)
	}
	sub, rest := args[0], args[1:]
	switch sub {
	case "openapi":
		return runGenOpenAPI(ctx, rest, stdout, stderr)
	case "sdk":
		return runGenSDK(ctx, rest, stdout, stderr)
	case "agents":
		return runGenAgents(ctx, rest, stdout, stderr)
	case "-h", "--help", "help":
		printGenHelp(stdout)
		return 0
	default:
		return failArgs("gen", "text", fmt.Errorf("unknown gen subcommand %q (expected: openapi, sdk)", sub), stdout, stderr)
	}
}

func printGenHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: goort gen <subcommand> [flags] [packages...]

Subcommands:
  openapi    Generate deterministic OpenAPI 3.1.1 specification from Fresh AGC
  sdk        Generate deterministic TypeScript SDK from Fresh AGC and OpenAPI 3.1.1
  agents     Generate or verify thin AGENTS.md navigation guide (<= 100 lines)`)
}

func runGenOpenAPI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	var cf commonFlags
	var outPath, title, apiVersion, authScheme, authCookieName string
	var checkFlag bool

	fs := flag.NewFlagSet("gen openapi", flag.ContinueOnError)
	registerCommonFlags(fs, &cf)
	fs.StringVar(&outPath, "out", "", "output file path or '-' for stdout (required)")
	fs.BoolVar(&checkFlag, "check", false, "verify existing output file matches Fresh AGC projection without writing")
	fs.StringVar(&title, "title", "", "OpenAPI info.title override")
	fs.StringVar(&apiVersion, "api-version", "0.1.0", "OpenAPI info.version")
	fs.StringVar(&authScheme, "auth-scheme", "", "auth scheme assumption (bearer or cookie)")
	fs.StringVar(&authCookieName, "auth-cookie-name", "", "cookie name when --auth-scheme=cookie")

	boolFlags := map[string]bool{
		"json":     true,
		"no-cache": true,
		"check":    true,
		"h":        true,
		"help":     true,
	}
	if err := parseFlags(fs, args, boolFlags); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printGenOpenAPIHelp(stdout)
			return 0
		}
		return failArgs("gen openapi", "text", err, stdout, stderr)
	}
	format, err := cf.resolveFormat()
	if err != nil {
		return failArgs("gen openapi", "text", err, stdout, stderr)
	}
	if err := cf.validateTimeout(fs, 0); err != nil {
		return failArgs("gen openapi", format, err, stdout, stderr)
	}
	if outPath == "" {
		return failArgs("gen openapi", format, errors.New("--out is required (file path or '-')"), stdout, stderr)
	}
	if checkFlag && outPath == "-" {
		return failArgs("gen openapi", format, errors.New("--check cannot be combined with --out=-"), stdout, stderr)
	}

	runCtx, cancel := cf.withTimeout(ctx)
	defer cancel()

	// Fresh AGC is mandatory for formal OpenAPI projection (never read/write AGC cache).
	svc := agc.NewService()
	chk := svc.Check(runCtx, agc.CommonRequest{
		Dir:        cf.dir,
		Patterns:   fs.Args(),
		BuildFlags: cf.buildFlags(),
		NoCache:    true,
	})
	if chk.Analysis.LoadErr != nil {
		return handleLoadError(runCtx, "gen openapi", format, chk.Analysis.LoadErr, &chk.Report, stdout, stderr)
	}
	if hasErrorDiag(chk.Diagnostics, chk.Analysis.HasMandatoryUnknown) {
		return failGenOpenAPI("FAIL", 1, format, outPath, checkFlag, chk, openapi.Result{}, errors.New("static analysis reported error diagnostics"), stdout, stderr)
	}

	res, err := openapi.Project(chk.Analysis, openapi.Options{
		Entrypoint:     cf.entrypoint,
		Title:          title,
		APIVersion:     apiVersion,
		AuthScheme:     authScheme,
		AuthCookieName: authCookieName,
	})
	if err != nil {
		return failGenOpenAPI("FAIL", 1, format, outPath, checkFlag, chk, openapi.Result{}, err, stdout, stderr)
	}

	if checkFlag {
		matched, reason, err := checkExistingOpenAPIFile(outPath, res.JSON)
		if err != nil {
			return failGenOpenAPI("ERROR", 1, format, outPath, true, chk, res, err, stdout, stderr)
		}
		if !matched {
			return failGenOpenAPI("FAIL", 1, format, outPath, true, chk, res, errors.New(reason), stdout, stderr)
		}
		return succeedGenOpenAPI(format, outPath, true, chk, res, stdout)
	}

	if outPath == "-" {
		if _, err := stdout.Write(res.JSON); err != nil {
			fmt.Fprintf(stderr, "goort gen openapi: write stdout: %v\n", err)
			return 1
		}
		return 0
	}

	if err := atomicWriteOpenAPIFile(outPath, res.JSON); err != nil {
		return failGenOpenAPI("ERROR", 1, format, outPath, false, chk, res, err, stdout, stderr)
	}
	return succeedGenOpenAPI(format, outPath, false, chk, res, stdout)
}

func printGenOpenAPIHelp(w io.Writer) {
	fmt.Fprintln(w, `Usage: goort gen openapi [flags] [packages...]

Flags:
  --dir string               Target Go module directory (default ".")
  --entrypoint string        Entrypoint ID (required when multiple entrypoints exist)
  --out string               Output file path or '-' for stdout (required)
  --check                    Verify existing output file matches Fresh AGC projection
  --title string             OpenAPI info.title override
  --api-version string       OpenAPI info.version (default "0.1.0")
  --auth-scheme string       Auth scheme assumption (bearer or cookie)
  --auth-cookie-name string  Cookie name when --auth-scheme=cookie
  --tags string              Build tags passed to go/packages
  --timeout duration         Analysis timeout
  --format string            Output format: text or json (default "text")
  --json                     Alias for --format=json`)
}

func succeedGenOpenAPI(format, outPath string, checkFlag bool, chk agc.CheckResult, res openapi.Result, stdout io.Writer) int {
	if format == "json" {
		env := protocol.NewEnvelope("gen openapi")
		env.Status = "PASS"
		env.ExitCode = 0
		env.Scope = &protocol.ScopeInfo{
			Kind:        "static_analysis",
			Entrypoints: []string{res.EntrypointID},
			Projection:  openapi.ProjectionVersion,
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "PASS",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = chk.Diagnostics
		env.Execution = &chk.Report
		env.Data = map[string]any{
			"sha256":            res.SHA256,
			"entrypointId":      res.EntrypointID,
			"entrypointDigest":  res.EntrypointDigest,
			"projectionVersion": openapi.ProjectionVersion,
			"operationCount":    res.OperationCount,
			"outPath":           outPath,
			"fresh":             true,
			"check":             checkFlag,
		}
		_ = protocol.EncodeJSON(stdout, env)
		return 0
	}
	mode := "write"
	if checkFlag {
		mode = "check"
	}
	fmt.Fprintf(stdout, "goort gen openapi (%s): PASS entrypoint=%s ops=%d sha256=%s out=%s\n",
		mode, res.EntrypointID, res.OperationCount, res.SHA256, outPath)
	return 0
}

func failGenOpenAPI(status string, code int, format, outPath string, checkFlag bool, chk agc.CheckResult, res openapi.Result, err error, stdout, stderr io.Writer) int {
	if format == "json" && outPath != "-" {
		env := protocol.NewEnvelope("gen openapi")
		env.Status = status
		env.ExitCode = code
		if res.EntrypointID != "" {
			env.Scope = &protocol.ScopeInfo{
				Kind:        "static_analysis",
				Entrypoints: []string{res.EntrypointID},
				Projection:  openapi.ProjectionVersion,
			}
		}
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        "FAIL",
			RuntimeRegistryParity: "NOT_RUN",
			BusinessAuthorization: "UNKNOWN",
		}
		env.Diagnostics = chk.Diagnostics
		env.Execution = &chk.Report
		env.Error = err.Error()
		if res.SHA256 != "" {
			env.Data = map[string]any{
				"sha256":            res.SHA256,
				"entrypointId":      res.EntrypointID,
				"entrypointDigest":  res.EntrypointDigest,
				"projectionVersion": openapi.ProjectionVersion,
				"operationCount":    res.OperationCount,
				"outPath":           outPath,
				"fresh":             true,
				"check":             checkFlag,
			}
		}
		_ = protocol.EncodeJSON(stdout, env)
		return code
	}
	fmt.Fprintf(stderr, "goort gen openapi: %v\n", err)
	return code
}

func checkExistingOpenAPIFile(path string, expected []byte) (bool, string, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, fmt.Sprintf("output file does not exist: %s", path), nil
		}
		return false, "", err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, "", fmt.Errorf("refusing symlink output path: %s", path)
	}
	if info.IsDir() {
		return false, "", fmt.Errorf("output path is a directory: %s", path)
	}
	existing, err := os.ReadFile(path)
	if err != nil {
		return false, "", err
	}
	if !bytes.Equal(existing, expected) {
		return false, fmt.Sprintf("openapi output drift detected in %s", path), nil
	}
	return true, "", nil
}

func atomicWriteOpenAPIFile(path string, data []byte) error {
	if info, err := os.Lstat(path); err == nil {
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink output path: %s", path)
		}
		if info.IsDir() {
			return fmt.Errorf("output path is a directory: %s", path)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".goort-openapi-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}
