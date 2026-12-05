package policy

import (
	"fmt"
	"testing"

	"github.com/goort-dev/goort/tools/internal/contracts"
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
