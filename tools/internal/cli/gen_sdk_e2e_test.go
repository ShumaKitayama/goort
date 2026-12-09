package cli_test

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/cli"
)

func sdkgenToolchainDirForCLI(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("GOORT_SDKGEN_DIR"); p != "" {
		return p
	}
	const defaultInstalled = "/tmp/goort-p1a3-tools"
	if _, err := os.Stat(filepath.Join(defaultInstalled, "node_modules", "@hey-api", "openapi-ts", "package.json")); err == nil {
		return defaultInstalled
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", "sdkgen"))
}

func TestP1a3_D01_D03_D04_D07_CLIGenSDK(t *testing.T) {
	toolchainDir := sdkgenToolchainDirForCLI(t)
	appDir := setupCLIFixture(t, validCLIFixture)
	outDir := filepath.Join(t.TempDir(), "sdk-out")

	t.Run("P1a3-D01_HelpAndArgErrorsExit2", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := cli.Run(t.Context(), []string{"gen", "sdk", "--help"}, &stdout, &stderr); code != 0 {
			t.Fatalf("expected exit 0 for --help, got %d", code)
		}

		// Missing --out -> exit 2
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "sdk", "--dir", appDir, "--format=json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 when --out missing, got %d", code)
		}

		// --out=- (stdout) -> exit 2
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "sdk", "--dir", appDir, "--out=-", "--format=json"}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 when --out=-, got %d", code)
		}

		// Narrowed package pattern -> exit 2
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "sdk", "--dir", appDir, "--out", outDir, "./subpkg"}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 for narrowed package pattern, got %d", code)
		}

		// Non-positive timeout -> exit 2
		for _, bad := range []string{"-1s", "0s"} {
			stdout.Reset()
			stderr.Reset()
			if code := cli.Run(t.Context(), []string{"gen", "sdk", "--dir", appDir, "--out", outDir, "--timeout=" + bad, "--format=json"}, &stdout, &stderr); code != 2 {
				t.Fatalf("expected exit 2 for --timeout=%s, got %d", bad, code)
			}
		}

		// Existing `gen openapi --help` still works.
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"gen", "openapi", "--help"}, &stdout, &stderr); code != 0 {
			t.Fatalf("expected exit 0 for gen openapi --help, got %d", code)
		}
	})

	t.Run("P1a3-D01_D03_D04_GenerateAndCheckAndNoSnapshotMutation", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"gen", "sdk",
			"--dir", appDir,
			"--out", outDir,
			"--toolchain-dir", toolchainDir,
			"--format=json",
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("gen sdk expected exit 0, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}

		var env struct {
			Status   string `json:"status"`
			ExitCode int    `json:"exitCode"`
			Data     struct {
				Report struct {
					ReportVersion string `json:"reportVersion"`
					Mode          string `json:"mode"`
					Status        string `json:"status"`
					Verification  struct {
						RuntimeRequestValidation  string `json:"runtimeRequestValidation"`
						RuntimeResponseValidation string `json:"runtimeResponseValidation"`
						TrustTier                 string `json:"trustTier"`
					} `json:"verification"`
				} `json:"report"`
			} `json:"data"`
		}
		if err := jsonv2.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("D01: stdout must be single valid JSON: %v\n%s", err, stdout.String())
		}
		if env.Status != "PASS" || env.Data.Report.ReportVersion != "goort.sdk-generation/v1" || env.Data.Report.Verification.RuntimeResponseValidation != "ENFORCED" || env.Data.Report.Verification.RuntimeRequestValidation != "ENFORCED" {
			t.Fatalf("unexpected gen sdk envelope: %+v", env)
		}
		if !strings.Contains(env.Data.Report.Verification.TrustTier, "Tier 0") {
			t.Fatalf("expected Tier 0 in verification, got %q", env.Data.Report.Verification.TrustTier)
		}

		// D04: SDK generation must NOT create .goort/contracts or .goort/policy.json.
		if _, err := os.Stat(filepath.Join(appDir, ".goort", "contracts")); !os.IsNotExist(err) {
			t.Fatal("D04: gen sdk must not write .goort/contracts")
		}

		// D03: --check passes when synced.
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"gen", "sdk",
			"--dir", appDir,
			"--out", outDir,
			"--toolchain-dir", toolchainDir,
			"--check",
			"--format=json",
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("D03: --check on synced SDK expected exit 0, got %d; stdout=%s", code, stdout.String())
		}

		// D03: Editing a managed file causes --check to exit 1 (drift) without repairing it.
		idxPath := filepath.Join(outDir, "index.ts")
		origIdx, err := os.ReadFile(idxPath)
		if err != nil {
			t.Fatal(err)
		}
		drifted := append(origIdx, []byte("\n// manual drift\n")...)
		if err := os.WriteFile(idxPath, drifted, 0o644); err != nil {
			t.Fatal(err)
		}
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"gen", "sdk",
			"--dir", appDir,
			"--out", outDir,
			"--toolchain-dir", toolchainDir,
			"--check",
			"--format=json",
		}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("D03: --check with drifted file must exit 1, got %d; stdout=%s", code, stdout.String())
		}
		afterCheck, _ := os.ReadFile(idxPath)
		if !bytes.Equal(afterCheck, drifted) {
			t.Fatal("D03: --check must be read-only and never overwrite drifted file")
		}
	})

	t.Run("P1a3-D07_MissingToolchainFailsExplicitly", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"gen", "sdk",
			"--dir", appDir,
			"--out", filepath.Join(t.TempDir(), "out-missing-tc"),
			"--toolchain-dir", filepath.Join(t.TempDir(), "does-not-exist"),
			"--format=json",
		}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("D07: missing toolchain must exit 1, got %d; stdout=%s", code, stdout.String())
		}
	})
}
