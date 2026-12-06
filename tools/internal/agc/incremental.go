package agc

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrInFlightMutation is returned when target source files keep changing during analysis
// beyond MaxRetries (maps to RETRY_ENVIRONMENT).
var ErrInFlightMutation = errors.New("RETRY_ENVIRONMENT: input files modified in-flight during analysis")

// IncrementalOptions controls P0c-2/P0c-3 incremental analysis behavior.
type IncrementalOptions struct {
	NoCache       bool
	MaxRetries    int
	MaxCacheBytes int64
	Env           []string
}

func resolveMaxCacheBytes(opts IncrementalOptions) int64 {
	if opts.MaxCacheBytes > 0 {
		return opts.MaxCacheBytes
	}
	if raw := os.Getenv("GOORT_CACHE_MAX_BYTES"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			return v
		}
	}
	return DefaultMaxCacheBytes
}

// AnalyzeIncremental runs AGC with Merkle caching, No-Change Fast Path, and in-flight mutation detection.
func AnalyzeIncremental(dir string, patterns []string, buildFlags []string, opts IncrementalOptions) (AnalysisResult, ExecutionReport) {
	return AnalyzeIncrementalContext(context.Background(), dir, patterns, buildFlags, opts)
}

// AnalyzeIncrementalContext runs AnalyzeIncremental with cancellation propagation and cache capacity enforcement.
func AnalyzeIncrementalContext(ctx context.Context, dir string, patterns []string, buildFlags []string, opts IncrementalOptions) (AnalysisResult, ExecutionReport) {
	totalStart := time.Now()
	if len(patterns) == 0 {
		patterns = []string{"./..."}
	}
	if opts.MaxRetries <= 0 {
		opts.MaxRetries = 3
	}
	maxCacheBytes := resolveMaxCacheBytes(opts)

	var report ExecutionReport
	report.InvalidationReasons = make(map[string]string)

	if err := ctx.Err(); err != nil {
		report.Phases.TotalMs = msSince(totalStart)
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report
	}

	// Phase 1: BuildContext Resolve
	t0 := time.Now()
	bc, err := ResolveBuildContextWithEnv(dir, patterns, buildFlags, opts.Env)
	report.Phases.BuildContextResolveMs = msSince(t0)
	if err != nil {
		report.Phases.TotalMs = msSince(totalStart)
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report
	}

	cacheable, uncacheableReason := bc.Cacheable()
	if opts.NoCache || opts.Env != nil || !cacheable {
		if opts.NoCache {
			report.CacheMode = "nocache"
			report.InvalidationReasons["_mode"] = "nocache requested"
		} else if opts.Env != nil {
			report.CacheMode = "fallback-fresh"
			report.InvalidationReasons["_buildContext"] = "explicit subprocess environment"
		} else {
			report.CacheMode = "fallback-fresh"
			report.InvalidationReasons["_buildContext"] = uncacheableReason
		}
		report.LoaderName = "LimitedPackagesLoader"

		tLoad := time.Now()
		pkgs, err := LimitedPackagesLoader{}.LoadContextWithEnv(ctx, dir, bc.Patterns, bc.BuildFlags, opts.Env)
		report.Phases.LoadParseTypecheckMs = msSince(tLoad)
		if err != nil {
			report.Phases.TotalMs = msSince(totalStart)
			return AnalysisResult{LoadErr: err}, report
		}
		if err := ctx.Err(); err != nil {
			report.Phases.TotalMs = msSince(totalStart)
			return AnalysisResult{LoadErr: LoadError{Err: err}}, report
		}

		tExt := time.Now()
		summaries := make([]*PackageSummary, 0, len(pkgs))
		for _, p := range pkgs {
			s := ExtractPackageSummary(dir, p)
			summaries = append(summaries, &s)
			report.ReanalyzedPackages = append(report.ReanalyzedPackages, p.PkgPath)
		}
		report.PackagesTotal = len(pkgs)
		report.CacheMisses = len(pkgs)
		report.Phases.ExtractSummaryMs = msSince(tExt)

		tAgg := time.Now()
		res := AggregateSummaries(bc.Patterns, bc.BuildFlags, summaries)
		report.Phases.GraphAggregateMs = msSince(tAgg)
		report.Phases.TotalMs = msSince(totalStart)
		return res, report
	}

	report.CacheMode = "incremental"
	toolDigest := computeToolDigest()
	buildDigest := bc.Digest()
	manifestKey := computeManifestKey(toolDigest, buildDigest)

	for attempt := 0; attempt <= opts.MaxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			report.Phases.TotalMs = msSince(totalStart)
			return AnalysisResult{LoadErr: LoadError{Err: err}}, report
		}
		if attempt > 0 {
			report.Retries = attempt
		}
		res, rep, retryNeeded := runIncrementalAttempt(ctx, dir, bc, toolDigest, buildDigest, manifestKey, maxCacheBytes, report)
		if !retryNeeded {
			rep.Phases.TotalMs = msSince(totalStart)
			if sz, err := CacheSizeBytes(bc.WorkspaceRoot); err == nil {
				rep.CacheBytes = sz
			}
			return res, rep
		}
	}

	report.Phases.TotalMs = msSince(totalStart)
	return AnalysisResult{LoadErr: ErrInFlightMutation}, report
}

