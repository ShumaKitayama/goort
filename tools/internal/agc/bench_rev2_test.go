package agc_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func rev2PercentileStats(samples []time.Duration) (minV, p50, p95, maxV time.Duration) {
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

// TestRev2_IncrementalPackageDiscoveryP95 measures warm Nearest-Rank p95 across
// NoChangeFastPath (N=100), single-file change, new package added, and package deleted (§14).
func TestRev2_IncrementalPackageDiscoveryP95(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping benchmark in short mode")
	}

	// 1. NoChangeFastPath (N=100 warm)
	wsNoChange := copySmallFixtureA16(t)
	_, _ = agc.AnalyzeIncremental(wsNoChange, []string{"./..."}, nil, agc.IncrementalOptions{})
	const fastIters = 100
	fastSamples := make([]time.Duration, fastIters)
	for i := range fastIters {
		t0 := time.Now()
		res, rep := agc.AnalyzeIncremental(wsNoChange, []string{"./..."}, nil, agc.IncrementalOptions{})
		fastSamples[i] = time.Since(t0)
		if res.LoadErr != nil || !rep.FastPathHit {
			t.Fatalf("expected FastPathHit, got err=%v rep=%+v", res.LoadErr, rep)
		}
	}
	fMin, fP50, fP95, fMax := rev2PercentileStats(fastSamples)

	// 2. Single-file change, new package added, package deleted (N=20 warm cycles)
	const mutIters = 20
	singleSamples := make([]time.Duration, mutIters)
	addPkgSamples := make([]time.Duration, mutIters)
	delPkgSamples := make([]time.Duration, mutIters)

	wsMut := copySmallFixtureA16(t)
	_, _ = agc.AnalyzeIncremental(wsMut, []string{"./..."}, nil, agc.IncrementalOptions{})
	extraFile := filepath.Join(wsMut, "helper.go")
	subDir := filepath.Join(wsMut, "subhealth")

	for i := range mutIters {
		// Single-file change
		_ = os.WriteFile(extraFile, []byte(fmt.Sprintf("package smallapp\nvar rev2Marker = %d\n", i)), 0o644)
		t0 := time.Now()
		resS, _ := agc.AnalyzeIncremental(wsMut, []string{"./..."}, nil, agc.IncrementalOptions{})
		singleSamples[i] = time.Since(t0)
		if resS.LoadErr != nil {
			t.Fatal(resS.LoadErr)
		}

		// New package added
		_ = os.MkdirAll(subDir, 0o755)
		_ = os.WriteFile(filepath.Join(subDir, "sub.go"), []byte("package subhealth\nvar Sub = 1\n"), 0o644)
		t1 := time.Now()
		resA, _ := agc.AnalyzeIncremental(wsMut, []string{"./..."}, nil, agc.IncrementalOptions{})
		addPkgSamples[i] = time.Since(t1)
		if resA.LoadErr != nil {
			t.Fatal(resA.LoadErr)
		}

		// Package deleted
		_ = os.RemoveAll(subDir)
		t2 := time.Now()
		resD, _ := agc.AnalyzeIncremental(wsMut, []string{"./..."}, nil, agc.IncrementalOptions{})
		delPkgSamples[i] = time.Since(t2)
		if resD.LoadErr != nil {
			t.Fatal(resD.LoadErr)
		}
	}

	sMin, sP50, sP95, sMax := rev2PercentileStats(singleSamples)
	aMin, aP50, aP95, aMax := rev2PercentileStats(addPkgSamples)
	dMin, dP50, dP95, dMax := rev2PercentileStats(delPkgSamples)

	t.Logf("NoChangeFastPath(N=%d,min=%v,p50=%v,p95=%v,max=%v)", fastIters, fMin, fP50, fP95, fMax)
	t.Logf("SingleFileChange(N=%d,min=%v,p50=%v,p95=%v,max=%v)", mutIters, sMin, sP50, sP95, sMax)
	t.Logf("NewPackageAdded(N=%d,min=%v,p50=%v,p95=%v,max=%v)", mutIters, aMin, aP50, aP95, aMax)
	t.Logf("PackageDeleted(N=%d,min=%v,p50=%v,p95=%v,max=%v)", mutIters, dMin, dP50, dP95, dMax)
}
