package cli_test

import (
	"bytes"
	"context"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/cli"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	root := filepath.Clean(filepath.Join(wd, "..", "..", ".."))
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatalf("locate repo root: %v", err)
	}
	return root
}

func setupCLIFixture(t *testing.T, mainGo string) string {
	t.Helper()
	dir := t.TempDir()
	goMod := fmt.Sprintf("module example.com/clifx\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", repoRoot(t))
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(mainGo), 0o644); err != nil {
		t.Fatalf("write main.go: %v", err)
	}
	return dir
}

const validCLIFixture = `package main

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type PingResp struct {
	OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func ping(_ context.Context, _ goort.NoInput) (PingResp, error) {
	return PingResp{OK: true}, nil
}

func main() {
	_, _ = goort.New(
		goort.Options{AppID: "clifx"},
		goort.PublicGet(goort.PublicSpec{ID: "clifx.ping", Path: "/ping"}, ping),
	)
}
`

func TestP1a1_A01_A04_A06_CLIFreshGraphAndOutputSeparation(t *testing.T) {
	dir := setupCLIFixture(t, validCLIFixture)
	outFile := filepath.Join(t.TempDir(), "openapi.json")

	t.Run("P1a1-A01_FreshGraphIgnoresAndPreservesCache", func(t *testing.T) {
		cacheDir := filepath.Join(dir, ".goort", "cache")
		if err := os.MkdirAll(cacheDir, 0o755); err != nil {
			t.Fatalf("mkdir cache: %v", err)
		}
		poisonPath := filepath.Join(cacheDir, "poison.json")
		poisonBytes := []byte(`{"corrupted":true}`)
		if err := os.WriteFile(poisonPath, poisonBytes, 0o644); err != nil {
			t.Fatalf("write poison: %v", err)
		}

		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", outFile, "--format=json"}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
		var env struct {
			Status string `json:"status"`
			Data   struct {
				Fresh             bool   `json:"fresh"`
				SHA256            string `json:"sha256"`
				OperationCount    int    `json:"operationCount"`
				ProjectionVersion string `json:"projectionVersion"`
			} `json:"data"`
		}
		if err := jsonv2.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("unmarshal envelope: %v\n%s", err, stdout.String())
		}
		if env.Status != "PASS" || !env.Data.Fresh || env.Data.OperationCount != 1 || env.Data.SHA256 == "" || env.Data.ProjectionVersion != "goort.openapi/v1" {
			t.Fatalf("unexpected envelope: %+v", env)
		}
		gotPoison, err := os.ReadFile(poisonPath)
		if err != nil || !bytes.Equal(gotPoison, poisonBytes) {
			t.Fatalf("A01: Fresh AGC should not touch cache file")
		}
	})

	t.Run("P1a1-A06_StdoutSeparation", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out=-", "--format=json"}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("expected exit 0, got %d; stderr=%s", code, stderr.String())
		}
		var doc map[string]any
		if err := jsonv2.Unmarshal(stdout.Bytes(), &doc); err != nil {
			t.Fatalf("unmarshal stdout OpenAPI: %v\n%s", err, stdout.String())
		}
		if doc["openapi"] != "3.1.1" || doc["protocolVersion"] != nil {
			t.Fatalf("A06: --out=- must emit pure OpenAPI JSON without CLI envelope, got keys: %v", doc)
		}
	})

	t.Run("P1a1-A04_ErrorAndCancelPreserveExistingFile", func(t *testing.T) {
		origBytes, err := os.ReadFile(outFile)
		if err != nil {
			t.Fatalf("read existing outFile: %v", err)
		}

		// Cancelled context
		cctx, cancel := context.WithCancel(t.Context())
		cancel()
		var stdout, stderr bytes.Buffer
		code := cli.Run(cctx, []string{"gen", "openapi", "--dir", dir, "--out", outFile}, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected non-zero exit on cancelled context")
		}
		afterCancel, _ := os.ReadFile(outFile)
		if !bytes.Equal(origBytes, afterCancel) {
			t.Fatal("A04: cancelled run modified existing output file")
		}

		// Broken Go source
		badDir := setupCLIFixture(t, "package main\nfunc broken( {\n")
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{"gen", "openapi", "--dir", badDir, "--out", outFile}, &stdout, &stderr)
		if code == 0 {
			t.Fatal("expected non-zero exit on broken Go source")
		}
		afterErr, _ := os.ReadFile(outFile)
		if !bytes.Equal(origBytes, afterErr) {
			t.Fatal("A04: failed run modified existing output file")
		}
	})
}

func TestP1a1_G04_G05_CLICheckAndAtomicWrite(t *testing.T) {
	dir := setupCLIFixture(t, validCLIFixture)
	tmpDir := t.TempDir()
	outFile := filepath.Join(tmpDir, "openapi.json")

	var stdout, stderr bytes.Buffer
	if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", outFile}, &stdout, &stderr); code != 0 {
		t.Fatalf("initial write failed (%d): %s", code, stderr.String())
	}

	t.Run("P1a1-G04_CheckMode", func(t *testing.T) {
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", outFile, "--check"}, &stdout, &stderr); code != 0 {
			t.Fatalf("--check should pass (exit 0), got %d: %s", code, stderr.String())
		}

		// Missing file -> exit 1 without creating it
		missing := filepath.Join(tmpDir, "missing.json")
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", missing, "--check"}, &stdout, &stderr); code != 1 {
			t.Fatalf("--check on missing file should exit 1, got %d", code)
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatal("--check must be read-only and not create missing file")
		}

		// Drift -> exit 1 without overwriting
		if err := os.WriteFile(outFile, []byte(`{"drifted":true}`), 0o644); err != nil {
			t.Fatalf("write drift: %v", err)
		}
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", outFile, "--check"}, &stdout, &stderr); code != 1 {
			t.Fatalf("--check on drifted file should exit 1, got %d", code)
		}
		afterDrift, _ := os.ReadFile(outFile)
		if string(afterDrift) != `{"drifted":true}` {
			t.Fatal("--check must not overwrite drifted file")
		}

		// --check with --out=- -> exit 2
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out=-", "--check"}, &stdout, &stderr); code != 2 {
			t.Fatalf("--check with --out=- should exit 2, got %d", code)
		}
	})

	t.Run("P1a1-G05_RejectSymlinkAndDirectory", func(t *testing.T) {
		targetDir := filepath.Join(tmpDir, "isdir")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", targetDir}, &stdout, &stderr); code == 0 {
			t.Fatal("expected directory --out to be rejected")
		}

		realTarget := filepath.Join(tmpDir, "real.json")
		_ = os.WriteFile(realTarget, []byte("keep"), 0o644)
		symTarget := filepath.Join(tmpDir, "sym.json")
		if err := os.Symlink(realTarget, symTarget); err != nil {
			t.Skipf("symlink not supported: %v", err)
		}
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--dir", dir, "--out", symTarget}, &stdout, &stderr); code == 0 {
			t.Fatal("expected symlink --out to be rejected")
		}
		got, _ := os.ReadFile(realTarget)
		if string(got) != "keep" {
			t.Fatal("symlink target was modified")
		}

		entries, err := os.ReadDir(tmpDir)
		if err != nil {
			t.Fatalf("readdir: %v", err)
		}
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".goort-openapi-") {
				t.Fatalf("leftover temp file: %s", e.Name())
			}
		}
	})
}
