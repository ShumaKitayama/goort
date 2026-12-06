package parity_test

import (
	"slices"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/cmd/apps"
	"github.com/ShumaKitayama/goort/tools/testdata/smallapp"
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
	if !slices.Equal(sSet.Apps[0].Contract.CSRFContract.TrustedOrigins, sReg.CSRF.TrustedOrigins) {
		t.Fatalf("smallapp TrustedOrigins mismatch: snapshot=%v runtime=%v", sSet.Apps[0].Contract.CSRFContract.TrustedOrigins, sReg.CSRF.TrustedOrigins)
	}
	if !slices.Equal(sSet.Apps[0].Contract.CSRFContract.BypassPatterns, sReg.CSRF.BypassPatterns) {
		t.Fatalf("smallapp BypassPatterns mismatch: snapshot=%v runtime=%v", sSet.Apps[0].Contract.CSRFContract.BypassPatterns, sReg.CSRF.BypassPatterns)
	}
	// Verify operation-level effective limits and IDs match runtime registry
	regOps := make(map[string]int, len(sReg.Operations))
	for i, ro := range sReg.Operations {
		regOps[ro.ID] = i
	}
	for _, op := range sSet.Operations {
		idx, ok := regOps[op.OperationID]
		if !ok {
			t.Fatalf("smallapp operation %q missing in runtime registry", op.OperationID)
		}
		ro := sReg.Operations[idx]
		lim := op.Contract.Reliability.EffectiveLimits
		if lim.DeadlineMs != nil && *lim.DeadlineMs != ro.EffectiveLimits.DeadlineMs {
			t.Fatalf("smallapp op %q deadlineMs mismatch: static=%d runtime=%d", op.OperationID, *lim.DeadlineMs, ro.EffectiveLimits.DeadlineMs)
		}
		if lim.MaxBodyBytes != nil && *lim.MaxBodyBytes != ro.EffectiveLimits.MaxBodyBytes {
			t.Fatalf("smallapp op %q maxBodyBytes mismatch: static=%d runtime=%d", op.OperationID, *lim.MaxBodyBytes, ro.EffectiveLimits.MaxBodyBytes)
		}
		if lim.MaxProfileConcurrency != nil && *lim.MaxProfileConcurrency != ro.EffectiveLimits.MaxProfileConcurrency {
			t.Fatalf("smallapp op %q maxProfileConcurrency mismatch: static=%d runtime=%d", op.OperationID, *lim.MaxProfileConcurrency, ro.EffectiveLimits.MaxProfileConcurrency)
		}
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
