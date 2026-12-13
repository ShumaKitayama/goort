package cli_test

import (
	"bytes"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agentdoc"
	"github.com/ShumaKitayama/goort/tools/internal/cli"
	"github.com/ShumaKitayama/goort/tools/internal/verify"
)

type cliEnvelope struct {
	ProtocolVersion string `json:"protocolVersion"`
	Command         string `json:"command"`
	Status          string `json:"status"`
	ExitCode        int    `json:"exitCode"`
	Scope           *struct {
		Kind        string   `json:"kind"`
		Entrypoints []string `json:"entrypoints"`
		Projection  string   `json:"projection"`
	} `json:"scope"`
	Diagnostics []struct {
		RuleID         string `json:"ruleId"`
		Severity       string `json:"severity"`
		OperationID    string `json:"operationId"`
		NextAction     string `json:"nextAction"`
		SourceLocation struct {
			File   string `json:"file"`
			Line   int    `json:"line"`
			Column int    `json:"column"`
		} `json:"sourceLocation"`
	} `json:"diagnostics"`
}

func runCLICapture(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.Run(t.Context(), args, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func writeTestBackend(t *testing.T, dir, extraGo string) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/p1b2btest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(extraGo), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestP1b2b_AGENT01_ExampleAgentsMD(t *testing.T) {
	t.Setenv("GOWORK", "off")
	exampleDir, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "fullstack"))
	if err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(exampleDir, "AGENTS.md")
	raw, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatalf("read AGENTS.md: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) > agentdoc.DefaultMaxLines {
		t.Fatalf("AGENTS.md has %d lines, want <= %d", len(lines), agentdoc.DefaultMaxLines)
	}

	// Verify all relative Markdown links exist on disk.
	linkRe := regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)
	for _, m := range linkRe.FindAllStringSubmatch(string(raw), -1) {
		target := strings.TrimSpace(m[1])
		if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
			continue
		}
		pathPart, _, _ := strings.Cut(target, "#")
		if _, statErr := os.Stat(filepath.Join(exampleDir, filepath.FromSlash(pathPart))); statErr != nil {
			t.Fatalf("broken link in AGENTS.md: %s (%v)", target, statErr)
		}
	}

	// Run commands from examples/fullstack as instructed in AGENTS.md.
	t.Chdir(exampleDir)

	code, out, errOut := runCLICapture(t,
		"gen", "agents", "--check", "--format=json",
		"--dir=backend", "--out=AGENTS.md",
		"--contracts=backend/.goort/contracts",
		"--openapi=contracts/openapi-bearer.json,contracts/openapi-cookie.json",
		"--sdk-dir=frontend/src/gen/sdk-bearer,frontend/src/gen/sdk-cookie",
		"--workflow-doc=../../docs/cli/ai-workflow.md",
		"--readme=README.md",
		"--auth-scheme=bearer",
	)
	if code != 0 {
		t.Fatalf("gen agents --check exited %d: out=%s err=%s", code, out, errOut)
	}

	// Execute every goort command inside fenced code blocks in AGENTS.md.
	executeFencedGoortCommands(t, lines)
}

func TestP1b2b_AGENT01_FilteredEntrypointSelfCheck(t *testing.T) {
	t.Setenv("GOWORK", "off")
	exampleDir, err := filepath.Abs(filepath.Join("..", "..", "..", "examples", "fullstack"))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(exampleDir)

	tmpDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	outPath := filepath.Join(tmpDir, "AGENTS.md")
	code, out, errOut := runCLICapture(t,
		"gen", "agents",
		"--dir=backend",
		"--out="+outPath,
		"--entrypoint=tasks-bearer-api",
		"--auth-scheme=bearer",
		"--contracts=backend/.goort/contracts",
		"--openapi=contracts/openapi-bearer.json",
		"--sdk-dir=frontend/src/gen/sdk-bearer",
		"--workflow-doc=../../docs/cli/ai-workflow.md",
		"--readme=README.md",
	)
	if code != 0 {
		t.Fatalf("filtered gen agents exited %d: out=%s err=%s", code, out, errOut)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read generated AGENTS.md: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) > agentdoc.DefaultMaxLines {
		t.Fatalf("filtered AGENTS.md has %d lines, want <= %d", len(lines), agentdoc.DefaultMaxLines)
	}
	t.Chdir(filepath.Dir(outPath))
	executeFencedGoortCommands(t, lines)
}

