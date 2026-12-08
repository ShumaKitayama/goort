package sdkgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

const (
	manifestFileName = "goort-sdk.manifest.json"
	maxManagedFiles  = 64
	maxManagedBytes  = 16 << 20 // 16 MiB
)

func validateOutputPath(outDir, repoDir string) (string, error) {
	if strings.TrimSpace(outDir) == "" {
		return "", errors.New("--out is required")
	}
	if outDir == "-" {
		return "", errors.New("--out=- (stdout) is forbidden for goort gen sdk")
	}
	absOut, err := filepath.Abs(outDir)
	if err != nil {
		return "", fmt.Errorf("resolve --out: %w", err)
	}
	absRepo, err := filepath.Abs(repoDir)
	if err != nil {
		return "", fmt.Errorf("resolve --dir: %w", err)
	}
	if absOut == filepath.VolumeName(absOut)+string(filepath.Separator) || absOut == "/" {
		return "", fmt.Errorf("refusing filesystem root as --out: %s", absOut)
	}
	if absOut == absRepo {
		return "", fmt.Errorf("refusing repository root as --out: %s", absOut)
	}
	// Reject any symlink in target or ancestor components (excluding standard macOS /var and /tmp symlinks).
	cur := absOut
	for {
		if cur == "/var" || cur == "/tmp" {
			break
		}
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 {
				return "", fmt.Errorf("refusing symlink in --out path: %s", cur)
			}
			if cur == absOut && !info.IsDir() {
				return "", fmt.Errorf("--out %s exists and is not a directory", absOut)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("lstat %s: %w", cur, err)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return absOut, nil
}

func collectGeneratedFiles(stageDir string) (map[string][]byte, []ManagedFile, string, error) {
	fileBytes := make(map[string][]byte)
	var managed []ManagedFile
	var totalBytes int64

	err := filepath.WalkDir(stageDir, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == stageDir {
			return nil
		}
		rel, err := filepath.Rel(stageDir, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		if strings.HasPrefix(relSlash, "..") || filepath.IsAbs(rel) {
			return fmt.Errorf("illegal relative path %q", relSlash)
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("generator produced symlink %q", relSlash)
		}
		if d.IsDir() {
			return nil
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("generator produced non-regular file %q", relSlash)
		}
		if relSlash == manifestFileName {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if !utf8.Valid(b) {
			return fmt.Errorf("generated file %q is not valid UTF-8", relSlash)
		}
		totalBytes += int64(len(b))
		if len(managed)+1 > maxManagedFiles {
			return fmt.Errorf("generated file count exceeded %d limit", maxManagedFiles)
		}
		if totalBytes > maxManagedBytes {
			return fmt.Errorf("generated output exceeded %d byte limit", maxManagedBytes)
		}
		sum := sha256.Sum256(b)
		fileBytes[relSlash] = b
		managed = append(managed, ManagedFile{
			Path:   relSlash,
			Size:   int64(len(b)),
			SHA256: "sha256:" + hex.EncodeToString(sum[:]),
		})
		return nil
	})
	if err != nil {
		return nil, nil, "", err
	}
	slices.SortFunc(managed, func(a, b ManagedFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	h := sha256.New()
	for _, f := range managed {
		_, _ = fmt.Fprintf(h, "%s\x00%d\x00%s\x00", f.Path, f.Size, f.SHA256)
	}
	agg := "sha256:" + hex.EncodeToString(h.Sum(nil))
	return fileBytes, managed, agg, nil
}

func readExistingManagedDir(absOut, expectedEntrypoint string) (map[string][]byte, []byte, error) {
	info, err := os.Lstat(absOut)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, nil, fmt.Errorf("output target %s is not a regular directory", absOut)
	}

	entries, err := os.ReadDir(absOut)
	if err != nil {
		return nil, nil, err
	}
	if len(entries) == 0 {
		return map[string][]byte{}, nil, nil
	}

	manifestPath := filepath.Join(absOut, manifestFileName)
	mInfo, err := os.Lstat(manifestPath)
	if err != nil {
		return nil, nil, fmt.Errorf("refusing non-empty output directory without %s: %w", manifestFileName, err)
	}
	if mInfo.Mode()&os.ModeSymlink != 0 || !mInfo.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("%s is not a regular file", manifestPath)
	}
	manifestRaw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, nil, err
	}
	var existingManifest SDKManifest
	if err := json.Unmarshal(manifestRaw, &existingManifest); err != nil {
		return nil, nil, fmt.Errorf("parse existing %s: %w", manifestFileName, err)
	}
	if existingManifest.EntrypointID != expectedEntrypoint {
		return nil, nil, fmt.Errorf("output directory belongs to entrypoint %q (requested %q)",
			existingManifest.EntrypointID, expectedEntrypoint)
	}

	declaredSet := make(map[string]bool, len(existingManifest.Files))
	for _, mf := range existingManifest.Files {
		declaredSet[mf.Path] = true
	}

	existing := make(map[string][]byte)
	err = filepath.WalkDir(absOut, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == absOut {
			return nil
		}
		rel, err := filepath.Rel(absOut, p)
		if err != nil {
			return err
		}
		relSlash := filepath.ToSlash(rel)
		fInfo, err := os.Lstat(p)
		if err != nil {
			return err
		}
		if fInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("refusing symlink in existing output directory: %s", relSlash)
		}
		if d.IsDir() {
			return nil
		}
		if !fInfo.Mode().IsRegular() {
			return fmt.Errorf("refusing non-regular file in existing output directory: %s", relSlash)
		}
		if relSlash == manifestFileName {
			return nil
		}
		if !declaredSet[relSlash] {
			return fmt.Errorf("refusing unmanaged file %q in SDK output directory", relSlash)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		existing[relSlash] = b
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return existing, manifestRaw, nil
}

func checkDrift(absOut, expectedEntrypoint string, candFiles map[string][]byte, candManifestRaw []byte) (DriftSummary, error) {
	drift := DriftSummary{
		Added:   []string{},
		Removed: []string{},
		Changed: []string{},
		Reasons: []string{},
	}
	existing, existingManifestRaw, err := readExistingManagedDir(absOut, expectedEntrypoint)
	if err != nil {
		return drift, err
	}
	if existing == nil {
		drift.Detected = true
		for p := range candFiles {
			drift.Added = append(drift.Added, p)
		}
		drift.Added = append(drift.Added, manifestFileName)
		slices.Sort(drift.Added)
		drift.Reasons = append(drift.Reasons, "SDK output directory does not exist")
		return drift, nil
	}

	for p, cb := range candFiles {
		eb, ok := existing[p]
		if !ok {
			drift.Added = append(drift.Added, p)
			continue
		}
		if !bytes.Equal(eb, cb) {
			drift.Changed = append(drift.Changed, p)
		}
	}
	for p := range existing {
		if _, ok := candFiles[p]; !ok {
			drift.Removed = append(drift.Removed, p)
		}
	}
	if len(existingManifestRaw) == 0 {
		drift.Added = append(drift.Added, manifestFileName)
	} else if !bytes.Equal(existingManifestRaw, candManifestRaw) {
		drift.Changed = append(drift.Changed, manifestFileName)
	}

	slices.Sort(drift.Added)
	slices.Sort(drift.Removed)
	slices.Sort(drift.Changed)
	if len(drift.Added) > 0 || len(drift.Removed) > 0 || len(drift.Changed) > 0 {
		drift.Detected = true
		drift.Reasons = append(drift.Reasons, fmt.Sprintf("SDK drift detected (added=%d removed=%d changed=%d)",
			len(drift.Added), len(drift.Removed), len(drift.Changed)))
	}
	return drift, nil
}

func publishSDKDir(absOut, expectedEntrypoint string, files map[string][]byte, manifestRaw []byte) error {
	if _, _, err := readExistingManagedDir(absOut, expectedEntrypoint); err != nil {
		return err
	}
	parent := filepath.Dir(absOut)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return fmt.Errorf("create parent dir: %w", err)
	}

	// Sibling staging directory on the same filesystem.
	stageDir, err := os.MkdirTemp(parent, ".goort-sdk-stage-*")
	if err != nil {
		return fmt.Errorf("create stage dir: %w", err)
	}
	cleanupStage := true
	defer func() {
		if cleanupStage {
			_ = os.RemoveAll(stageDir)
		}
	}()

	for relSlash, b := range files {
		dst := filepath.Join(stageDir, filepath.FromSlash(relSlash))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dst, b, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(stageDir, manifestFileName), manifestRaw, 0o644); err != nil {
		return err
	}
	if err := os.Chmod(stageDir, 0o755); err != nil {
		return err
	}

	if _, err := os.Lstat(absOut); errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(stageDir, absOut); err != nil {
			return fmt.Errorf("publish SDK directory: %w", err)
		}
		cleanupStage = false
		return nil
	}

	// Existing directory: move aside to sibling backup, rename stage into place, remove backup.
	backupDir := filepath.Join(parent, ".goort-sdk-backup-"+filepath.Base(stageDir))
	if err := os.Rename(absOut, backupDir); err != nil {
		return fmt.Errorf("stage existing SDK backup: %w", err)
	}
	if err := os.Rename(stageDir, absOut); err != nil {
		_ = os.Rename(backupDir, absOut)
		return fmt.Errorf("publish staged SDK directory: %w", err)
	}
	cleanupStage = false
	_ = os.RemoveAll(backupDir)
	return nil
}
