package main

import (
	"cmp"
	"encoding/json/v2"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

type ScenarioResult struct {
	Scenario     string           `json:"scenario"`
	Iterations   int              `json:"iterations"`
	P50Ms        float64          `json:"p50_ms"`
	P95Ms        float64          `json:"p95_ms"`
	MinMs        float64          `json:"min_ms"`
	MaxMs        float64          `json:"max_ms"`
	BOp          uint64           `json:"b_op"`
	AllocsOp     uint64           `json:"allocs_op"`
	PeakRSSBytes int64            `json:"peak_rss_bytes"`
	CacheBytes   int64            `json:"cache_bytes"`
	PhasesAvg    agc.PhaseTimings `json:"phases_avg"`
}

func main() {
	dir := flag.String("dir", "testdata/mediumapp", "fixture directory")
	scenario := flag.String("scenario", "all", "scenario: cold|warm-fresh|no-change|single-pkg|shared-dto|build-ctx|cached-graph|all")
	iters := flag.Int("iters", 100, "iterations for warm scenarios")
	coldIters := flag.Int("cold-iters", 5, "iterations for cold/fresh scenarios")
	repoRoot := flag.String("repo-root", "..", "path to goort repo root for isolated go.mod replace")
	jsonOut := flag.Bool("json", false, "output JSON")
	flag.Parse()

	absDir, err := filepath.Abs(*dir)
	if err != nil {
		fatal(err)
	}
	absRepo, err := filepath.Abs(*repoRoot)
	if err != nil {
		fatal(err)
	}

	var scenarios []string
	if *scenario == "all" {
		scenarios = []string{"cold", "warm-fresh", "no-change", "single-pkg", "shared-dto", "build-ctx", "cached-graph"}
	} else {
		scenarios = []string{*scenario}
	}

	var results []ScenarioResult
	for _, sc := range scenarios {
		n := *iters
		if sc == "cold" || sc == "warm-fresh" || sc == "build-ctx" {
			n = min(*iters, *coldIters)
			if *iters == 100 && (sc == "build-ctx") {
				n = min(20, *iters)
			}
		}
		res, err := runScenario(absDir, absRepo, sc, n)
		if err != nil {
			fatal(err)
		}
		results = append(results, res)
	}

	if *jsonOut {
		b, err := json.Marshal(results)
		if err != nil {
			fatal(err)
		}
		fmt.Println(string(b))
		return
	}
	for _, r := range results {
		fmt.Printf("%-14s iters=%3d p50=%7.2fms p95=%7.2fms min=%7.2fms max=%7.2fms B/op=%10d allocs/op=%8d cache=%dB\n",
			r.Scenario, r.Iterations, r.P50Ms, r.P95Ms, r.MinMs, r.MaxMs, r.BOp, r.AllocsOp, r.CacheBytes)
	}
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "agcbench: %v\n", err)
	os.Exit(1)
}