func TestP1b2b_AGENT01_BuildTagsAndPackagePatternsFromGuide(t *testing.T) {
	t.Setenv("GOWORK", "off")
	goortBin, _ := buildCLIBinaries(t)
	t.Setenv("PATH", filepath.Dir(goortBin)+string(os.PathListSeparator)+os.Getenv("PATH"))

	workspace, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	backend := filepath.Join(workspace, "backend")
	if err := os.Mkdir(backend, 0o755); err != nil {
		t.Fatal(err)
	}
	const app = `package fixture

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	OK bool ` + "`json:\"ok\"`" + `
}

func health(context.Context, goort.NoInput) (HealthOut, error) {
	return HealthOut{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "beta-api"},
		goort.PublicGet(goort.PublicSpec{ID: "alpha.health", Path: "/health"}, health),
	)
}
`
	writeTestBackend(t, backend, strings.NewReplacer("beta-api", "outside-api", "alpha.health", "outside.health").Replace(app))
	tagged := filepath.Join(backend, "tagged")
	if err := os.Mkdir(tagged, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tagged, "app.go"), []byte("//go:build guide_scope && guide_extra\n\n"+app), 0o644); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(tagged, "second")
	if err := os.Mkdir(second, 0o755); err != nil {
		t.Fatal(err)
	}
	secondApp := strings.NewReplacer("beta-api", "alpha-api", "alpha.health", "zeta.health").Replace(app)
	if err := os.WriteFile(filepath.Join(second, "app.go"), []byte("//go:build guide_scope && guide_extra\n\n"+secondApp), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(workspace)
	code, stdout, stderr := runCLICapture(t, "gen", "agents", "--dir=backend",
		"--tags=guide_scope guide_extra", "--out=Review Guide.md", "--max-lines=75", "--", "./tagged/...")
	if code != 0 {
		t.Fatalf("generate scoped guide (%d): %s%s", code, stdout, stderr)
	}
	guide, err := os.ReadFile("Review Guide.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(guide), "alpha.health") || !strings.Contains(string(guide), "zeta.health") || strings.Contains(string(guide), "outside.health") {
		t.Fatalf("guide did not preserve the selected package scope:\n%s", guide)
	}

	t.Run("reject mismatched impact target", func(t *testing.T) {
		lines := strings.Split(string(guide), "\n")
		var checkLine string
		for i, line := range lines {
			if strings.HasPrefix(line, "goort impact ") {
				lines[i] = "goort impact --entrypoint alpha-api --target=operation:alpha.health --format=json --dir=backend"
			}
			if strings.HasPrefix(line, "goort gen agents --check ") {
				checkLine = line
			}
		}
		if checkLine == "" {
			t.Fatal("missing generated self-check")
		}
		if err := os.WriteFile("Review Guide.md", []byte(strings.Join(lines, "\n")), 0o644); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := os.WriteFile("Review Guide.md", guide, 0o644); err != nil {
				t.Error(err)
			}
		})
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", checkLine)
		output, err := cmd.CombinedOutput()
		exitErr, ok := errors.AsType[*exec.ExitError](err)
		if !ok || exitErr.ExitCode() != 1 {
			t.Fatalf("mismatched impact check: %v\n%s", err, output)
		}
		var envelope cliEnvelope
		if err := json.Unmarshal(output, &envelope); err != nil {
			t.Fatalf("decode mismatched impact check: %v\n%s", err, output)
		}
		if envelope.Status != "VIOLATED" || len(envelope.Diagnostics) != 1 {
			t.Fatalf("expected one violation: %s", output)
		}
		diag := envelope.Diagnostics[0]
		if diag.RuleID != "GOORT-AGENT-004" || diag.SourceLocation.Line == 0 || diag.NextAction != "FIX" {
			t.Fatalf("expected actionable target diagnostic: %+v", diag)
		}
	})

	foundSelfCheck := false
	for _, line := range strings.Split(string(guide), "\n") {
		if !strings.HasPrefix(line, "goort ") {
			continue
		}
		foundSelfCheck = foundSelfCheck || strings.HasPrefix(line, "goort gen agents --check ")
		cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", line)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run generated command %q: %v\n%s", line, err, output)
		}
		var envelope cliEnvelope
		if err := json.Unmarshal(output, &envelope); err != nil {
			t.Fatalf("decode generated command %q: %v\n%s", line, err, output)
		}
		if envelope.Status != "PASS" || envelope.ExitCode != 0 {
			t.Fatalf("generated command %q returned %s (%d)", line, envelope.Status, envelope.ExitCode)
		}
	}
	if !foundSelfCheck {
		t.Fatal("no generated self-check command ran")
	}
}

func executeFencedGoortCommands(t *testing.T, lines []string) {
	t.Helper()
	inFence := false
	executed := 0
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if !inFence || trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) < 2 || fields[0] != "goort" {
			continue
		}
		executed++
		c, stdout, stderr := runCLICapture(t, fields[1:]...)
		if c != 0 {
			t.Fatalf("example command %q failed with %d: out=%s err=%s", trimmed, c, stdout, stderr)
		}
		var env cliEnvelope
		if jsonErr := json.Unmarshal([]byte(stdout), &env); jsonErr != nil {
			t.Fatalf("example command %q did not return valid JSON: %v\nout=%s", trimmed, jsonErr, stdout)
		}
		if env.Status != "PASS" {
			t.Fatalf("example command %q status=%s, want PASS", trimmed, env.Status)
		}
	}
	if executed == 0 {
		t.Fatal("no example goort commands found in AGENTS.md")
	}
}

