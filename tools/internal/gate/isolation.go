package gate

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// IsolationConfig defines the isolated workspace paths for a Candidate child process (§19, §20).
type IsolationConfig struct {
	GoCache    string
	GoModCache string
	GoPath     string
	Home       string
	TmpDir     string
	Path       string
	BuildCtx   BuildContextSpec
}

// BuildIsolatedEnv constructs a strict whitelisted environment for Candidate analysis/execution (§19).
// It never inherits parent environment variables (such as GITHUB_TOKEN, GOPACKAGESDRIVER, GOFLAGS).
func BuildIsolatedEnv(cfg IsolationConfig) ([]string, error) {
	if err := ValidateBuildContext(cfg.BuildCtx); err != nil {
		return nil, err
	}
	if cfg.GoCache == "" || cfg.GoModCache == "" || cfg.GoPath == "" || cfg.Home == "" || cfg.TmpDir == "" {
		return nil, errors.New("isolation directories (GOCACHE, GOMODCACHE, GOPATH, HOME, TMPDIR) must all be specified")
	}
	pathVal := cfg.Path
	if pathVal == "" {
		pathVal = "/usr/local/go/bin:/usr/bin:/bin"
	}
	env := []string{
		"GOPACKAGESDRIVER=off",
		"GOFLAGS=",
		"GOENV=off",
		"GOTOOLCHAIN=local",
		"CGO_ENABLED=0",
		"GOWORK=off",
		"GOPROXY=off",
		"GOCACHE=" + cfg.GoCache,
		"GOMODCACHE=" + cfg.GoModCache,
		"GOPATH=" + cfg.GoPath,
		"HOME=" + cfg.Home,
		"TMPDIR=" + cfg.TmpDir,
		"PATH=" + pathVal,
	}
	if cfg.BuildCtx.GOOS != "" {
		env = append(env, "GOOS="+cfg.BuildCtx.GOOS)
	}
	if cfg.BuildCtx.GOARCH != "" {
		env = append(env, "GOARCH="+cfg.BuildCtx.GOARCH)
	}
	return env, nil
}

// ValidateBuildContext rejects unsupported/dangerous Go build flags (§19.1).
func ValidateBuildContext(bc BuildContextSpec) error {
	for _, flag := range bc.BuildFlags {
		lower := strings.ToLower(strings.TrimSpace(flag))
		for _, forbidden := range []string{"-toolexec", "toolexec=", "-overlay", "overlay=", "-modfile", "modfile=", "-mod=vendor"} {
			if strings.Contains(lower, forbidden) {
				return fmt.Errorf("forbidden build flag %q in buildContext", flag)
			}
		}
	}
	return nil
}

// CheckCandidateGoMod inspects go.mod in candidateDir and rejects external local replace
// directives that escape candidateDir (§19.1, Attack #25).
func CheckCandidateGoMod(candidateDir string) error {
	goModPath := filepath.Join(candidateDir, "go.mod")
	raw, err := os.ReadFile(goModPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	absRoot, err := filepath.Abs(candidateDir)
	if err != nil {
		return err
	}
	for line := range strings.SplitSeq(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//") {
			continue
		}
		if _, rhs, ok := strings.Cut(trimmed, "=>"); ok {
			target := strings.Fields(strings.TrimSpace(rhs))
			if len(target) == 0 {
				continue
			}
			repPath := target[0]
			if strings.HasPrefix(repPath, ".") || strings.HasPrefix(repPath, "/") || strings.HasPrefix(repPath, "~") {
				resolved := repPath
				if !filepath.IsAbs(resolved) {
					resolved = filepath.Join(absRoot, repPath)
				}
				resolved = filepath.Clean(resolved)
				rel, relErr := filepath.Rel(absRoot, resolved)
				if relErr != nil || strings.HasPrefix(rel, "..") {
					return fmt.Errorf("external local replace directive %q escapes candidate directory", repPath)
				}
			}
		}
	}
	return nil
}

// ComputeTreeDigest computes a deterministic SHA-256 over all regular files in dir
// (excluding .git and .goort/cache) so Evaluated Tree tampering is detected (§11, §21).
func ComputeTreeDigest(dir string) (string, error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", err
	}
	var relPaths []string
	err = filepath.WalkDir(absDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(absDir, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		slash := filepath.ToSlash(rel)
		if d.IsDir() {
			if slash == ".git" || slash == ".goort/cache" || strings.HasPrefix(slash, ".git/") || strings.HasPrefix(slash, ".goort/cache/") {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlinked file in candidate tree rejected: %s", slash)
		}
		if d.Type().IsRegular() {
			relPaths = append(relPaths, slash)
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	slices.Sort(relPaths)

	h := sha256.New()
	writeLenStr(h, "goort.tree.digest/v1")
	writeLenInt64(h, int64(len(relPaths)))
	for _, rel := range relPaths {
		writeLenStr(h, rel)
		f, err := os.Open(filepath.Join(absDir, filepath.FromSlash(rel)))
		if err != nil {
			return "", err
		}
		info, err := f.Stat()
		if err != nil {
			_ = f.Close()
			return "", err
		}
		writeLenInt64(h, info.Size())
		if _, err := io.Copy(h, f); err != nil {
			_ = f.Close()
			return "", err
		}
		_ = f.Close()
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
