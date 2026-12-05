package parity_test

import (
	"slices"
	"testing"

	"github.com/goort-dev/goort/tools/internal/agc"
	"github.com/goort-dev/goort/tools/internal/contracts"
	"github.com/goort-dev/goort/tools/testdata/mediumapp/cmd/apps"
	"github.com/goort-dev/goort/tools/testdata/smallapp"
)

func TestAppContractParity(t *testing.T) {
	root := toolsRoot(t)

	sApp, err := smallapp.NewApp()
	if err != nil {
		t.Fatal(err)
	}
	pubApp, err := apps.NewPublicApp()
	if err != nil {
		t.Fatal(err)
	}
	admApp, err := apps.NewAdminApp()
	if err != nil {
		t.Fatal(err)
	}

	// Compare SmallApp snapshot AppContract vs Runtime RegistrySnapshot
	sRes := agc.Analyze(root, []string{"./testdata/smallapp"}, nil)
	sSet, err := contracts.BuildSnapshotSet(sRes)
	if err != nil {
		t.Fatalf("smallapp BuildSnapshotSet: %v", err)
	}
	sReg := sApp.InspectRegistry()
	if len(sSet.Apps) != 1 || sSet.Apps[0].EntrypointID != sReg.AppID {
		t.Fatalf("smallapp AppID parity mismatch: snapshot=%+v runtime=%q", sSet.Apps, sReg.AppID)
	}
	if len(sSet.Operations) != len(sReg.Operations) {
		t.Fatalf("smallapp operation count mismatch: snapshot=%d runtime=%d", len(sSet.Operations), len(sReg.Operations))
	}
	if sSet.Apps[0].Contract.GlobalConcurrency == nil || *sSet.Apps[0].Contract.GlobalConcurrency != sReg.GlobalConcurrency {
		t.Fatalf("smallapp GlobalConcurrency mismatch: snapshot=%v runtime=%d", sSet.Apps[0].Contract.GlobalConcurrency, sReg.GlobalConcurrency)
	}
	if sSet.Apps[0].Contract.CSRFContract.Mechanism != sReg.CSRF.Mechanism {
		t.Fatalf("smallapp CSRF mechanism mismatch: snapshot=%q runtime=%q", sSet.Apps[0].Contract.CSRFContract.Mechanism, sReg.CSRF.Mechanism)
	}

	// Compare MediumApp (2 Apps) snapshot AppContracts vs Runtime RegistrySnapshots
	mRes := agc.Analyze(root, []string{"./testdata/mediumapp/..."}, nil)
	mSet, err := contracts.BuildSnapshotSet(mRes)
	if err != nil {
		t.Fatalf("mediumapp BuildSnapshotSet: %v", err)
	}
	if len(mSet.Apps) != 2 {
		t.Fatalf("expected 2 App snapshots in mediumapp, got %d", len(mSet.Apps))
	}
	regs := map[string]int{
		pubApp.InspectRegistry().AppID: len(pubApp.InspectRegistry().Operations),
		admApp.InspectRegistry().AppID: len(admApp.InspectRegistry().Operations),
	}
	for _, appSnap := range mSet.Apps {
		wantOps, ok := regs[appSnap.EntrypointID]
		if !ok {
			t.Fatalf("unexpected App snapshot %q", appSnap.EntrypointID)
		}
		gotOps := 0
		for _, op := range mSet.Operations {
			if op.EntrypointID == appSnap.EntrypointID {
				gotOps++
			}
		}
		if gotOps != wantOps {
			t.Fatalf("App %q operation count mismatch: snapshot=%d runtime=%d", appSnap.EntrypointID, gotOps, wantOps)
		}
		if appSnap.Contract.CSRFContract.Mechanism != "net_http_cross_origin_protection" {
			t.Fatalf("unexpected CSRF mechanism: %q", appSnap.Contract.CSRFContract.Mechanism)
		}
		_ = slices.Sort[[]string]
	}
}
