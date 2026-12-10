package cli_test

import (
	"bytes"
	"encoding/json/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func TestP1b1_CLI_VerifyE2E(t *testing.T) {
	goortBin, _ := buildCLIBinaries(t)
	ws := copyMediumToTemp(t)
	// Ensure go test -json ./... executes >0 tests inside ws for --full (F03).
	if err := os.WriteFile(filepath.Join(ws, "pkg", "billing", "smoke_test.go"), []byte("package billing_test\n\nimport \"testing\"\n\nfunc TestSmoke(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// A03: Missing mode & duplicate mode rejected with exit code 2
	for _, args := range [][]string{
		{"verify", "--dir=" + ws},
		{"verify", "--fast", "--full", "--dir=" + ws},
	} {
		cmd := exec.CommandContext(t.Context(), goortBin, args...)
		var outBuf, errBuf bytes.Buffer
		cmd.Stdout = &outBuf
		cmd.Stderr = &errBuf
		err := cmd.Run()
		if err == nil {
			t.Fatalf("A03 expected exit code 2 for %v, got 0", args)
		}
		if cmd.ProcessState.ExitCode() != 2 {
			t.Fatalf("A03 expected exit code 2 for %v, got %d (%s)", args, cmd.ProcessState.ExitCode(), errBuf.String())
		}
	}

	// D01: Forbidden self-attested flags rejected with exit code 2
	for _, flag := range []string{
		"--trusted",
		"--tier=1",
		"--trust-tier=1",
		"--approved",
		"--skip-required-verification",
		"--parity-result=PASS",
	} {
		cmd := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--dir="+ws, flag)
		if err := cmd.Run(); err == nil || cmd.ProcessState.ExitCode() != 2 {
			t.Fatalf("D01 expected exit code 2 for %s", flag)
		}
	}

	// A01 + E01 + E06: goort verify --fast --format=json
	cmdFast := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--format=json", "--dir="+ws)
	var fastOut, fastErr bytes.Buffer
	cmdFast.Stdout = &fastOut
	cmdFast.Stderr = &fastErr
	if err := cmdFast.Run(); err != nil {
		t.Fatalf("A01 fast CLI failed: %v\nstderr=%s\nstdout=%s", err, fastErr.String(), fastOut.String())
	}
	var envFast protocol.Envelope
	if err := json.Unmarshal(bytes.TrimSpace(fastOut.Bytes()), &envFast); err != nil {
		t.Fatalf("E01/E06 fast stdout is not clean single JSON: %v\nraw=%s", err, fastOut.String())
	}
	if envFast.Command != "verify" || envFast.Status != "PASS" || envFast.ExitCode != 0 {
		t.Fatalf("A01 unexpected fast envelope: status=%s exit=%d", envFast.Status, envFast.ExitCode)
	}

	// Write snapshots via CLI so --full succeeds cleanly without mutating anything during verify
	cmdSnap := exec.CommandContext(t.Context(), goortBin, "snapshot", "--write", "--dir="+ws)
	if out, err := cmdSnap.CombinedOutput(); err != nil {
		t.Fatalf("snapshot --write failed: %v\n%s", err, string(out))
	}

	// A02 + E01 + E06: goort verify --full --format=json
	cmdFull := exec.CommandContext(t.Context(), goortBin, "verify", "--full", "--format=json", "--dir="+ws)
	var fullOut, fullErr bytes.Buffer
	cmdFull.Stdout = &fullOut
	cmdFull.Stderr = &fullErr
	if err := cmdFull.Run(); err != nil {
		t.Fatalf("A02 full CLI failed: %v\nstderr=%s\nstdout=%s", err, fullErr.String(), fullOut.String())
	}
	if strings.Contains(fullOut.String(), "=== RUN") {
		t.Fatalf("E06 external go test output leaked into JSON stdout")
	}
	var envFull protocol.Envelope
	if err := json.Unmarshal(bytes.TrimSpace(fullOut.Bytes()), &envFull); err != nil {
		t.Fatalf("E01/E06 full stdout is not clean single JSON: %v\nraw=%s", err, fullOut.String())
	}
	if envFull.Command != "verify" || envFull.Status != "PASS" || envFull.ExitCode != 0 {
		t.Fatalf("A02 unexpected full envelope: status=%s exit=%d", envFull.Status, envFull.ExitCode)
	}

	// Regression: --fast --require-stage=real_http_e2e must fail with exit code 2 (not PASS)
	cmdFastReq := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--require-stage=real_http_e2e", "--format=json", "--dir="+ws)
	if err := cmdFastReq.Run(); err == nil || cmdFastReq.ProcessState.ExitCode() != 2 {
		t.Fatalf("expected exit code 2 for --fast --require-stage=real_http_e2e, got err=%v", err)
	}

	// Regression: --full --tags=failtag must run go test with -tags=failtag and fail (exit 1)
	taggedTest := "//go:build failtag\n\npackage billing_test\n\nimport \"testing\"\n\nfunc TestFailTag(t *testing.T) { t.Fatal(\"failtag\") }\n"
	if err := os.WriteFile(filepath.Join(ws, "pkg", "billing", "failtag_test.go"), []byte(taggedTest), 0o644); err != nil {
		t.Fatal(err)
	}
	cmdTag := exec.CommandContext(t.Context(), goortBin, "verify", "--full", "--tags=failtag", "--format=json", "--dir="+ws)
	if err := cmdTag.Run(); err == nil || cmdTag.ProcessState.ExitCode() != 1 {
		t.Fatalf("expected exit code 1 for --full --tags=failtag, got err=%v", err)
	}
}