func prepareIsolatedWorkspace(srcDir, repoRoot string) (string, string, error) {
	tmp, err := os.MkdirTemp("", "agcbench-*")
	if err != nil {
		return "", "", err
	}
	oldMod := "github.com/ShumaKitayama/goort/tools/" + filepath.ToSlash(filepath.Join("testdata", filepath.Base(srcDir)))
	newMod := "example.com/agcbenchfixture"

	err = filepath.WalkDir(srcDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(srcDir, path)
		if err != nil {
			return err
		}
		target := filepath.Join(tmp, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.HasSuffix(path, ".go") {
			data = []byte(strings.ReplaceAll(string(data), oldMod, newMod))
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		_ = os.RemoveAll(tmp)
		return "", "", err
	}
	goMod := fmt.Sprintf("module %s\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => %s\n", newMod, repoRoot)
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte(goMod), 0o644); err != nil {
		_ = os.RemoveAll(tmp)
		return "", "", err
	}
	return tmp, newMod, nil
}

func runScenario(srcDir, repoRoot, sc string, iters int) (ScenarioResult, error) {
	ws, _, err := prepareIsolatedWorkspace(srcDir, repoRoot)
	if err != nil {
		return ScenarioResult{}, err
	}
	defer func() { _ = os.RemoveAll(ws) }()

	// Pre-warm for warm scenarios
	if sc != "cold" {
		res, _ := agc.AnalyzeIncremental(ws, []string{"./..."}, nil, agc.IncrementalOptions{})
		if res.LoadErr != nil {
			return ScenarioResult{}, res.LoadErr
		}
	}

	// Find target files for single-pkg and shared-dto
	singleFile := filepath.Join(ws, "pkg", "orders", "routes.go")
	if _, err := os.Stat(singleFile); os.IsNotExist(err) {
		singleFile = filepath.Join(ws, "pkg", "domain01", "routes.go")
	}
	singleOrig, _ := os.ReadFile(singleFile)

	dtoFile := filepath.Join(ws, "shared", "dto", "dto.go")
	dtoOrig, _ := os.ReadFile(dtoFile)

	durationsMs := make([]float64, 0, iters)
	var totalBytes, totalAllocs uint64
	var phaseSum agc.PhaseTimings
	var lastCacheBytes int64

	for i := range iters {
		var buildFlags []string
		var opts agc.IncrementalOptions

		switch sc {
		case "cold":
			_ = agc.ClearCache(ws)
		case "warm-fresh":
			opts.NoCache = true
		case "no-change", "cached-graph":
			// No edits; manifest + cached graph hit
		case "single-pkg":
			// Toggle a route Summary/comment or ID slightly to force real single-package re-analysis
			var mutated string
			if i%2 == 0 {
				mutated = string(singleOrig) + fmt.Sprintf("\nconst benchMarker = %d\n", i)
			} else {
				mutated = string(singleOrig) + fmt.Sprintf("\nconst benchMarker = %d\n", i+100000)
			}
			if err := os.WriteFile(singleFile, []byte(mutated), 0o644); err != nil {
				return ScenarioResult{}, err
			}
		case "shared-dto":
			// Toggle an exported struct field in shared/dto to force dependent invalidation
			mutated := string(dtoOrig) + fmt.Sprintf("\ntype BenchDTO%d struct { V int `json:\"v\"` }\n", i)
			if err := os.WriteFile(dtoFile, []byte(mutated), 0o644); err != nil {
				return ScenarioResult{}, err
			}
		case "build-ctx":
			buildFlags = []string{fmt.Sprintf("-tags=bench_%d", i)}
		default:
			return ScenarioResult{}, fmt.Errorf("unknown scenario %q", sc)
		}

		var mBefore, mAfter runtime.MemStats
		runtime.ReadMemStats(&mBefore)
		t0 := time.Now()

		var res agc.AnalysisResult
		var rep agc.ExecutionReport
		if sc == "warm-fresh" {
			res = agc.Analyze(ws, []string{"./..."}, buildFlags)
			rep.Phases.TotalMs = float64(time.Since(t0).Nanoseconds()) / 1e6
		} else {
			res, rep = agc.AnalyzeIncremental(ws, []string{"./..."}, buildFlags, opts)
		}

		elapsedMs := float64(time.Since(t0).Nanoseconds()) / 1e6
		runtime.ReadMemStats(&mAfter)

		if res.LoadErr != nil {
			return ScenarioResult{}, fmt.Errorf("scenario %s iter %d: %w", sc, i, res.LoadErr)
		}

		durationsMs = append(durationsMs, elapsedMs)
		totalBytes += mAfter.TotalAlloc - mBefore.TotalAlloc
		totalAllocs += mAfter.Mallocs - mBefore.Mallocs
		phaseSum.BuildContextResolveMs += rep.Phases.BuildContextResolveMs
		phaseSum.InputDiscoveryMs += rep.Phases.InputDiscoveryMs
		phaseSum.CacheLookupMs += rep.Phases.CacheLookupMs
		phaseSum.LoadParseTypecheckMs += rep.Phases.LoadParseTypecheckMs
		phaseSum.ExtractSummaryMs += rep.Phases.ExtractSummaryMs
		phaseSum.RuleEvalMs += rep.Phases.RuleEvalMs
		phaseSum.GraphAggregateMs += rep.Phases.GraphAggregateMs
		phaseSum.CacheWriteMs += rep.Phases.CacheWriteMs
		phaseSum.TotalMs += rep.Phases.TotalMs
		lastCacheBytes = rep.CacheBytes
	}

	slices.SortFunc(durationsMs, cmp.Compare[float64])
	p50 := percentile(durationsMs, 0.50)
	p95 := percentile(durationsMs, 0.95)
	n := float64(iters)

	var ru syscall.Rusage
	_ = syscall.Getrusage(syscall.RUSAGE_SELF, &ru)

	return ScenarioResult{
		Scenario:     sc,
		Iterations:   iters,
		P50Ms:        p50,
		P95Ms:        p95,
		MinMs:        durationsMs[0],
		MaxMs:        durationsMs[len(durationsMs)-1],
		BOp:          totalBytes / uint64(iters),
		AllocsOp:     totalAllocs / uint64(iters),
		PeakRSSBytes: ru.Maxrss,
		CacheBytes:   lastCacheBytes,
		PhasesAvg: agc.PhaseTimings{
			BuildContextResolveMs: phaseSum.BuildContextResolveMs / n,
			InputDiscoveryMs:      phaseSum.InputDiscoveryMs / n,
			CacheLookupMs:         phaseSum.CacheLookupMs / n,
			LoadParseTypecheckMs:  phaseSum.LoadParseTypecheckMs / n,
			ExtractSummaryMs:      phaseSum.ExtractSummaryMs / n,
			RuleEvalMs:            phaseSum.RuleEvalMs / n,
			GraphAggregateMs:      phaseSum.GraphAggregateMs / n,
			CacheWriteMs:          phaseSum.CacheWriteMs / n,
			TotalMs:               phaseSum.TotalMs / n,
		},
	}, nil
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	return sorted[idx]
}