func runIncrementalAttempt(
	ctx context.Context,
	rawDir string,
	bc BuildContext,
	toolDigest, buildDigest, manifestKey string,
	maxCacheBytes int64,
	report ExecutionReport,
) (AnalysisResult, ExecutionReport, bool) {
	// Phase 2 & 3: Input Discovery + Cache Lookup against WorkspaceManifest
	tLookup := time.Now()
	manifest, hasManifest := readManifest(bc.WorkspaceRoot, manifestKey)

	if hasManifest {
		tDisc := time.Now()
		allMatch, changedPkgs, newFilesMap, err := checkManifestInputs(bc.WorkspaceRoot, manifest)
		report.Phases.InputDiscoveryMs += msSince(tDisc)

		if err == nil && allMatch {
			if cg, ok := readCachedGraph(bc.WorkspaceRoot, manifest.GraphKey); ok {
				// Verify build context didn't mutate mid-read.
				if bcAfter, bErr := ResolveBuildContext(bc.Dir, bc.Patterns, bc.BuildFlags); bErr == nil && bcAfter.Digest() == buildDigest {
					report.Phases.CacheLookupMs += msSince(tLookup)
					report.LoaderName = "NoChangeFastPath"
					report.FastPathHit = true
					report.PackagesTotal = len(manifest.Packages)
					report.PackagesReused = len(manifest.Packages)
					report.CacheHits = len(manifest.Packages)
					return cg.Result, report, false
				}
			}
			report.InvalidationReasons["_graph"] = "cached graph missing or corrupt"
		}

		// Partial incremental path: if manifest exists and no structural directory/file-addition mismatch
		// prevents targeted package loading, re-analyze only changed packages and affected dependents.
		if err == nil && len(changedPkgs) > 0 && len(changedPkgs) < len(manifest.Packages) {
			res, rep, retry, handled := tryTargetedIncremental(ctx, rawDir, bc, toolDigest, buildDigest, manifestKey, maxCacheBytes, manifest, changedPkgs, newFilesMap, report)
			if retry {
				return AnalysisResult{}, rep, true
			}
			if handled {
				return res, rep, false
			}
		}
	} else {
		report.InvalidationReasons["_manifest"] = "manifest miss"
	}
	report.Phases.CacheLookupMs += msSince(tLookup)

	// Full workspace load via LimitedPackagesLoader (cold cache, buildContext change, or structural change).
	report.LoaderName = "LimitedPackagesLoader"
	tLoad := time.Now()
	pkgs, err := LimitedPackagesLoader{}.LoadContext(ctx, rawDir, bc.Patterns, bc.BuildFlags)
	report.Phases.LoadParseTypecheckMs += msSince(tLoad)
	if err != nil {
		return AnalysisResult{LoadErr: err}, report, false
	}
	if err := ctx.Err(); err != nil {
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report, false
	}

	// Pre-extraction / post-load file fingerprinting for in-flight mutation check.
	tDisc := time.Now()
	pkgFiles := make(map[string][]FileFingerprint, len(pkgs))
	pkgSrcDigests := make(map[string]string, len(pkgs))
	for _, p := range pkgs {
		fps, fErr := fingerprintPackageFiles(bc.WorkspaceRoot, p.CompiledGoFiles, nil)
		if fErr != nil {
			// File vanished or changed mid-load -> retry
			return AnalysisResult{}, report, true
		}
		pkgFiles[p.PkgPath] = fps
		pkgSrcDigests[p.PkgPath] = computePackageSourceDigest(fps)
	}
	report.Phases.InputDiscoveryMs += msSince(tDisc)

	// Extract summaries in dependency order so depDigests are available.
	tExt := time.Now()
	pkgByPath := make(map[string]*LoadedPackage, len(pkgs))
	for _, p := range pkgs {
		pkgByPath[p.PkgPath] = p
	}
	summariesByPath := make(map[string]*PackageSummary, len(pkgs))
	for _, p := range pkgs {
		s := ExtractPackageSummary(rawDir, p)
		summariesByPath[p.PkgPath] = &s
	}
	report.Phases.ExtractSummaryMs += msSince(tExt)

	// Compute Merkle keys and check/write package cache entries.
	pkgKeys := make(map[string]string, len(pkgs))
	summaryDigests := make(map[string]string, len(pkgs))
	newManifestPkgs := make(map[string]ManifestPkgInfo, len(pkgs))

	for _, p := range pkgs {
		sum := summariesByPath[p.PkgPath]
		summaryDigests[p.PkgPath] = sum.SummaryDigest

		depDigests := make(map[string]string)
		for impPath := range p.Imports {
			if impSum, ok := summariesByPath[impPath]; ok {
				depDigests[impPath] = impSum.ExportDigest + ":" + impSum.SummaryDigest
			}
		}
		pKey := computePackageCacheKey(p.PkgPath, toolDigest, buildDigest, pkgSrcDigests[p.PkgPath], depDigests)
		pkgKeys[p.PkgPath] = pKey

		if _, hit := readCachedPackage(bc.WorkspaceRoot, pKey); hit {
			report.CacheHits++
		} else {
			report.CacheMisses++
			report.ReanalyzedPackages = append(report.ReanalyzedPackages, p.PkgPath)
			if _, ok := report.InvalidationReasons[p.PkgPath]; !ok {
				report.InvalidationReasons[p.PkgPath] = "package cache miss"
			}
		}

		var pkgDir string
		if len(p.CompiledGoFiles) > 0 {
			pkgDir = filepath.Dir(p.CompiledGoFiles[0])
		}
		newManifestPkgs[p.PkgPath] = ManifestPkgInfo{
			PkgPath:             p.PkgPath,
			PkgDir:              pkgDir,
			Files:               pkgFiles[p.PkgPath],
			PackageSourceDigest: pkgSrcDigests[p.PkgPath],
			Imports:             slices.Clone(sum.Imports),
			PackageCacheKey:     pKey,
			ExportDigest:        sum.ExportDigest,
			SummaryDigest:       sum.SummaryDigest,
		}
	}

	tAgg := time.Now()
	summaryList := make([]*PackageSummary, 0, len(pkgs))
	for _, p := range pkgs {
		summaryList = append(summaryList, summariesByPath[p.PkgPath])
	}
	res := AggregateSummaries(bc.Patterns, bc.BuildFlags, summaryList)
	report.Phases.GraphAggregateMs += msSince(tAgg)

	// In-flight mutation check BEFORE writing cache!
	if err := ctx.Err(); err != nil {
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report, false
	}
	if filesMutatedInFlight(bc.WorkspaceRoot, pkgFiles, bc, buildDigest) {
		return AnalysisResult{}, report, true
	}

	report.PackagesTotal = len(pkgs)
	report.PackagesReused = report.CacheHits

	// Phase 8: Atomic cache writes (suppressed if cache exceeds capacity cap)
	if st, stErr := CacheStatus(bc.WorkspaceRoot, maxCacheBytes); stErr == nil && st.OverLimit {
		report.CacheWriteSuppressed = true
		report.CacheWarning = fmt.Sprintf("AGC cache size (%d bytes) reached limit (%d bytes); skipping cache writes. Run 'goort cache clear' to reclaim space.", st.SizeBytes, st.MaxBytes)
		return res, report, false
	}

	tWrite := time.Now()
	graphKey := computeGraphCacheKey(toolDigest, buildDigest, summaryDigests)
	for _, p := range pkgs {
		pKey := pkgKeys[p.PkgPath]
		if _, hit := readCachedPackage(bc.WorkspaceRoot, pKey); !hit {
			depDigests := make(map[string]string)
			for impPath := range p.Imports {
				if impSum, ok := summariesByPath[impPath]; ok {
					depDigests[impPath] = impSum.ExportDigest + ":" + impSum.SummaryDigest
				}
			}
			_ = writeCachedPackage(bc.WorkspaceRoot, CachedPackageEntry{
				Key:                 pKey,
				PkgPath:             p.PkgPath,
				PackageSourceDigest: pkgSrcDigests[p.PkgPath],
				DepDigests:          depDigests,
				Summary:             *summariesByPath[p.PkgPath],
			})
		}
	}
	_ = writeCachedGraph(bc.WorkspaceRoot, CachedGraphEntry{
		Key:    graphKey,
		Result: res,
	})
	pkgTreeDigest, _ := computeWorkspacePackageTreeDigest(bc.WorkspaceRoot)
	_ = writeManifest(bc.WorkspaceRoot, WorkspaceManifest{
		Key:                manifestKey,
		BuildContextDigest: buildDigest,
		ToolDigest:         toolDigest,
		PackageTreeDigest:  pkgTreeDigest,
		Packages:           newManifestPkgs,
		GraphKey:           graphKey,
	})
	report.Phases.CacheWriteMs += msSince(tWrite)

	return res, report, false
}

