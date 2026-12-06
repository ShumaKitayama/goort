package policy

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

func BenchmarkPolicyEvaluate_MediumChange(b *testing.B) {
	app := makeApp("public-api", 48)
	base := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create", nil, nil),
	})
	cand := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil),
	})
	diff := contracts.DiffSnapshotSets(base, cand)
	cfg := BuiltinDefaultPolicy()
	b.ResetTimer()
	for b.Loop() {
		res := Evaluate(diff, cfg, "builtin")
		if res.Decision != DecisionBlock {
			b.Fatal("expected BLOCK")
		}
	}
}

func BenchmarkPolicyEvaluate_Large300Routes(b *testing.B) {
	apps := make([]contracts.AppSnapshotEnvelope, 0, 3)
	baseOps := make([]contracts.OperationSnapshotEnvelope, 0, 300)
	candOps := make([]contracts.OperationSnapshotEnvelope, 0, 300)
	for a := range 3 {
		ep := fmt.Sprintf("app-%02d", a+1)
		apps = append(apps, makeApp(ep, 48))
		for o := range 100 {
			opID := fmt.Sprintf("domain%03d.op", o+1)
			baseOps = append(baseOps, makeOp(ep, opID, "POST", fmt.Sprintf("/api/%s/%d", ep, o), 201, "tenant", "op:write", nil, nil))
			if a == 0 && o < 5 {
				candOps = append(candOps, makeOp(ep, opID, "POST", fmt.Sprintf("/api/%s/%d", ep, o), 201, "public", "", nil, nil))
			} else {
				candOps = append(candOps, makeOp(ep, opID, "POST", fmt.Sprintf("/api/%s/%d", ep, o), 201, "tenant", "op:write", nil, nil))
			}
		}
	}
	diff := contracts.DiffSnapshotSets(makeSnapSet(apps, baseOps), makeSnapSet(apps, candOps))
	cfg := BuiltinDefaultPolicy()
	b.ResetTimer()
	for b.Loop() {
		res := Evaluate(diff, cfg, "builtin")
		if res.Decision != DecisionBlock {
			b.Fatal("expected BLOCK")
		}
	}
}

func percentileStats(samples []time.Duration) (minV, p50, p95, maxV time.Duration) {
	cp := slices.Clone(samples)
	slices.Sort(cp)
	n := len(cp)
	if n == 0 {
		return 0, 0, 0, 0
	}
	p50Idx := max((50*n+99)/100, 1)
	p95Idx := max((95*n+99)/100, 1)
	return cp[0], cp[p50Idx-1], cp[p95Idx-1], cp[n-1]
}

// TestP0d2_StandaloneP95Evidence measures 100-iteration warm Nearest-Rank p95 for
// Policy Engine standalone and Diff + Policy standalone (§3.7).
func TestP0d2_StandaloneP95Evidence(t *testing.T) {
	app := makeApp("public-api", 48)
	base := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create", nil, nil),
	})
	cand := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil),
	})
	diff := contracts.DiffSnapshotSets(base, cand)
	cfg := BuiltinDefaultPolicy()

	const iters = 100
	for range 10 {
		_ = Evaluate(diff, cfg, "builtin")
	}

	policySamples := make([]time.Duration, iters)
	diffPolicySamples := make([]time.Duration, iters)
	for i := range iters {
		t0 := time.Now()
		res := Evaluate(diff, cfg, "builtin")
		policySamples[i] = time.Since(t0)
		if res.Decision != DecisionBlock {
			t.Fatal("expected BLOCK")
		}

		t1 := time.Now()
		d := contracts.DiffSnapshotSets(base, cand)
		res2 := Evaluate(d, cfg, "builtin")
		diffPolicySamples[i] = time.Since(t1)
		if res2.Decision != DecisionBlock {
			t.Fatal("expected BLOCK")
		}
	}

	pMin, p50, p95, pMax := percentileStats(policySamples)
	dMin, d50, d95, dMax := percentileStats(diffPolicySamples)
	t.Logf("PolicyEngine_Medium(N=%d,min=%v,p50=%v,p95=%v,max=%v) DiffPlusPolicy_Medium(N=%d,min=%v,p50=%v,p95=%v,max=%v)",
		iters, pMin, p50, p95, pMax, iters, dMin, d50, d95, dMax)
}
