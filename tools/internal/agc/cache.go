package agc

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	CacheSchemaVersion   = "goort.agc.cache/v1"
	agcToolVersion       = "goort-agc/v0.1-p0c3"
	DefaultMaxCacheBytes = int64(256 * 1024 * 1024) // 256 MiB provisional cap
)

// CacheInfo describes the current GOort AGC cache usage and capacity status.
type CacheInfo struct {
	Path      string `json:"path"`
	Exists    bool   `json:"exists"`
	SizeBytes int64  `json:"sizeBytes"`
	FileCount int    `json:"fileCount"`
	MaxBytes  int64  `json:"maxBytes"`
	OverLimit bool   `json:"overLimit"`
}

// FileFingerprint records stat metadata and content hash for fast-path input discovery.
type FileFingerprint struct {
	RelPath         string `json:"relPath"`
	Size            int64  `json:"size"`
	ModTimeUnixNano int64  `json:"modTimeUnixNano"`
	SHA256          string `json:"sha256"`
}

// ManifestPkgInfo stores the input file fingerprints and resolved cache key for one package.
type ManifestPkgInfo struct {
	PkgPath             string            `json:"pkgPath"`
	PkgDir              string            `json:"pkgDir"`
	Files               []FileFingerprint `json:"files"`
	PackageSourceDigest string            `json:"packageSourceDigest"`
	Imports             []string          `json:"imports,omitempty"`
	PackageCacheKey     string            `json:"packageCacheKey"`
	ExportDigest        string            `json:"exportDigest"`
	SummaryDigest       string            `json:"summaryDigest"`
}

// WorkspaceManifest enables the No-Change Fast Path without invoking `go list` or `go/packages`.
type WorkspaceManifest struct {
	CacheSchemaVersion string                     `json:"cacheSchemaVersion"`
	Key                string                     `json:"key"`
	BuildContextDigest string                     `json:"buildContextDigest"`
	ToolDigest         string                     `json:"toolDigest"`
	PackageTreeDigest  string                     `json:"packageTreeDigest"`
	Packages           map[string]ManifestPkgInfo `json:"packages"`
	GraphKey           string                     `json:"graphKey"`
	EntryDigest        string                     `json:"entryDigest"`
}

// CachedPackageEntry stores a single PackageSummary in `.goort/cache/v1/packages/`.
type CachedPackageEntry struct {
	CacheSchemaVersion  string            `json:"cacheSchemaVersion"`
	Key                 string            `json:"key"`
	PkgPath             string            `json:"pkgPath"`
	PackageSourceDigest string            `json:"packageSourceDigest"`
	DepDigests          map[string]string `json:"depDigests,omitempty"`
	Summary             PackageSummary    `json:"summary"`
	EntryDigest         string            `json:"entryDigest"`
}

// CachedGraphEntry stores a finalized AnalysisResult in `.goort/cache/v1/graphs/`.
type CachedGraphEntry struct {
	CacheSchemaVersion string         `json:"cacheSchemaVersion"`
	Key                string         `json:"key"`
	Result             AnalysisResult `json:"result"`
	EntryDigest        string         `json:"entryDigest"`
}

func cacheBaseDir(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, ".goort", "cache", "v1")
}

func validateCachePathSafety(workspaceRoot string) (string, string, error) {
	if strings.TrimSpace(workspaceRoot) == "" {
		return "", "", errors.New("workspace root is empty")
	}
	if !filepath.IsAbs(workspaceRoot) {
		return "", "", fmt.Errorf("workspace root must be an absolute path: %q", workspaceRoot)
	}
	cleanRoot := filepath.Clean(workspaceRoot)
	if cleanRoot == string(filepath.Separator) {
		return "", "", errors.New("refusing to operate cache on filesystem root")
	}

	// Ensure .goort, .goort/cache, and .goort/cache/v1 are not symlinks.
	goortDir := filepath.Join(cleanRoot, ".goort")
	cacheDir := filepath.Join(goortDir, "cache")
	v1Dir := filepath.Join(cacheDir, "v1")
	for _, p := range []string{goortDir, cacheDir, v1Dir} {
		info, err := os.Lstat(p)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return "", "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("refusing cache operation on symlinked path: %s", p)
		}
		if !info.IsDir() {
			return "", "", fmt.Errorf("cache path is not a directory: %s", p)
		}
	}
	rel, err := filepath.Rel(cleanRoot, v1Dir)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", "", fmt.Errorf("cache path escapes workspace root: %s", v1Dir)
	}
	return cleanRoot, v1Dir, nil
}

