package cli_test

import (
	"bytes"
	"encoding/json/v2"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func buildCLIBinaries(t *testing.T) (string, string) {
	t.Helper()
	binDir := t.TempDir()
	goortBin := filepath.Join(binDir, "goort")
	vetBin := filepath.Join(binDir, "goort-vet")

	if out, err := exec.Command("go", "build", "-o", goortBin, "../../cmd/goort").CombinedOutput(); err != nil {
		t.Fatalf("build goort: %v\n%s", err, string(out))
	}
	if out, err := exec.Command("go", "build", "-o", vetBin, "../../cmd/goort-vet").CombinedOutput(); err != nil {
		t.Fatalf("build goort-vet: %v\n%s", err, string(out))
	}
	return goortBin, vetBin
}

func copyMediumToTemp(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "mediumapp")
	dst := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		b = []byte(strings.ReplaceAll(string(b), "github.com/ShumaKitayama/goort/tools/testdata/mediumapp", "example.com/clitest"))
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	repoRoot, err := filepath.Abs(filepath.Join("..", "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	goMod := "module example.com/clitest\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(dst, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	return dst
}

func runCLI(t *testing.T, bin string, args ...string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(bin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("exec %v: %v", args, err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func decodeEnvelope(t *testing.T, stdout string) protocol.Envelope {
	t.Helper()
	if strings.Contains(stdout, "\x1b[") {
		t.Fatalf("JSON stdout contains ANSI escape codes: %q", stdout)
	}
	var env protocol.Envelope
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("invalid JSON stdout: %v\nstdout=%s", err, stdout)
	}
	if env.ProtocolVersion != protocol.ProtocolVersion {
		t.Fatalf("expected protocolVersion %q, got %q", protocol.ProtocolVersion, env.ProtocolVersion)
	}
	return env
}

func TestCLI_E2E_ScenariosAndProtocol(t *testing.T) {
	goortBin, vetBin := buildCLIBinaries(t)
	ws := copyMediumToTemp(t)

	// 1. version & help
	code, out, errOut := runCLI(t, goortBin, "version", "--format=json")
	if code != 0 || errOut != "" {
		t.Fatalf("version failed: code=%d stderr=%q", code, errOut)
	}
	envVer := decodeEnvelope(t, out)
	if envVer.Command != "version" || envVer.Status != "PASS" {
		t.Fatalf("unexpected version envelope: %+v", envVer)
	}

	code, _, _ = runCLI(t, goortBin, "help")
	if code != 0 {
		t.Fatalf("help failed: code=%d", code)
	}

	// Unknown flag -> Exit 2
	code, _, _ = runCLI(t, goortBin, "check", "--unknown-flag")
	if code != 2 {
		t.Fatalf("expected Exit 2 for unknown flag, got %d", code)
	}

	// Scenario A — Understand: graph single operation + projections + limit
	code, out, errOut = runCLI(t, goortBin, "graph", "--dir="+ws, "--operation=orders.create", "--format=json")
	if code != 0 || errOut != "" {
		t.Fatalf("graph single operation failed: code=%d stderr=%q out=%s", code, errOut, out)
	}
	envGraph := decodeEnvelope(t, out)
	if envGraph.Verification == nil || envGraph.Verification.RuntimeRegistryParity != "NOT_RUN" {
		t.Fatalf("expected RuntimeRegistryParity=NOT_RUN, got %+v", envGraph.Verification)
	}

	code, out, _ = runCLI(t, goortBin, "graph", "--dir="+ws, "--projection=contract", "--limit=1", "--format=json")
	if code != 0 {
		t.Fatalf("graph limit=1 failed: code=%d", code)
	}
	if !strings.Contains(out, `"truncated":true`) {
		t.Fatalf("expected truncated:true in limited graph output: %s", out)
	}

	// Nonexistent operation -> Exit 1
	code, out, _ = runCLI(t, goortBin, "graph", "--dir="+ws, "--operation=does.not.exist", "--format=json")
	if code != 1 {
		t.Fatalf("expected Exit 1 for missing operation, got %d", code)
	}

	// Scenario B — Assess Impact: type target
	code, out, _ = runCLI(t, goortBin, "impact", "--dir="+ws, "--target=type:example.com/clitest/shared/dto.ContactIn", "--format=json")
	if code != 0 {
		t.Fatalf("impact failed: code=%d out=%s", code, out)
	}
	if !strings.Contains(out, `"complete":false`) || !strings.Contains(out, `"unknownBoundaries"`) {
		t.Fatalf("expected complete:false and unknownBoundaries in impact output: %s", out)
	}

	// Scenario C — Detect Violation: inject Sensitive[string] into Output DTO (StatusOut)
	dtoFile := filepath.Join(ws, "shared", "dto", "dto.go")
	origDTO, err := os.ReadFile(dtoFile)
	if err != nil {
		t.Fatal(err)
	}
	badDTO := strings.Replace(string(origDTO), "type StatusOut struct {", "type StatusOut struct {\n\tLeaked goort.Sensitive[string] `json:\"leaked\"`", 1)
	if badDTO == string(origDTO) {
		t.Fatalf("failed to inject Sensitive field into StatusOut")
	}
	if err := os.WriteFile(dtoFile, []byte(badDTO), 0o644); err != nil {
		t.Fatal(err)
	}

	code, out, _ = runCLI(t, goortBin, "check", "--dir="+ws, "--format=json")
	if code != 1 {
		t.Fatalf("expected Exit 1 on Sensitive output violation, got %d\nout=%s", code, out)
	}
	envViol := decodeEnvelope(t, out)
	if !strings.Contains(out, "GOORT-PRIV-001") || envViol.Status != "VIOLATED" {
		t.Fatalf("expected GOORT-PRIV-001 and VIOLATED, got %s", out)
	}

	// Scenario D — Explain
	code, out, _ = runCLI(t, goortBin, "explain", "GOORT-PRIV-001", "--format=json")
	if code != 0 {
		t.Fatalf("explain failed: code=%d", code)
	}
	if !strings.Contains(out, `"ruleId":"GOORT-PRIV-001"`) {
		t.Fatalf("unexpected explain output: %s", out)
	}
	code, out, _ = runCLI(t, goortBin, "explain", "--all", "--format=json")
	if code != 0 {
		t.Fatalf("explain --all failed: code=%d", code)
	}
	for _, r := range agc.AllRules() {
		if !strings.Contains(out, r.RuleID) {
			t.Fatalf("explain --all missing rule %s", r.RuleID)
		}
	}
	code, _, _ = runCLI(t, goortBin, "explain", "GOORT-UNKNOWN-999", "--format=json")
	if code != 1 {
		t.Fatalf("expected Exit 1 for unknown ruleId, got %d", code)
	}

	// Scenario F — Standard Go Integration (go vet -vettool)
	vetCmd := exec.Command("go", "vet", "-vettool="+vetBin, "./...")
	vetCmd.Dir = ws
	if vetOut, vetErr := vetCmd.CombinedOutput(); vetErr == nil {
		t.Fatalf("expected goort-vet to fail on violated fixture, output=%s", string(vetOut))
	} else if !strings.Contains(string(vetOut), "GOORT-PRIV-001") {
		t.Fatalf("expected GOORT-PRIV-001 from goort-vet, got:\n%s", string(vetOut))
	}

	// Scenario E — Recheck after repair (Incremental vs --no-cache parity)
	if err := os.WriteFile(dtoFile, origDTO, 0o644); err != nil {
		t.Fatal(err)
	}
	codeInc, outInc, _ := runCLI(t, goortBin, "check", "--dir="+ws, "--format=json")
	codeFresh, outFresh, _ := runCLI(t, goortBin, "check", "--dir="+ws, "--no-cache", "--format=json")
	if codeInc != 0 || codeFresh != 0 {
		t.Fatalf("expected Exit 0 after repair, got inc=%d fresh=%d\ninc=%s\nfresh=%s", codeInc, codeFresh, outInc, outFresh)
	}

	// Cache status & clear
	code, out, _ = runCLI(t, goortBin, "cache", "status", "--dir="+ws, "--format=json")
	if code != 0 || !strings.Contains(out, `"exists":true`) {
		t.Fatalf("cache status failed: code=%d out=%s", code, out)
	}
	code, out, _ = runCLI(t, goortBin, "cache", "clear", "--dir="+ws, "--format=json")
	if code != 0 || !strings.Contains(out, `"cleared":true`) {
		t.Fatalf("cache clear failed: code=%d out=%s", code, out)
	}
}