func TestP1b2b_AGENT02_StructuredDiagnostics(t *testing.T) {
	t.Setenv("GOWORK", "off")
	cleanDir := t.TempDir()
	cleanSrc := `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	Status string ` + "`json:\"status\"`" + `
}

func health(context.Context, goort.NoInput) (HealthOut, error) {
	return HealthOut{Status: "ok"}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "public-api"},
		goort.PublicGet(goort.PublicSpec{ID: "system.health", Path: "/api/health"}, health),
	)
}
`
	writeTestBackend(t, cleanDir, cleanSrc)

	codeClean, outClean, errClean := runCLICapture(t, "check", "--format=json", "--dir="+cleanDir)
	if codeClean != 0 {
		t.Fatalf("clean check exited %d: out=%s err=%s", codeClean, outClean, errClean)
	}
	var envClean cliEnvelope
	if err := json.Unmarshal([]byte(outClean), &envClean); err != nil {
		t.Fatal(err)
	}
	if envClean.Status != "PASS" || len(envClean.Diagnostics) != 0 {
		t.Fatalf("unexpected clean result: %+v", envClean)
	}

	violDir := t.TempDir()
	violSrc := `package main

import (
	"github.com/ShumaKitayama/goort"
)

type TaskIn struct {
	Path struct {
		TenantID string ` + "`path:\"tenantId\" goort:\"required\"`" + `
	}
}
type TaskOut struct {
	OK bool ` + "`json:\"ok\"`" + `
}

func listTasks(goort.TenantContext, TaskIn) (TaskOut, error) {
	return TaskOut{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "tenant-api"},
		goort.TenantGet(goort.TenantSpec{ID: "tasks.list", Path: "/tenants/{tenantId}/tasks"}, listTasks),
	)
}
`
	writeTestBackend(t, violDir, violSrc)

	codeViol, outViol, _ := runCLICapture(t, "check", "--format=json", "--dir="+violDir)
	if codeViol != 1 {
		t.Fatalf("violation check exited %d, want 1: %s", codeViol, outViol)
	}
	var envViol cliEnvelope
	if err := json.Unmarshal([]byte(outViol), &envViol); err != nil {
		t.Fatal(err)
	}
	if envViol.Status != "VIOLATED" || envViol.Scope == nil || envViol.Scope.Kind == "" || len(envViol.Scope.Entrypoints) == 0 {
		t.Fatalf("expected VIOLATED with scope, got %+v", envViol)
	}
	foundOp := false
	for _, d := range envViol.Diagnostics {
		if d.OperationID == "tasks.list" && d.RuleID != "" && d.SourceLocation.File != "" && d.SourceLocation.Line > 0 && d.NextAction == "FIX" {
			foundOp = true
		}
	}
	if !foundOp {
		t.Fatalf("expected structured diagnostic for tasks.list with ruleId, sourceLocation, and FIX nextAction, got %+v", envViol.Diagnostics)
	}

	codeVFast, outVFast, _ := runCLICapture(t, "verify", "--fast", "--format=json", "--dir="+violDir)
	if codeVFast != 1 {
		t.Fatalf("verify --fast on violation exited %d, want 1: %s", codeVFast, outVFast)
	}
}