func computeWorkspacePackageTreeDigest(rootDir string) (string, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	dirFiles := make(map[string][]string)
	var nestedGoMods []string
	err = filepath.WalkDir(absRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := d.Name()
		if d.IsDir() {
			if path != absRoot {
				if strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
					return fs.SkipDir
				}
				// Respect nested Go module boundaries (matching `go list ./...`), including inside node_modules.
				if _, modErr := os.Lstat(filepath.Join(path, "go.mod")); modErr == nil {
					if relMod, relErr := filepath.Rel(absRoot, filepath.Join(path, "go.mod")); relErr == nil {
						nestedGoMods = append(nestedGoMods, filepath.ToSlash(relMod))
					}
					return fs.SkipDir
				}
			}
			return nil
		}
		if strings.HasSuffix(name, ".go") {
			relDir, relErr := filepath.Rel(absRoot, filepath.Dir(path))
			if relErr != nil {
				return relErr
			}
			slashDir := filepath.ToSlash(relDir)
			dirFiles[slashDir] = append(dirFiles[slashDir], name)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	dirs := make([]string, 0, len(dirFiles))
	for d := range dirFiles {
		dirs = append(dirs, d)
	}
	slices.Sort(dirs)
	slices.Sort(nestedGoMods)

	h := sha256.New()
	writeLenStr(h, "goort.agc.pkgtree/v2")
	for _, d := range dirs {
		writeLenStr(h, d)
		files := dirFiles[d]
		slices.Sort(files)
		for _, f := range files {
			writeLenStr(h, f)
		}
	}
	for _, m := range nestedGoMods {
		writeLenStr(h, "mod:"+m)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func checkManifestInputs(workspaceRoot string, manifest WorkspaceManifest) (bool, []string, map[string][]FileFingerprint, error) {
	curTree, tErr := computeWorkspacePackageTreeDigest(workspaceRoot)
	if tErr != nil || manifest.PackageTreeDigest == "" || curTree != manifest.PackageTreeDigest {
		return false, nil, nil, fmt.Errorf("workspace package tree changed")
	}

	allMatch := true
	var changed []string
	newFiles := make(map[string][]FileFingerprint, len(manifest.Packages))

	for pkgPath, info := range manifest.Packages {
		if info.PkgDir == "" {
			return false, nil, nil, fmt.Errorf("missing pkgDir for %s", pkgPath)
		}
		entries, err := os.ReadDir(info.PkgDir)
		if err != nil {
			return false, nil, nil, err
		}
		var absGoFiles []string
		for _, e := range entries {
			if e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasSuffix(name, ".go") && !strings.HasSuffix(name, "_test.go") {
				absGoFiles = append(absGoFiles, filepath.Join(info.PkgDir, name))
			}
		}
		// If file count changed, re-fingerprint; if a file was added/removed, package changed.
		fps, err := fingerprintPackageFiles(workspaceRoot, absGoFiles, info.Files)
		if err != nil {
			return false, nil, nil, err
		}
		newFiles[pkgPath] = fps
		srcDigest := computePackageSourceDigest(fps)
		if srcDigest != info.PackageSourceDigest {
			allMatch = false
			changed = append(changed, pkgPath)
		}
	}
	slices.Sort(changed)
	return allMatch, changed, newFiles, nil
}

func tryTargetedIncremental(
	ctx context.Context,
	rawDir string,
	bc BuildContext,
	toolDigest, buildDigest, manifestKey string,
	maxCacheBytes int64,
	manifest WorkspaceManifest,
	changedPkgs []string,
	newFilesMap map[string][]FileFingerprint,
	report ExecutionReport,
) (AnalysisResult, ExecutionReport, bool, bool) {
	// Load all existing summaries from package cache first.
	summariesByPath := make(map[string]*PackageSummary, len(manifest.Packages))
	for pkgPath, info := range manifest.Packages {
		entry, ok := readCachedPackage(bc.WorkspaceRoot, info.PackageCacheKey)
		if !ok {
			report.InvalidationReasons[pkgPath] = "cached package summary missing/corrupt"
			return AnalysisResult{}, report, false, false
		}
		s := entry.Summary
		summariesByPath[pkgPath] = &s
	}

	// Build reverse dependency map for workspace packages.
	revDeps := make(map[string][]string)
	for pkgPath, info := range manifest.Packages {
		for _, imp := range info.Imports {
			if _, isWS := manifest.Packages[imp]; isWS {
				revDeps[imp] = append(revDeps[imp], pkgPath)
			}
		}
	}

	report.LoaderName = "LimitedPackagesLoader(Targeted)"
	pkgFiles := make(map[string][]FileFingerprint)
	for _, p := range changedPkgs {
		pkgFiles[p] = newFilesMap[p]
		report.InvalidationReasons[p] = "source file modified"
	}

	// Re-analyze changed packages first.
	tLoad := time.Now()
	loadedChanged, err := LimitedPackagesLoader{}.LoadContext(ctx, rawDir, changedPkgs, bc.BuildFlags)
	report.Phases.LoadParseTypecheckMs += msSince(tLoad)
	if err != nil {
		return AnalysisResult{LoadErr: err}, report, false, true
	}
	if err := ctx.Err(); err != nil {
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report, false, true
	}

	tExt := time.Now()
	exportsChanged := make(map[string]bool)
	for _, lp := range loadedChanged {
		if _, known := manifest.Packages[lp.PkgPath]; !known {
			// New package discovered; fall back to full load.
			return AnalysisResult{}, report, false, false
		}
		for imp := range lp.Imports {
			if _, known := manifest.Packages[imp]; !known && !isStdOrExternal(imp, manifest) {
				// Possibly a new workspace package import; fall back to full load to be safe.
				return AnalysisResult{}, report, false, false
			}
		}
		oldSum := summariesByPath[lp.PkgPath]
		newSum := ExtractPackageSummary(rawDir, lp)
		summariesByPath[lp.PkgPath] = &newSum
		report.ReanalyzedPackages = append(report.ReanalyzedPackages, lp.PkgPath)
		report.CacheMisses++

		if newSum.ExportDigest != oldSum.ExportDigest || newSum.SummaryDigest != oldSum.SummaryDigest {
			exportsChanged[lp.PkgPath] = true
		}
	}
	report.Phases.ExtractSummaryMs += msSince(tExt)

	// Find dependents that need re-analysis because an imported package's ExportDigest or SummaryDigest changed.
	var dirtyDependents []string
	visited := make(map[string]bool)
	for _, cp := range changedPkgs {
		visited[cp] = true
	}
	queue := make([]string, 0)
	for cp := range exportsChanged {
		for _, dep := range revDeps[cp] {
			if !visited[dep] {
				visited[dep] = true
				queue = append(queue, dep)
				report.InvalidationReasons[dep] = "dependency export/summary changed: " + cp
			}
		}
	}
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		dirtyDependents = append(dirtyDependents, cur)
		for _, dep := range revDeps[cur] {
			if !visited[dep] {
				visited[dep] = true
				queue = append(queue, dep)
				report.InvalidationReasons[dep] = "transitive dependency changed: " + cur
			}
		}
	}

	if len(dirtyDependents) > 0 {
		slices.Sort(dirtyDependents)
		tLoad2 := time.Now()
		loadedDeps, err := LimitedPackagesLoader{}.LoadContext(ctx, rawDir, dirtyDependents, bc.BuildFlags)
		report.Phases.LoadParseTypecheckMs += msSince(tLoad2)
		if err != nil {
			return AnalysisResult{LoadErr: err}, report, false, true
		}
		if err := ctx.Err(); err != nil {
			return AnalysisResult{LoadErr: LoadError{Err: err}}, report, false, true
		}
		tExt2 := time.Now()
		for _, lp := range loadedDeps {
			pkgFiles[lp.PkgPath] = newFilesMap[lp.PkgPath]
			newSum := ExtractPackageSummary(rawDir, lp)
			summariesByPath[lp.PkgPath] = &newSum
			report.ReanalyzedPackages = append(report.ReanalyzedPackages, lp.PkgPath)
			report.CacheMisses++
		}
		report.Phases.ExtractSummaryMs += msSince(tExt2)
	}

	report.PackagesTotal = len(manifest.Packages)
	report.CacheHits = len(manifest.Packages) - report.CacheMisses
	report.PackagesReused = report.CacheHits

	// In-flight mutation check BEFORE updating cache.
	if err := ctx.Err(); err != nil {
		return AnalysisResult{LoadErr: LoadError{Err: err}}, report, false, true
	}
	if filesMutatedInFlight(bc.WorkspaceRoot, pkgFiles, bc, buildDigest) {
		return AnalysisResult{}, report, true, true
	}

	// Aggregate all summaries.
	tAgg := time.Now()
	allSummaries := make([]*PackageSummary, 0, len(summariesByPath))
	summaryDigests := make(map[string]string, len(summariesByPath))
	for pkgPath, sum := range summariesByPath {
		allSummaries = append(allSummaries, sum)
		summaryDigests[pkgPath] = sum.SummaryDigest
	}
	res := AggregateSummaries(bc.Patterns, bc.BuildFlags, allSummaries)
	report.Phases.GraphAggregateMs += msSince(tAgg)

	// Suppress cache writes if over capacity cap.
	if st, stErr := CacheStatus(bc.WorkspaceRoot, maxCacheBytes); stErr == nil && st.OverLimit {
		report.CacheWriteSuppressed = true
		report.CacheWarning = fmt.Sprintf("AGC cache size (%d bytes) reached limit (%d bytes); skipping cache writes. Run 'goort cache clear' to reclaim space.", st.SizeBytes, st.MaxBytes)
		return res, report, false, true
	}

	// Update manifest & cache entries.
	tWrite := time.Now()
	newManifestPkgs := make(map[string]ManifestPkgInfo, len(manifest.Packages))
	for pkgPath, oldInfo := range manifest.Packages {
		sum := summariesByPath[pkgPath]
		fps := newFilesMap[pkgPath]
		srcDigest := computePackageSourceDigest(fps)
		depDigests := make(map[string]string)
		for _, imp := range sum.Imports {
			if impSum, ok := summariesByPath[imp]; ok {
				depDigests[imp] = impSum.ExportDigest + ":" + impSum.SummaryDigest
			}
		}
		pKey := computePackageCacheKey(pkgPath, toolDigest, buildDigest, srcDigest, depDigests)
		if pKey != oldInfo.PackageCacheKey {
			_ = writeCachedPackage(bc.WorkspaceRoot, CachedPackageEntry{
				Key:                 pKey,
				PkgPath:             pkgPath,
				PackageSourceDigest: srcDigest,
				DepDigests:          depDigests,
				Summary:             *sum,
			})
		}
		newManifestPkgs[pkgPath] = ManifestPkgInfo{
			PkgPath:             pkgPath,
			PkgDir:              oldInfo.PkgDir,
			Files:               fps,
			PackageSourceDigest: srcDigest,
			Imports:             slices.Clone(sum.Imports),
			PackageCacheKey:     pKey,
			ExportDigest:        sum.ExportDigest,
			SummaryDigest:       sum.SummaryDigest,
		}
	}
	graphKey := computeGraphCacheKey(toolDigest, buildDigest, summaryDigests)
	_ = writeCachedGraph(bc.WorkspaceRoot, CachedGraphEntry{
		Key:    graphKey,
		Result: res,
	})
	pkgTreeDigest, _ := computeWorkspacePackageTreeDigest(bc.WorkspaceRoot)
	_ = writeManifest(bc.WorkspaceRoot, WorkspaceManifest{
		Key:                manifestKey,
		BuildContextDigest: buildDigest,
		ToolDigest:         toolDigest,
		PackageTreeDigest:  pkgTreeDigest,
		Packages:           newManifestPkgs,
		GraphKey:           graphKey,
	})
	report.Phases.CacheWriteMs += msSince(tWrite)

	return res, report, false, true
}

func isStdOrExternal(imp string, manifest WorkspaceManifest) bool {
	// If it has no dot in first path segment, it's stdlib.
	first, _, _ := strings.Cut(imp, "/")
	if !strings.Contains(first, ".") {
		return true
	}
	// Known external goort framework packages.
	if imp == goortPkgPath || strings.HasPrefix(imp, goortPkgPath+"/") && !strings.Contains(imp, "/testdata/") {
		return true
	}
	_ = manifest
	return false
}

func filesMutatedInFlight(workspaceRoot string, pkgFiles map[string][]FileFingerprint, bc BuildContext, buildDigest string) bool {
	if bcAfter, err := ResolveBuildContext(bc.Dir, bc.Patterns, bc.BuildFlags); err != nil || bcAfter.Digest() != buildDigest {
		return true
	}
	for _, fps := range pkgFiles {
		for _, fp := range fps {
			absPath := fp.RelPath
			if !filepath.IsAbs(absPath) {
				absPath = filepath.Join(workspaceRoot, fp.RelPath)
			}
			curHash, err := hashFileSHA256(absPath)
			if err != nil || curHash != fp.SHA256 {
				return true
			}
		}
	}
	return false
}
