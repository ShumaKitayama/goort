package contracts

import (
	"fmt"
	"path/filepath"
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func buildFixtureSet(b *testing.B, fixture string) SnapshotSet {
	b.Helper()
	dir := filepath.Join("..", "..", "testdata", fixture)
	res := agc.Analyze(dir, []string{"./..."}, nil)
	if res.LoadErr != nil {
		b.Fatal(res.LoadErr)
	}
	set, err := BuildSnapshotSet(res)
	if err != nil {
		b.Fatal(err)
	}
	return set
}

func makeSyntheticLargeSet(nApps, opsPerApp int) SnapshotSet {
	apps := make([]AppSnapshotEnvelope, 0, nApps)
	ops := make([]OperationSnapshotEnvelope, 0, nApps*opsPerApp)
	for a := range nApps {
		ep := fmt.Sprintf("app-%02d", a+1)
		apps = append(apps, makeTestApp(ep, 48))
		for o := range opsPerApp {
			opID := fmt.Sprintf("domain%03d.op", o+1)
			ops = append(ops, makeTestOp(ep, opID, "POST", fmt.Sprintf("/api/%s/%d", ep, o), 201, "tenant", "op:write", nil, nil))
		}
	}
	return makeSet(apps, ops)
}

func BenchmarkLoadSnapshotDir_Medium(b *testing.B) {
	set := buildFixtureSet(b, "mediumapp")
	dir := filepath.Join(b.TempDir(), "contracts")
	if _, err := WriteSnapshotDir(dir, set); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		if _, err := LoadSnapshotDir(dir); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkDiff_MediumNoChange(b *testing.B) {
	set := buildFixtureSet(b, "mediumapp")
	b.ResetTimer()
	for b.Loop() {
		d := DiffSnapshotSets(set, set)
		if d.HasChanges {
			b.Fatal("unexpected changes")
		}
	}
}

func BenchmarkDiff_Large300Routes(b *testing.B) {
	base := makeSyntheticLargeSet(3, 100)
	cand := makeSyntheticLargeSet(3, 100)
	cand.Operations[0] = makeTestOp("app-01", "domain001.op", "POST", "/api/app-01/0", 200, "public", "", nil, nil)
	cand.AggregateDigest = ComputeAggregateDigest(cand.Apps, cand.Operations)
	b.ResetTimer()
	for b.Loop() {
		d := DiffSnapshotSets(base, cand)
		if !d.HasChanges {
			b.Fatal("expected changes")
		}
	}
}