func TestP1b2b_AGENT03_NextActionsAndApprovalBoundary(t *testing.T) {
	t.Setenv("GOWORK", "off")

	// 1. Human escalation case (GOORT-PRIV-003: Sensitive[T] in package importing unsafe).
	escDir := t.TempDir()
	escSrc := `package main

import (
	"context"
	"unsafe"

	"github.com/ShumaKitayama/goort"
)

var _ = unsafe.Sizeof(0)

type SecretIn struct {
	Body struct {
		Token goort.Sensitive[string] ` + "`json:\"token\"`" + `
	}
}
type SecretOut struct {
	OK bool ` + "`json:\"ok\"`" + `
}

func submit(context.Context, SecretIn) (SecretOut, error) {
	return SecretOut{OK: true}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "secret-api"},
		goort.PublicPost(goort.PublicSpec{ID: "secret.submit", Path: "/secret"}, submit),
	)
}
`
	writeTestBackend(t, escDir, escSrc)
	codeEsc, outEsc, _ := runCLICapture(t, "check", "--format=json", "--dir="+escDir)
	var envEsc cliEnvelope
	if err := json.Unmarshal([]byte(outEsc), &envEsc); err != nil {
		t.Fatalf("unmarshal check output (code=%d): %v\nout=%s", codeEsc, err, outEsc)
	}
	hasEsc := false
	for _, d := range envEsc.Diagnostics {
		if d.RuleID == "GOORT-PRIV-003" && d.NextAction == "ESCALATE_TO_HUMAN" {
			hasEsc = true
		}
	}
	if !hasEsc {
		t.Fatalf("expected GOORT-PRIV-003 with ESCALATE_TO_HUMAN, got %+v", envEsc.Diagnostics)
	}

	// 2. Environment failure (in-flight source mutation -> RETRY_ENVIRONMENT).
	envDir := t.TempDir()
	cleanSrc := `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	Status string ` + "`json:\"status\"`" + `
}

func health(context.Context, goort.NoInput) (HealthOut, error) {
	return HealthOut{Status: "ok"}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "public-api"},
		goort.PublicGet(goort.PublicSpec{ID: "system.health", Path: "/api/health"}, health),
	)
}
`
	writeTestBackend(t, envDir, cleanSrc)
	repMut, exitMut := verify.Run(t.Context(), verify.Request{
		Dir:  envDir,
		Mode: verify.ModeFast,
		AfterPreDigest: func(dir string) error {
			return os.WriteFile(filepath.Join(dir, "mutated.go"), []byte("package main\n"), 0o644)
		},
	})
	if exitMut == 0 || repMut.OverallStatus == "PASS" {
		t.Fatalf("expected non-PASS on in-flight mutation, got status=%s exit=%d", repMut.OverallStatus, exitMut)
	}
	hasRetry := false
	for _, na := range repMut.NextActions {
		if na.Action == "RETRY_ENVIRONMENT" {
			hasRetry = true
		}
	}
	if !hasRetry {
		t.Fatalf("expected RETRY_ENVIRONMENT nextAction on in-flight mutation, got %+v", repMut.NextActions)
	}

	// 3. Skipped required stage cannot produce PASS, and self-approval flags are rejected with exit 2.
	codeExcl, _, _ := runCLICapture(t, "verify", "--full", "--format=json", "--dir="+envDir, "--exclude-stage=snapshot_check")
	if codeExcl != 2 {
		t.Fatalf("excluding mandatory stage exited %d, want 2", codeExcl)
	}
	for _, flag := range []string{"--approved", "--trusted", "--trust-tier=1", "--skip-required-verification"} {
		c, _, _ := runCLICapture(t, "verify", "--fast", "--format=json", "--dir="+envDir, flag)
		if c != 2 {
			t.Fatalf("forbidden flag %s exited %d, want 2", flag, c)
		}
	}
	repFast, exitFast := verify.Run(t.Context(), verify.Request{Dir: envDir, Mode: verify.ModeFast})
	if exitFast != 0 || repFast.TrustTier != 0 {
		t.Fatalf("expected clean fast verify trustTier=0 exit=0, got tier=%d exit=%d", repFast.TrustTier, exitFast)
	}
}

func TestP1b2b_AGENT04_StaleReferenceAndCommandDetection(t *testing.T) {
	t.Setenv("GOWORK", "off")
	root := t.TempDir()
	backendDir := filepath.Join(root, "backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cleanSrc := `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type HealthOut struct {
	Status string ` + "`json:\"status\"`" + `
}

func health(context.Context, goort.NoInput) (HealthOut, error) {
	return HealthOut{Status: "ok"}, nil
}

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "public-api"},
		goort.PublicGet(goort.PublicSpec{ID: "system.health", Path: "/api/health"}, health),
	)
}
`
	writeTestBackend(t, backendDir, cleanSrc)

	staleDoc := `# Stale Agent Guide

- [Removed Contract](contracts/removed.json)

` + "```sh\n" +
		"goort check --bogus-flag --dir=backend\n" +
		"goort impact --target=operation:tasks.removed --dir=backend\n" +
		"goort verify --fast --approved --dir=backend\n" +
		"```\n"
	agentsPath := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(agentsPath, []byte(staleDoc), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, _ := runCLICapture(t, "gen", "agents", "--check", "--format=json", "--dir="+backendDir, "--out="+agentsPath)
	if code != 1 {
		t.Fatalf("stale AGENTS.md check exited %d, want 1: %s", code, out)
	}
	var env cliEnvelope
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if env.Status != "VIOLATED" || len(env.Diagnostics) < 4 {
		t.Fatalf("expected VIOLATED with >=4 diagnostics, got %+v", env)
	}
	for _, d := range env.Diagnostics {
		if d.SourceLocation.File == "" || d.SourceLocation.Line <= 0 || d.SourceLocation.Column <= 0 || d.NextAction != "FIX" {
			t.Fatalf("diagnostic missing actionable location or FIX nextAction: %+v", d)
		}
	}
}
