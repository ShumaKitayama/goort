package cli_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/cli"
)

func fileSHA256(t *testing.T, p string) string {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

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
	oasSHA := fileSHA256(t, oasBin)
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
		// Report mode without --oasdiff-sha256 (when env is empty) must exit 2 before running oasdiff.
		t.Setenv("GOORT_OASDIFF_SHA256", "")
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--format=json",
		}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("D02: report mode without --oasdiff-sha256 must exit 2, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}

		// Report mode with --oasdiff-sha256 and without snapshots -> exit 0, SOURCE_ONLY_UNVERIFIED, Tier 0, sha256Verified=true.
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--oasdiff-sha256", oasSHA,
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
					Tool                 struct {
						SHA256Verified bool `json:"sha256Verified"`
					} `json:"tool"`
					Decisions struct {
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
		if env.Status != "PASS" || env.Data.Report.ReportVersion != "goort.openapi-compat/v1" || env.Data.Report.BaselineVerification != "SOURCE_ONLY_UNVERIFIED" || !env.Data.Report.Tool.SHA256Verified {
			t.Fatalf("D10: unexpected report envelope: %+v", env)
		}
		if !strings.Contains(env.Data.Report.Verification.TrustTier, "Tier 0") {
			t.Fatalf("D10: expected Tier 0 trust scope, got %q", env.Data.Report.Verification.TrustTier)
		}

		// D05: --check without --oasdiff-sha256 (when env is empty) must exit 2.
		t.Setenv("GOORT_OASDIFF_SHA256", "")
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
		if code != 2 {
			t.Fatalf("--check without --oasdiff-sha256 must exit 2, got %d; stdout=%s", code, stdout.String())
		}

		// D05: --check without snapshots -> exit 1 (INVALID) and does NOT write snapshots.
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", baseDir,
			"--dir", candDir,
			"--oasdiff-bin", oasBin,
			"--oasdiff-sha256", oasSHA,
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
			"--oasdiff-sha256", oasSHA,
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
		if code := cli.Run(t.Context(), []string{"diff", "openapi", "--base-dir", baseDir, "--dir", baseDir, "--oasdiff-bin", oasBin, "--oasdiff-sha256", oasSHA}, &stdout, &stderr); code != 2 {
			t.Fatalf("expected exit 2 when --base-dir == --dir, got %d", code)
		}
		for _, badTimeout := range []string{"-1s", "0s"} {
			stdout.Reset()
			stderr.Reset()
			code := cli.Run(t.Context(), []string{
				"diff", "openapi",
				"--base-dir", baseDir,
				"--dir", candDir,
				"--oasdiff-bin", oasBin,
				"--oasdiff-sha256", oasSHA,
				"--timeout=" + badTimeout,
				"--format=json",
			}, &stdout, &stderr)
			if code != 2 {
				t.Fatalf("expected exit 2 for --timeout=%s, got %d; stdout=%s stderr=%s", badTimeout, code, stdout.String(), stderr.String())
			}
			var errEnv struct {
				Status   string `json:"status"`
				ExitCode int    `json:"exitCode"`
				Error    string `json:"error"`
			}
			if err := jsonv2.Unmarshal(stdout.Bytes(), &errEnv); err != nil {
				t.Fatalf("expected valid JSON error envelope for --timeout=%s: %v\n%s", badTimeout, err, stdout.String())
			}
			if errEnv.Status != "ERROR" || errEnv.ExitCode != 2 || !strings.Contains(errEnv.Error, "--timeout") {
				t.Fatalf("unexpected error envelope for --timeout=%s: %+v", badTimeout, errEnv)
			}
		}
	})

	t.Run("P1a2-D06_CheckRejectsNarrowedPackagesAndCatchesOtherAppRemoval", func(t *testing.T) {
		stablePkg := `package stable

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type Out struct {
	OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func ping(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }

func NewApp() (*goort.App, error) {
	return goort.New(goort.Options{AppID: "stable"}, goort.PublicGet(goort.PublicSpec{ID: "stable.ping", Path: "/ping"}, ping))
}
`
		billingBasePkg := `package billing

import (
	"context"
	"github.com/ShumaKitayama/goort"
)

type Out struct {
	OK bool ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
}

func status(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }
func invoice(_ context.Context, _ goort.NoInput) (Out, error) { return Out{OK: true}, nil }

func NewApp() (*goort.App, error) {
	return goort.New(
		goort.Options{AppID: "billing"},
		goort.PublicGet(goort.PublicSpec{ID: "billing.status", Path: "/status"}, status),
		goort.PublicGet(goort.PublicSpec{ID: "billing.invoice", Path: "/invoice"}, invoice),
	)
}
`
		billingCandPkg := strings.Replace(billingBasePkg,
			"goort.PublicGet(goort.PublicSpec{ID: \"billing.invoice\", Path: \"/invoice\"}, invoice),\n\t", "", 1)

		makeTwoAppDir := func(bSrc string) string {
			d := setupCLIFixture(t, "package main\nfunc main() {}\n")
			for rel, content := range map[string]string{
				"pkg/stable/app.go":  stablePkg,
				"pkg/billing/app.go": bSrc,
			} {
				full := filepath.Join(d, rel)
				if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var out, errBuf bytes.Buffer
			if code := cli.Run(t.Context(), []string{"snapshot", "--write", "--dir", d}, &out, &errBuf); code != 0 {
				t.Fatalf("snapshot --write failed (%d): %s", code, errBuf.String())
			}
			return d
		}

		bDir := makeTwoAppDir(billingBasePkg)
		cDir := makeTwoAppDir(billingCandPkg)

		// 1. Passing narrowed package pattern `./pkg/stable` with --check MUST be rejected (exit 2).
		var stdout, stderr bytes.Buffer
		code := cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", bDir,
			"--dir", cDir,
			"--entrypoint", "stable",
			"--oasdiff-bin", oasBin,
			"--oasdiff-sha256", oasSHA,
			"--check",
			"--format=json",
			"./pkg/stable",
		}, &stdout, &stderr)
		if code != 2 {
			t.Fatalf("expected exit 2 for narrowed package pattern in --check mode, got %d; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
		}

		// 2. Full-module --check --entrypoint=stable MUST still catch billing's /invoice removal -> BLOCK (exit 1).
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(t.Context(), []string{
			"diff", "openapi",
			"--base-dir", bDir,
			"--dir", cDir,
			"--entrypoint", "stable",
			"--oasdiff-bin", oasBin,
			"--oasdiff-sha256", oasSHA,
			"--check",
			"--format=json",
		}, &stdout, &stderr)
		if code != 1 || !strings.Contains(stdout.String(), `"localDecision":"BLOCK"`) {
			t.Fatalf("expected exit 1 and localDecision=BLOCK when billing /invoice is removed, got %d; stdout=%s", code, stdout.String())
		}
	})
}
