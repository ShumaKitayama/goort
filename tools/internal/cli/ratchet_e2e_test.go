package cli_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/protocol"
	"github.com/ShumaKitayama/goort/tools/internal/ratchet"
)

func TestCLI_CheckRatchetAndDiffPolicy_E2E(t *testing.T) {
	goortBin, _ := buildCLIBinaries(t)
	ws := copyMediumToTemp(t)
	baseDir := filepath.Join(t.TempDir(), "base-contracts")

	// Write baseline and candidate snapshots
	code, _, _ := runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--contracts-dir="+baseDir, "--format=json")
	if code != 0 {
		t.Fatalf("write base failed: code=%d", code)
	}
	code, _, _ = runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--format=json")
	if code != 0 {
		t.Fatalf("write cand failed: code=%d", code)
	}

	// 1. Clean check --ratchet -> Exit 0, PASS
	code, out, errOut := runCLI(t, goortBin, "check", "--ratchet", "--base="+baseDir, "--dir="+ws, "--format=json")
	if code != 0 || errOut != "" {
		t.Fatalf("expected check --ratchet PASS, got code=%d stderr=%q out=%s", code, errOut, out)
	}

	// 2. Partial scope exclusion (--entrypoint) forbidden in --ratchet -> Exit 2
	code, _, _ = runCLI(t, goortBin, "check", "--ratchet", "--base="+baseDir, "--dir="+ws, "--entrypoint=public-api", "--format=json")
	if code != 2 {
		t.Fatalf("expected Exit 2 when --entrypoint used with --ratchet, got %d", code)
	}

	// 3. Mutate Tenant -> Public in orders/routes.go, update candidate snapshot, run check --ratchet -> Exit 1, BLOCK
	ordersFile := filepath.Join(ws, "pkg", "orders", "routes.go")
	origOrders, _ := os.ReadFile(ordersFile)
	mutated := strings.Replace(string(origOrders),
		`goort.TenantPost(goort.TenantSpec{ID: "orders.create", Path: "/api/tenants/{tenantId}/orders", Permission: "orders:create", Status: http.StatusCreated}`,
		`goort.PublicPost(goort.PublicSpec{ID: "orders.create", Path: "/api/tenants/{tenantId}/orders", Status: http.StatusCreated}`,
		1)
	mutated = strings.Replace(mutated, `func Create(goort.TenantContext,`, `func Create(context.Context,`, 1)
	if !strings.Contains(mutated, `"context"`) {
		mutated = strings.Replace(mutated, "import (\n", "import (\n\t\"context\"\n", 1)
	}
	if err := os.WriteFile(ordersFile, []byte(mutated), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _, _ = runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--format=json")
	if code != 0 {
		t.Fatalf("update cand snapshot failed: code=%d", code)
	}

	code, out, _ = runCLI(t, goortBin, "check", "--ratchet", "--base="+baseDir, "--dir="+ws, "--format=json")
	if code != 1 {
		t.Fatalf("expected Exit 1 on Tenant->Public BLOCK, got %d out=%s", code, out)
	}
	var env struct {
		protocol.Envelope
		Data struct {
			Ratchet ratchet.RatchetResult `json:"ratchet"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatalf("decode ratchet json: %v", err)
	}
	if env.Data.Ratchet.Decision != "BLOCK" || env.Data.Ratchet.Axes.Security != "BLOCK" {
		t.Fatalf("expected BLOCK decision & security BLOCK, got %+v", env.Data.Ratchet)
	}

	// 4. diff --policy=builtin -> Exit 0 even on BLOCK
	candDir := filepath.Join(ws, ".goort", "contracts")
	code, outDiff, _ := runCLI(t, goortBin, "diff", "--base="+baseDir, "--candidate="+candDir, "--policy=builtin", "--format=json")
	if code != 0 || !strings.Contains(outDiff, `"policyEvaluation":"BLOCK"`) {
		t.Fatalf("expected diff --policy=builtin Exit 0 with BLOCK, got code=%d out=%s", code, outDiff)
	}

	// 5. explain GOORT-RATCHET-SEC-001
	code, outExp, _ := runCLI(t, goortBin, "explain", "GOORT-RATCHET-SEC-001", "--format=json")
	if code != 0 || !strings.Contains(outExp, `"ruleId":"GOORT-RATCHET-SEC-001"`) {
		t.Fatalf("explain GOORT-RATCHET-SEC-001 failed: code=%d out=%s", code, outExp)
	}
}
