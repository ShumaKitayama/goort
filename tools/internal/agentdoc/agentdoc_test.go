package agentdoc_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agentdoc"
)

func writeMinimalGoModule(t *testing.T, dir string) {
	t.Helper()
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/agenttest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	mainGo := `package main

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
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, ".goort", "contracts"), 0o755); err != nil {
		t.Fatal(err)
	}
}

func TestGenerateAndCheck_DeterministicAndUnder100Lines(t *testing.T) {
	root := t.TempDir()
	backendDir := filepath.Join(root, "backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMinimalGoModule(t, backendDir)

	openAPIPath := filepath.Join(root, "openapi.json")
	if err := os.WriteFile(openAPIPath, []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	sdkDir := filepath.Join(root, "sdk")
	if err := os.MkdirAll(sdkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	readmePath := filepath.Join(root, "README.md")
	if err := os.WriteFile(readmePath, []byte("# Example\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	agentsPath := filepath.Join(root, "AGENTS.md")

	req := agentdoc.GenerateRequest{
		Dir:          backendDir,
		OutPath:      agentsPath,
		OpenAPIPaths: []string{openAPIPath},
		SDKDirs:      []string{sdkDir},
		ReadmePath:   readmePath,
	}
	res1, err := agentdoc.Generate(t.Context(), req)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if res1.Report.LineCount > agentdoc.DefaultMaxLines {
		t.Fatalf("LineCount = %d, want <= %d", res1.Report.LineCount, agentdoc.DefaultMaxLines)
	}

	reqCheck := req
	reqCheck.Check = true
	res2, err := agentdoc.Generate(t.Context(), reqCheck)
	if err != nil {
		t.Fatalf("Generate --check failed: %v", err)
	}
	if res1.Report.ContentDigest != res2.Report.ContentDigest {
		t.Fatalf("non-deterministic digest: %s vs %s", res1.Report.ContentDigest, res2.Report.ContentDigest)
	}

	chk, err := agentdoc.Check(t.Context(), agentdoc.CheckRequest{
		Dir:        backendDir,
		AgentsPath: agentsPath,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}
	if len(chk.Diagnostics) != 0 {
		t.Fatalf("unexpected diagnostics: %+v", chk.Diagnostics)
	}
	if chk.CheckedReferences == 0 || chk.CheckedCommands == 0 {
		t.Fatalf("expected non-zero checked refs and commands, got refs=%d cmds=%d", chk.CheckedReferences, chk.CheckedCommands)
	}
}

func TestCheck_DetectsLineLimitStaleRefsAndCommands(t *testing.T) {
	root := t.TempDir()
	backendDir := filepath.Join(root, "backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMinimalGoModule(t, backendDir)

	var big strings.Builder
	big.WriteString("# Stale Guide\n\n")
	big.WriteString("- [Missing Doc](missing.md)\n\n")
	big.WriteString("```sh\n")
	big.WriteString("goort bogus-subcommand\n")
	big.WriteString("goort check --unknown-flag --dir=backend\n")
	big.WriteString("goort verify --fast --approved --dir=backend\n")
	big.WriteString("goort impact --target=operation:missing.op --dir=backend\n")
	big.WriteString("goort gen openapi --check --dir=backend --entrypoint=missing-ep --out=missing-openapi.json\n")
	big.WriteString("```\n")
	for range 95 {
		big.WriteString("filler\n")
	}

	agentsPath := filepath.Join(root, "AGENTS.md")
	if err := os.WriteFile(agentsPath, []byte(big.String()), 0o644); err != nil {
		t.Fatal(err)
	}

	chk, err := agentdoc.Check(t.Context(), agentdoc.CheckRequest{
		Dir:        backendDir,
		AgentsPath: agentsPath,
	})
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	wantRules := map[string]bool{
		"GOORT-AGENT-001": false,
		"GOORT-AGENT-002": false,
		"GOORT-AGENT-003": false,
		"GOORT-AGENT-004": false,
		"GOORT-AGENT-005": false,
	}
	for _, d := range chk.Diagnostics {
		if _, ok := wantRules[d.RuleID]; ok {
			wantRules[d.RuleID] = true
		}
		if d.SourceLocation.File == "" || d.SourceLocation.Line <= 0 || d.SourceLocation.Column <= 0 {
			t.Fatalf("missing sourceLocation on diagnostic %+v", d)
		}
		if d.NextAction == "" {
			t.Fatalf("missing nextAction on diagnostic %+v", d)
		}
	}
	for rule, seen := range wantRules {
		if !seen {
			t.Fatalf("expected rule %s in diagnostics, got %+v", rule, chk.Diagnostics)
		}
	}
}

func TestGenerateAndCheck_PreservesEntrypointAndMaxLines(t *testing.T) {
	root := t.TempDir()
	backendDir := filepath.Join(root, "backend")
	if err := os.MkdirAll(backendDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeMinimalGoModule(t, backendDir)
	agentsPath := filepath.Join(root, "AGENTS.md")

	req := agentdoc.GenerateRequest{
		Dir:        backendDir,
		OutPath:    agentsPath,
		Entrypoint: "public-api",
		MaxLines:   80,
	}
	res, err := agentdoc.Generate(t.Context(), req)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	text := string(res.Content)
	if !strings.Contains(text, "--entrypoint=public-api") || !strings.Contains(text, "--max-lines=80") {
		t.Fatalf("expected --entrypoint=public-api and --max-lines=80 in generated AGENTS.md:\n%s", text)
	}
	req.Check = true
	if _, err := agentdoc.Generate(t.Context(), req); err != nil {
		t.Fatalf("Generate --check failed: %v", err)
	}
}
