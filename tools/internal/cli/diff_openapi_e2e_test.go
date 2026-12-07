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

func pinnedOASDiffForCLI(t *testing.T) string {
	t.Helper()
	if p := os.Getenv("GOORT_OASDIFF_BIN"); p != "" {
		return p
	}
	const def = "/tmp/goort-p1a2-tools/oasdiff"
	if _, err := os.Stat(def); err == nil {
		return def
	}
	t.Fatalf("pinned oasdiff binary not found; set GOORT_OASDIFF_BIN or install to %s", def)
	return ""
}

func TestP1a2_D01_to_D10_CLIDiffOpenAPI(t *testing.T) {
	oasBin := pinnedOASDiffForCLI(t)
	baseDir := setupCLIFixture(t, validCLIFixture)
	candDir := setupCLIFixture(t, validCLIFixture)

	t.Run("P1a2-D01_LegacyDiffUnchanged", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		// Legacy `goort diff` without --base must still exit 2 with legacy error.
		code := cli.Run(t.Context(), []string{"diff"}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("expected legacy `goort diff` exit 2, got %d", code)
		}
	})

	t.Run("P1a2-D02_D05_D08_D10_ReportModeAndSnapshotCheck", func(t *testing.T) {
		// Report mode without snapshots -> exit 0, SOURCE_ONLY_UNVERIFIED, Tier 0.
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--format=json",
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("D02: report mode expected exit 0, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
		var env struct {
			Status   string `json:"status"`
			ExitCode int    `json:"exitCode"`
			Data     struct {
				Report struct {
					ReportVersion        string `json:"reportVersion"`
					BaselineVerification string `json:"baselineVerification"`
					Decisions            struct {
						LocalDecision string `json:"localDecision"`
					} `json:"decisions"`
					Verification struct {
						TrustTier string `json:"trustTier"`
					} `json:"verification"`
				} `json:"report"`
			} `json:"data"`
		}
		if err := jsonv2.Unmarshal(stdout.Bytes(), &env); err != nil {
			t.Fatalf("D08: stdout must be single valid JSON: %v\n%s", err, stdout.String())
		}
		if env.Status != "PASS" || env.Data.Report.ReportVersion != "goort.openapi-compat/v1" || env.Data.Report.BaselineVerification != "SOURCE_ONLY_UNVERIFIED" {
			t.Fatalf("D10: unexpected report envelope: %+v", env)
		}
		if !strings.Contains(env.Data.Report.Verification.TrustTier, "Tier 0") {
			t.Fatalf("D10: expected Tier 0 trust scope, got %q", env.Data.Report.Verification.TrustTier)
		}

		// D05: --check without snapshots -> exit 1 (INVALID) and does NOT write snapshots.
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--check",
			"--format=json",
		}, &stdout, &stderr)
		if code != 1 {
			t.Fatalf("D05: --check without snapshots must exit 1, got %d; stdout=%s", code, stdout.String())
		}
		if _, err := os.Stat(filepath.Join(candDir, ".goort", "contracts")); !os.IsNotExist(err) {
			t.Fatal("D09: --check must be read-only and never write .goort/contracts")
		}
	})

	t.Run("P1a2-D03_D09_SyncedSnapshotsCheckPassAndReadOnly", func(t *testing.T) {
		// Write valid snapshots using `goort snapshot --write` on both sides.
		for _, d := range []string{baseDir, candDir} {
			var out, errBuf bytes.Buffer
			if code := cli.Run(t.Context(), []string{"snapshot", "--write", "--dir", d}, &out, &errBuf); code != 0 {
				t.Fatalf("snapshot --write %s failed (%d): %s", d, code, errBuf.String())
			}
		}
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--check",
			"--format=json",
		}, &stdout, &stderr)
		if code != 0 {
			t.Fatalf("D03: --check with synced snapshots expected exit 0, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}
	})

	t.Run("P1a2-D08_ArgErrorsExit2", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := cli.Run(t.Context(), []string{"diff", "openapi", "--dir", candDir}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 when --base-dir missing, got %d", code)
		}
		stdout.Reset()
		stderr.Reset()
		if code := cli.Run(t.Context(), []string{"diff", "openapi", "--base-dir", baseDir, "--dir", baseDir, "--oasdiff-bin", oasBin}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 when --base-dir == --dir, got %d", code)
		}
	})
}
