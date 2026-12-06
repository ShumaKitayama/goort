package cli_test

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

func TestCLI_SnapshotAndDiff_E2E(t *testing.T) {
	goortBin, _ := buildCLIBinaries(t)
	ws := copyMediumToTemp(t)

	// 1. snapshot --check before bootstrap -> Exit 1, bootstrapRequired: true, no files created
	code, out, _ := runCLI(t, goortBin, "snapshot", "--check", "--dir="+ws, "--format=json")
	if code != 1 || !strings.Contains(out, `"bootstrapRequired":true`) {
		t.Fatalf("expected Exit 1 + bootstrapRequired:true, got code=%d out=%s", code, out)
	}
	if _, err := os.Stat(filepath.Join(ws, ".goort", "contracts")); !os.IsNotExist(err) {
		t.Fatalf("snapshot --check must be read-only")
	}

	// 2. --check + --write together -> Exit 2
	code, _, _ = runCLI(t, goortBin, "snapshot", "--check", "--write", "--dir="+ws, "--format=json")
	if code != 2 {
		t.Fatalf("expected Exit 2 for --check + --write, got %d", code)
	}

	// 3. snapshot --write -> Exit 0
	code, out, errOut := runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--format=json")
	if code != 0 || errOut != "" {
		t.Fatalf("snapshot --write failed: code=%d stderr=%q out=%s", code, errOut, out)
	}
	envWrite := decodeEnvelope(t, out)
	if envWrite.Status != "PASS" {
		t.Fatalf("unexpected snapshot write status: %+v", envWrite)
	}

	// 4. snapshot --check after write -> Exit 0, inSync: true
	code, out, _ = runCLI(t, goortBin, "snapshot", "--check", "--dir="+ws, "--format=json")
	if code != 0 || !strings.Contains(out, `"inSync":true`) {
		t.Fatalf("expected Exit 0 + inSync:true, got code=%d out=%s", code, out)
	}

	// Copy baseline contracts to separate dir, then mutate route from Tenant -> Public in ws and write candidate
	baseDir := filepath.Join(t.TempDir(), "base-contracts")
	candDir := filepath.Join(t.TempDir(), "cand-contracts")
	code, _, _ = runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--contracts-dir="+baseDir, "--format=json")
	if code != 0 {
		t.Fatalf("write baseDir failed: code=%d", code)
	}

	ordersFile := filepath.Join(ws, "pkg", "orders", "routes.go")
	origOrders, err := os.ReadFile(ordersFile)
	if err != nil {
		t.Fatal(err)
	}
	mutatedOrders := strings.Replace(string(origOrders),
		`goort.TenantPost(goort.TenantSpec{ID: "orders.create", Path: "/api/tenants/{tenantId}/orders", Permission: "orders:create", Status: http.StatusCreated}`,
		`goort.PublicPost(goort.PublicSpec{ID: "orders.create", Path: "/api/tenants/{tenantId}/orders", Status: http.StatusCreated}`,
		1)
	mutatedOrders = strings.Replace(mutatedOrders, `func Create(goort.TenantContext,`, `func Create(context.Context,`, 1)
	if !strings.Contains(mutatedOrders, `"context"`) {
		mutatedOrders = strings.Replace(mutatedOrders, "import (\n", "import (\n\t\"context\"\n", 1)
	}
	if mutatedOrders == string(origOrders) {
		// Fallback: replace Permission string in orders/routes.go
		mutatedOrders = strings.Replace(string(origOrders), `"orders:create"`, `"orders:write"`, 1)
		if mutatedOrders == string(origOrders) {
			t.Fatalf("failed to mutate orders/routes.go")
		}
	}
	if err := os.WriteFile(ordersFile, []byte(mutatedOrders), 0o644); err != nil {
		t.Fatal(err)
	}

	// snapshot --check against baseDir -> Exit 1 (out of sync)
	code, out, _ = runCLI(t, goortBin, "snapshot", "--check", "--dir="+ws, "--contracts-dir="+baseDir, "--format=json")
	if code != 1 || !strings.Contains(out, `"inSync":false`) {
		t.Fatalf("expected Exit 1 + inSync:false after route edit, got code=%d out=%s", code, out)
	}

	code, _, _ = runCLI(t, goortBin, "snapshot", "--write", "--dir="+ws, "--contracts-dir="+candDir, "--format=json")
	if code != 0 {
		t.Fatalf("write candDir failed: code=%d", code)
	}

	// 5. diff --base=... --candidate=... -> Exit 0 (even when BREAKING/UNKNOWN), policyEvaluation: NOT_RUN
	code, out, errOut = runCLI(t, goortBin, "diff", "--base="+baseDir, "--candidate="+candDir, "--format=json")
	if code != 0 || errOut != "" {
		t.Fatalf("diff failed: code=%d stderr=%q out=%s", code, errOut, out)
	}
	var envDiff struct {
		protocol.Envelope
		Data contracts.DiffResult `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &envDiff); err != nil {
		t.Fatalf("decode diff json: %v", err)
	}
	if envDiff.Data.Validity != "VALID" || !envDiff.Data.HasChanges || envDiff.Data.PolicyEvaluation != "NOT_RUN" {
		t.Fatalf("unexpected diff result: %+v", envDiff.Data)
	}

	// Filtered diff preserves full ChangeSetDigest
	code, outFiltered, _ := runCLI(t, goortBin, "diff", "--base="+baseDir, "--candidate="+candDir, "--operation=orders.create", "--format=json")
	if code != 0 {
		t.Fatalf("filtered diff failed: code=%d", code)
	}
	var envFiltered struct {
		Data contracts.DiffResult `json:"data"`
	}
	if err := json.Unmarshal([]byte(outFiltered), &envFiltered); err != nil {
		t.Fatal(err)
	}
	if envFiltered.Data.ChangeSetDigest != envDiff.Data.ChangeSetDigest {
		t.Fatalf("filtered diff must preserve full ChangeSetDigest")
	}

	// 6. diff without --base -> Exit 2
	code, _, _ = runCLI(t, goortBin, "diff", "--candidate="+candDir, "--format=json")
	if code != 2 {
		t.Fatalf("expected Exit 2 when --base is missing, got %d", code)
	}

	// 7. diff against corrupted snapshot -> Exit 1 (INVALID)
	_ = os.WriteFile(filepath.Join(candDir, "public-api", "_app.json"), []byte("{corrupt"), 0o644)
	code, outCorrupt, _ := runCLI(t, goortBin, "diff", "--base="+baseDir, "--candidate="+candDir, "--format=json")
	if code != 1 || !strings.Contains(outCorrupt, `"validity":"INVALID"`) {
		t.Fatalf("expected Exit 1 + INVALID on corrupt snapshot, got code=%d out=%s", code, outCorrupt)
	}
}