// ClearCache safely removes GOort-managed AGC cache files under workspaceRoot.
func ClearCache(workspaceRoot string) error {
	_, base, err := validateCachePathSafety(workspaceRoot)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(base); os.IsNotExist(err) {
		return nil
	}
	// Walk entries without following symlinks; remove symlinks directly if any exist inside cache.
	return os.RemoveAll(base)
}

// CacheStatus returns cache size, file count, and capacity limit status under workspaceRoot.
func CacheStatus(workspaceRoot string, maxBytes int64) (CacheInfo, error) {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxCacheBytes
	}
	_, base, err := validateCachePathSafety(workspaceRoot)
	if err != nil {
		return CacheInfo{}, err
	}
	res := CacheInfo{
		Path:     base,
		MaxBytes: maxBytes,
	}
	info, err := os.Lstat(base)
	if err != nil {
		if os.IsNotExist(err) {
			return res, nil
		}
		return res, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return res, fmt.Errorf("cache path is a symlink: %s", base)
	}
	res.Exists = true
	err = filepath.WalkDir(base, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			// Do not follow symlinks inside cache.
			return nil
		}
		if !d.IsDir() {
			fi, err := d.Info()
			if err == nil {
				res.SizeBytes += fi.Size()
				res.FileCount++
			}
		}
		return nil
	})
	res.OverLimit = res.SizeBytes >= maxBytes
	return res, err
}

// CacheSizeBytes returns the total byte size of `.goort/cache/v1` under workspaceRoot.
func CacheSizeBytes(workspaceRoot string) (int64, error) {
	st, err := CacheStatus(workspaceRoot, DefaultMaxCacheBytes)
	return st.SizeBytes, err
}

func computeToolDigest() string {
	h := sha256.New()
	writeLenStr(h, agcToolVersion)
	writeLenStr(h, SummaryVersion)
	writeLenStr(h, GraphVersion)
	writeLenStr(h, SchemaIRVersion)
	writeLenStr(h, CacheSchemaVersion)
	return hex.EncodeToString(h.Sum(nil))
}

func computeManifestKey(toolDigest, buildDigest string) string {
	h := sha256.New()
	writeLenStr(h, "manifest-v1")
	writeLenStr(h, toolDigest)
	writeLenStr(h, buildDigest)
	return hex.EncodeToString(h.Sum(nil))
}

