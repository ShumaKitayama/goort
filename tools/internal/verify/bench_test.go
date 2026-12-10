package verify_test

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/verify"
)

func BenchmarkVerifyFast_Unchanged(b *testing.B) {
	ws := copyMediumFixture(&testing.T{})
	if _, code := verify.Run(b.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast}); code != 0 {
		b.Fatalf("warmup failed: %d", code)
	}
	b.ResetTimer()
	for b.Loop() {
		_, code := verify.Run(b.Context(), verify.Request{Dir: ws, Mode: verify.ModeFast})
		if code != 0 {
			b.Fatalf("fast failed: %d", code)
		}
	}
}

func TestP1b1_Perf_FastAndFull(t *testing.T) {
	if os.Getenv("GOORT_RUN_PERF") != "1" {
		t.Skip("set GOORT_RUN_PERF=1 to run P1b-1 CLI latency measurements")
	}

	binDir := t.TempDir()
	goortBin := filepath.Join(binDir, "goort")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-mod=readonly", "-o", goortBin, "../../cmd/goort").CombinedOutput(); err != nil {
		t.Fatalf("build goort: %v\n%s", err, string(out))
	}

	ws := copyMediumFixture(t)
	// Warm up AGC incremental cache once
	if out, err := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--format=json", "--dir="+ws).CombinedOutput(); err != nil {
		t.Fatalf("warmup failed: %v\n%s", err, string(out))
	}

	const iterations = 20
	unchangedMs := make([]float64, 0, iterations)
	for range iterations {
		start := time.Now()
		cmd := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--format=json", "--dir="+ws)
		var outBuf bytes.Buffer
		cmd.Stdout = &outBuf
		if err := cmd.Run(); err != nil {
			t.Fatalf("F04 run failed: %v", err)
		}
		unchangedMs = append(unchangedMs, float64(time.Since(start).Nanoseconds())/1e6)
	}
	slices.Sort(unchangedMs)
	medU := unchangedMs[len(unchangedMs)/2]
	p95U := unchangedMs[(len(unchangedMs)*95-1)/100]
	maxU := unchangedMs[len(unchangedMs)-1]
	t.Logf("F04 Fast unchanged (N=%d): median=%.2fms p95=%.2fms max=%.2fms (budget p95<=250ms)",
		iterations, medU, p95U, maxU)

	// F05: Single-file edit in pkg/health/routes.go
	healthFile := filepath.Join(ws, "pkg", "health", "routes.go")
	origHealth, err := os.ReadFile(healthFile)
	if err != nil {
		t.Fatal(err)
	}
	singleEditMs := make([]float64, 0, iterations)
	for i := range iterations {
		edited := string(origHealth) + fmt.Sprintf("\n// edit %d\n", i)
		if err := os.WriteFile(healthFile, []byte(edited), 0o644); err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		cmd := exec.CommandContext(t.Context(), goortBin, "verify", "--fast", "--format=json", "--dir="+ws)
		var outBuf bytes.Buffer
		cmd.Stdout = &outBuf
		if err := cmd.Run(); err != nil {
			t.Fatalf("F05 run failed: %v", err)
		}
		singleEditMs = append(singleEditMs, float64(time.Since(start).Nanoseconds())/1e6)
	}
	_ = os.WriteFile(healthFile, origHealth, 0o644)
	slices.Sort(singleEditMs)
	medE := singleEditMs[len(singleEditMs)/2]
	p95E := singleEditMs[(len(singleEditMs)*95-1)/100]
	maxE := singleEditMs[len(singleEditMs)-1]
	t.Logf("F05 Fast single-file edit (N=%d): median=%.2fms p95=%.2fms max=%.2fms (budget p95<=500ms)",
		iterations, medE, p95E, maxE)

	// F06: Full sequential stage timings
	snapDir := filepath.Join(ws, ".goort", "contracts")
	writeSnapshotsForDir(t, ws, snapDir)
	oaPath := filepath.Join(t.TempDir(), "openapi.json")
	if out, err := exec.CommandContext(t.Context(), goortBin, "gen", "openapi", "--dir="+ws, "--entrypoint=public-api", "--auth-scheme=bearer", "--out="+oaPath).CombinedOutput(); err != nil {
		t.Fatalf("gen openapi: %v\n%s", err, string(out))
	}
	sdkDir := filepath.Join(t.TempDir(), "sdk")
	if out, err := exec.CommandContext(t.Context(), goortBin, "gen", "sdk", "--dir="+ws, "--entrypoint=public-api", "--auth-scheme=bearer", "--out="+sdkDir).CombinedOutput(); err != nil {
		t.Fatalf("gen sdk: %v\n%s", err, string(out))
	}
	fullCmd := exec.CommandContext(t.Context(), goortBin, "verify", "--full", "--sequential", "--format=json",
		"--dir="+ws, "--entrypoint=public-api", "--auth-scheme=bearer", "--contracts="+snapDir, "--openapi="+oaPath, "--sdk-dir="+sdkDir)
	var fullOut bytes.Buffer
	fullCmd.Stdout = &fullOut
	if err := fullCmd.Run(); err != nil {
		t.Fatalf("F06 full sequential failed: %v\n%s", err, fullOut.String())
	}
	var env protocol.Envelope
	if err := json.Unmarshal(bytes.TrimSpace(fullOut.Bytes()), &env); err != nil {
		t.Fatalf("F06 decode: %v", err)
	}
	rawData, _ := json.Marshal(env.Data)
	var rep verify.VerificationReport
	if err := json.Unmarshal(rawData, &rep); err != nil {
		t.Fatalf("F06 decode report: %v", err)
	}
	var parts []string
	for _, sr := range rep.StageResults {
		parts = append(parts, fmt.Sprintf("%s=%s(%.1fms)", sr.StageID, sr.Status, sr.DurationMs))
	}
	t.Logf("F06 Full sequential total=%.1fms stages=[%s]", rep.Execution.TotalMs, strings.Join(parts, ", "))
}