func computePackageCacheKey(pkgPath, toolDigest, buildDigest, pkgSourceDigest string, depDigests map[string]string) string {
	h := sha256.New()
	writeLenStr(h, "pkg-v1")
	writeLenStr(h, pkgPath)
	writeLenStr(h, toolDigest)
	writeLenStr(h, buildDigest)
	writeLenStr(h, pkgSourceDigest)

	keys := make([]string, 0, len(depDigests))
	for k := range depDigests {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		writeLenStr(h, k)
		writeLenStr(h, depDigests[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func computeGraphCacheKey(toolDigest, buildDigest string, summaryDigests map[string]string) string {
	h := sha256.New()
	writeLenStr(h, "graph-v1")
	writeLenStr(h, toolDigest)
	writeLenStr(h, buildDigest)

	keys := make([]string, 0, len(summaryDigests))
	for k := range summaryDigests {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		writeLenStr(h, k)
		writeLenStr(h, summaryDigests[k])
	}
	return hex.EncodeToString(h.Sum(nil))
}

func computePackageSourceDigest(files []FileFingerprint) string {
	sorted := slices.Clone(files)
	slices.SortFunc(sorted, func(a, b FileFingerprint) int {
		return strings.Compare(a.RelPath, b.RelPath)
	})
	h := sha256.New()
	writeLenStr(h, "src-v1")
	for _, f := range sorted {
		writeLenStr(h, f.RelPath)
		writeLenStr(h, f.SHA256)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func fingerprintPackageFiles(workspaceRoot string, absFiles []string, prev []FileFingerprint) ([]FileFingerprint, error) {
	prevByRel := make(map[string]FileFingerprint, len(prev))
	for _, pf := range prev {
		prevByRel[pf.RelPath] = pf
	}

	out := make([]FileFingerprint, 0, len(absFiles))
	for _, absPath := range absFiles {
		info, err := os.Stat(absPath)
		if err != nil {
			return nil, err
		}
		rel, err := filepath.Rel(workspaceRoot, absPath)
		if err != nil {
			rel = absPath
		}
		modNano := info.ModTime().UnixNano()
		size := info.Size()

		if old, ok := prevByRel[rel]; ok && old.Size == size && old.ModTimeUnixNano == modNano && old.SHA256 != "" {
			out = append(out, old)
			continue
		}

		sum, err := hashFileSHA256(absPath)
		if err != nil {
			return nil, err
		}
		out = append(out, FileFingerprint{
			RelPath:         rel,
			Size:            size,
			ModTimeUnixNano: modNano,
			SHA256:          sum,
		})
	}
	slices.SortFunc(out, func(a, b FileFingerprint) int {
		return strings.Compare(a.RelPath, b.RelPath)
	})
	return out, nil
}

func hashFileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func writeAtomicJSON(path string, v any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*.json")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func computePayloadDigest(v any) string {
	b, _ := json.Marshal(v, json.Deterministic(true))
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

func writeManifest(workspaceRoot string, m WorkspaceManifest) error {
	m.CacheSchemaVersion = CacheSchemaVersion
	m.EntryDigest = ""
	m.EntryDigest = computePayloadDigest(m)
	p := filepath.Join(cacheBaseDir(workspaceRoot), "manifests", m.Key+".json")
	return writeAtomicJSON(p, m)
}

func readManifest(workspaceRoot, key string) (WorkspaceManifest, bool) {
	p := filepath.Join(cacheBaseDir(workspaceRoot), "manifests", key+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return WorkspaceManifest{}, false
	}
	var m WorkspaceManifest
	if err := json.Unmarshal(data, &m); err != nil {
		return WorkspaceManifest{}, false
	}
	if m.CacheSchemaVersion != CacheSchemaVersion || m.Key != key || m.EntryDigest == "" {
		return WorkspaceManifest{}, false
	}
	expected := m.EntryDigest
	m.EntryDigest = ""
	if computePayloadDigest(m) != expected {
		return WorkspaceManifest{}, false
	}
	m.EntryDigest = expected
	return m, true
}

func writeCachedPackage(workspaceRoot string, entry CachedPackageEntry) error {
	entry.CacheSchemaVersion = CacheSchemaVersion
	entry.EntryDigest = ""
	entry.EntryDigest = computePayloadDigest(entry)
	p := filepath.Join(cacheBaseDir(workspaceRoot), "packages", entry.Key+".json")
	return writeAtomicJSON(p, entry)
}

func readCachedPackage(workspaceRoot, key string) (CachedPackageEntry, bool) {
	p := filepath.Join(cacheBaseDir(workspaceRoot), "packages", key+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return CachedPackageEntry{}, false
	}
	var entry CachedPackageEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return CachedPackageEntry{}, false
	}
	if entry.CacheSchemaVersion != CacheSchemaVersion || entry.Key != key || entry.EntryDigest == "" {
		return CachedPackageEntry{}, false
	}
	expected := entry.EntryDigest
	entry.EntryDigest = ""
	if computePayloadDigest(entry) != expected {
		return CachedPackageEntry{}, false
	}
	entry.EntryDigest = expected
	return entry, true
}

func writeCachedGraph(workspaceRoot string, entry CachedGraphEntry) error {
	entry.CacheSchemaVersion = CacheSchemaVersion
	entry.EntryDigest = ""
	entry.EntryDigest = computePayloadDigest(entry)
	p := filepath.Join(cacheBaseDir(workspaceRoot), "graphs", entry.Key+".json")
	return writeAtomicJSON(p, entry)
}

func readCachedGraph(workspaceRoot, key string) (CachedGraphEntry, bool) {
	p := filepath.Join(cacheBaseDir(workspaceRoot), "graphs", key+".json")
	data, err := os.ReadFile(p)
	if err != nil {
		return CachedGraphEntry{}, false
	}
	var entry CachedGraphEntry
	if err := json.Unmarshal(data, &entry); err != nil {
		return CachedGraphEntry{}, false
	}
	if entry.CacheSchemaVersion != CacheSchemaVersion || entry.Key != key || entry.EntryDigest == "" {
		return CachedGraphEntry{}, false
	}
	expected := entry.EntryDigest
	entry.EntryDigest = ""
	if computePayloadDigest(entry) != expected {
		return CachedGraphEntry{}, false
	}
	entry.EntryDigest = expected
	return entry, true
}
