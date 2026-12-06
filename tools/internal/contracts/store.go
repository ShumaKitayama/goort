package contracts

import (
	"bytes"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"unicode/utf8"
)

// ErrSnapshotDirNotFound indicates the contracts directory does not exist yet (bootstrap state).
var ErrSnapshotDirNotFound = errors.New("snapshot directory does not exist")

// WritePlan records the deterministic file actions taken by WriteSnapshotDir.
type WritePlan struct {
	Added     []string `json:"added"`
	Updated   []string `json:"updated"`
	Deleted   []string `json:"deleted"`
	Unchanged []string `json:"unchanged"`
}

// SnapshotSchemaVersionV1 is the legacy P0d-1/P0d-2 snapshot format version.
const SnapshotSchemaVersionV1 = "goort.snapshot/v1"

// LoadSnapshotDir strictly loads and validates all App and Operation snapshots under dir
// for the current SnapshotSchemaVersion (v2).
func LoadSnapshotDir(dir string) (SnapshotSet, error) {
	return LoadSnapshotDirForVersion(dir, SnapshotSchemaVersion)
}

// LoadSnapshotDirForVersion strictly loads and validates all App and Operation snapshots under dir,
// requiring every envelope to match expectedVersion.
func LoadSnapshotDirForVersion(dir, expectedVersion string) (SnapshotSet, error) {
	if strings.TrimSpace(dir) == "" {
		return SnapshotSet{}, errors.New("snapshot directory path is empty")
	}
	info, err := os.Lstat(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return SnapshotSet{}, fmt.Errorf("%w: %s", ErrSnapshotDirNotFound, dir)
		}
		return SnapshotSet{}, err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return SnapshotSet{}, fmt.Errorf("refusing symlinked snapshot directory: %s", dir)
	}
	if !info.IsDir() {
		return SnapshotSet{}, fmt.Errorf("snapshot path is not a directory: %s", dir)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return SnapshotSet{}, err
	}
	defer root.Close()

	return loadFromRoot(root, expectedVersion)
}

func loadFromRoot(root *os.Root, expectedVersion string) (SnapshotSet, error) {
	topEntries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return SnapshotSet{}, err
	}

	var apps []AppSnapshotEnvelope
	var ops []OperationSnapshotEnvelope
	var nonCanon []string
	totalFiles := 0

	for _, top := range topEntries {
		name := top.Name()
		if strings.HasPrefix(name, ".tmp-") {
			return SnapshotSet{}, fmt.Errorf("incomplete temporary file found in snapshot root: %s", name)
		}
		st, err := root.Lstat(name)
		if err != nil {
			return SnapshotSet{}, err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return SnapshotSet{}, fmt.Errorf("symlink not allowed in snapshot directory: %s", name)
		}
		// Git needs a marker to retain an explicitly empty baseline directory.
		if name == ".gitkeep" && st.Mode().IsRegular() && st.Size() == 0 {
			continue
		}
		if !st.IsDir() {
			return SnapshotSet{}, fmt.Errorf("unrecognized file in snapshot root: %s", name)
		}
		if err := ValidateAppID(name); err != nil {
			return SnapshotSet{}, fmt.Errorf("invalid app directory %q: %w", name, err)
		}

		subEntries, err := fs.ReadDir(root.FS(), name)
		if err != nil {
			return SnapshotSet{}, err
		}

		hasAppFile := false
		seenOps := make(map[string]bool)

		for _, sub := range subEntries {
			subName := sub.Name()
			relPath := name + "/" + subName
			if strings.HasPrefix(subName, ".tmp-") {
				return SnapshotSet{}, fmt.Errorf("incomplete temporary file found in snapshot dir: %s", relPath)
			}
			subStat, err := root.Lstat(relPath)
			if err != nil {
				return SnapshotSet{}, err
			}
			if subStat.Mode()&os.ModeSymlink != 0 {
				return SnapshotSet{}, fmt.Errorf("symlink not allowed in snapshot directory: %s", relPath)
			}
			if !subStat.Mode().IsRegular() {
				return SnapshotSet{}, fmt.Errorf("non-regular file not allowed in snapshot directory: %s", relPath)
			}
			totalFiles++
			if totalFiles > MaxSnapshotFiles {
				return SnapshotSet{}, fmt.Errorf("snapshot file count exceeds limit (%d)", MaxSnapshotFiles)
			}
			if subStat.Size() > MaxSnapshotFileBytes {
				return SnapshotSet{}, fmt.Errorf("snapshot file %s exceeds max size (%d bytes)", relPath, MaxSnapshotFileBytes)
			}
			if !strings.HasSuffix(subName, ".json") {
				return SnapshotSet{}, fmt.Errorf("unrecognized non-json file in snapshot directory: %s", relPath)
			}

			raw, err := readRootFile(root, relPath, MaxSnapshotFileBytes)
			if err != nil {
				return SnapshotSet{}, err
			}
			if !utf8.Valid(raw) {
				return SnapshotSet{}, fmt.Errorf("snapshot file %s is not valid UTF-8", relPath)
			}
			if err := checkNoDuplicateJSONKeys(raw); err != nil {
				return SnapshotSet{}, fmt.Errorf("snapshot file %s: %w", relPath, err)
			}

			if subName == "_app.json" {
				hasAppFile = true
				var env AppSnapshotEnvelope
				if err := jsonv2.Unmarshal(raw, &env, jsonv2.RejectUnknownMembers(true)); err != nil {
					return SnapshotSet{}, fmt.Errorf("decode %s: %w", relPath, err)
				}
				if err := validateAppEnvelopeVersion(name, env, expectedVersion); err != nil {
					return SnapshotSet{}, fmt.Errorf("%s: %w", relPath, err)
				}
				if formatted, fErr := FormatSnapshotFile(env); fErr == nil && !bytes.Equal(raw, formatted) {
					nonCanon = append(nonCanon, relPath)
				}
				apps = append(apps, env)
				continue
			}

			opID := strings.TrimSuffix(subName, ".json")
			if err := ValidateOperationID(opID); err != nil {
				return SnapshotSet{}, fmt.Errorf("invalid operation snapshot filename %s: %w", relPath, err)
			}
			if seenOps[opID] {
				return SnapshotSet{}, fmt.Errorf("duplicate operation snapshot %s", relPath)
			}
			seenOps[opID] = true

			var env OperationSnapshotEnvelope
			if err := jsonv2.Unmarshal(raw, &env, jsonv2.RejectUnknownMembers(true)); err != nil {
				return SnapshotSet{}, fmt.Errorf("decode %s: %w", relPath, err)
			}
			if err := validateOperationEnvelopeVersion(name, opID, env, expectedVersion); err != nil {
				return SnapshotSet{}, fmt.Errorf("%s: %w", relPath, err)
			}
			if formatted, fErr := FormatSnapshotFile(env); fErr == nil && !bytes.Equal(raw, formatted) {
				nonCanon = append(nonCanon, relPath)
			}
			ops = append(ops, env)
		}

		if !hasAppFile {
			return SnapshotSet{}, fmt.Errorf("app directory %q is missing required _app.json", name)
		}
	}

	sortSnapshotSlices(apps, ops)
	slices.Sort(nonCanon)
	return SnapshotSet{
		Apps:              apps,
		Operations:        ops,
		AggregateDigest:   ComputeAggregateDigest(apps, ops),
		NonCanonicalFiles: nonCanon,
	}, nil
}

func readRootFile(root *os.Root, relPath string, maxBytes int64) ([]byte, error) {
	f, err := root.Open(relPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("snapshot file %s exceeds max size (%d bytes)", relPath, maxBytes)
	}
	return data, nil
}

// checkNoDuplicateJSONKeys rejects duplicate keys in any JSON object using jsontext.Decoder.
func checkNoDuplicateJSONKeys(raw []byte) error {
	dec := jsontext.NewDecoder(bytes.NewReader(raw))
	type frame struct {
		isObj bool
		keys  map[string]struct{}
		needV bool
	}
	var stack []frame

	for {
		tok, err := dec.ReadToken()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		switch tok.Kind() {
		case '{':
			if len(stack) > 64 {
				return errors.New("JSON nesting depth exceeds limit (64)")
			}
			if len(stack) > 0 && stack[len(stack)-1].isObj && stack[len(stack)-1].needV {
				stack[len(stack)-1].needV = false
			}
			stack = append(stack, frame{isObj: true, keys: make(map[string]struct{})})
		case '}':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case '[':
			if len(stack) > 64 {
				return errors.New("JSON nesting depth exceeds limit (64)")
			}
			if len(stack) > 0 && stack[len(stack)-1].isObj && stack[len(stack)-1].needV {
				stack[len(stack)-1].needV = false
			}
			stack = append(stack, frame{isObj: false})
		case ']':
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		default:
			if len(stack) > 0 && stack[len(stack)-1].isObj {
				top := &stack[len(stack)-1]
				if !top.needV {
					k := tok.String()
					if _, dup := top.keys[k]; dup {
						return fmt.Errorf("duplicate JSON key %q", k)
					}
					top.keys[k] = struct{}{}
					top.needV = true
				} else {
					top.needV = false
				}
			}
		}
	}
	return nil
}

func validateAppEnvelope(dirAppID string, env AppSnapshotEnvelope) error {
	return validateAppEnvelopeVersion(dirAppID, env, SnapshotSchemaVersion)
}

func validateAppEnvelopeVersion(dirAppID string, env AppSnapshotEnvelope, expectedVersion string) error {
	if env.SnapshotSchemaVersion != expectedVersion {
		return fmt.Errorf("unsupported snapshotSchemaVersion %q (expected %q)", env.SnapshotSchemaVersion, expectedVersion)
	}
	if env.Kind != "app" {
		return fmt.Errorf("unexpected kind %q (expected app)", env.Kind)
	}
	if env.EntrypointID != dirAppID || env.Contract.EntrypointID != dirAppID {
		return fmt.Errorf("entrypointId mismatch: dir=%q envelope=%q contract=%q", dirAppID, env.EntrypointID, env.Contract.EntrypointID)
	}
	if !IsValidDigestFormat(env.ContractDigest) {
		return fmt.Errorf("invalid contractDigest format %q", env.ContractDigest)
	}
	expected, err := ComputeContractDigest(NormalizeAppContract(env.Contract))
	if err != nil {
		return err
	}
	if env.ContractDigest != expected {
		return fmt.Errorf("contractDigest mismatch: got %s, computed %s", env.ContractDigest, expected)
	}
	return ValidateAppSemantics(env.Contract)
}

func validateOperationEnvelope(dirAppID, fileOpID string, env OperationSnapshotEnvelope) error {
	return validateOperationEnvelopeVersion(dirAppID, fileOpID, env, SnapshotSchemaVersion)
}

func validateOperationEnvelopeVersion(dirAppID, fileOpID string, env OperationSnapshotEnvelope, expectedVersion string) error {
	if env.SnapshotSchemaVersion != expectedVersion {
		return fmt.Errorf("unsupported snapshotSchemaVersion %q (expected %q)", env.SnapshotSchemaVersion, expectedVersion)
	}
	if env.Kind != "operation" {
		return fmt.Errorf("unexpected kind %q (expected operation)", env.Kind)
	}
	if env.EntrypointID != dirAppID || env.Contract.EntrypointID != dirAppID {
		return fmt.Errorf("entrypointId mismatch: dir=%q envelope=%q contract=%q", dirAppID, env.EntrypointID, env.Contract.EntrypointID)
	}
	if env.OperationID != fileOpID || env.Contract.OperationID != fileOpID {
		return fmt.Errorf("operationId mismatch: file=%q envelope=%q contract=%q", fileOpID, env.OperationID, env.Contract.OperationID)
	}
	if !IsValidDigestFormat(env.ContractDigest) {
		return fmt.Errorf("invalid contractDigest format %q", env.ContractDigest)
	}
	expected, err := ComputeContractDigest(NormalizeOperationContract(env.Contract))
	if err != nil {
		return err
	}
	if env.ContractDigest != expected {
		return fmt.Errorf("contractDigest mismatch: got %s, computed %s", env.ContractDigest, expected)
	}
	return ValidateOperationSemantics(env.Contract)
}

// WriteSnapshotDir writes set to dir using pre-write validation, os.OpenRoot confinement,
// atomic temp+fsync+rename, and safe deletion of obsolete GOort snapshots only.
func WriteSnapshotDir(dir string, set SnapshotSet) (WritePlan, error) {
	plan := WritePlan{
		Added:     []string{},
		Updated:   []string{},
		Deleted:   []string{},
		Unchanged: []string{},
	}
	if strings.TrimSpace(dir) == "" {
		return plan, errors.New("snapshot directory path is empty")
	}

	// Pre-render and validate all target files before touching disk.
	desired := make(map[string][]byte, len(set.Apps)+len(set.Operations))
	desiredApps := make(map[string]bool, len(set.Apps))
	for _, app := range set.Apps {
		if err := ValidateAppID(app.EntrypointID); err != nil {
			return plan, err
		}
		if err := validateAppEnvelope(app.EntrypointID, app); err != nil {
			return plan, err
		}
		b, err := FormatSnapshotFile(app)
		if err != nil {
			return plan, err
		}
		rel := app.EntrypointID + "/_app.json"
		desired[rel] = b
		desiredApps[app.EntrypointID] = true
	}
	for _, op := range set.Operations {
		if err := ValidateAppID(op.EntrypointID); err != nil {
			return plan, err
		}
		if err := ValidateOperationID(op.OperationID); err != nil {
			return plan, err
		}
		if err := validateOperationEnvelope(op.EntrypointID, op.OperationID, op); err != nil {
			return plan, err
		}
		b, err := FormatSnapshotFile(op)
		if err != nil {
			return plan, err
		}
		rel := op.EntrypointID + "/" + op.OperationID + ".json"
		desired[rel] = b
	}

	// Ensure target dir exists and is not a symlink.
	if st, err := os.Lstat(dir); err == nil {
		if st.Mode()&os.ModeSymlink != 0 {
			return plan, fmt.Errorf("refusing to write snapshots to symlinked directory: %s", dir)
		}
		if !st.IsDir() {
			return plan, fmt.Errorf("snapshot path is not a directory: %s", dir)
		}
	} else if os.IsNotExist(err) {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return plan, err
		}
	} else {
		return plan, err
	}

	// Validate existing snapshot dir before modifying anything so unrecognized files are never deleted.
	existingSet, err := LoadSnapshotDir(dir)
	if err != nil && !errors.Is(err, ErrSnapshotDirNotFound) {
		return plan, fmt.Errorf("existing snapshot dir invalid; refusing write: %w", err)
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return plan, err
	}
	defer root.Close()

	existingFiles := make(map[string]bool)
	for _, a := range existingSet.Apps {
		existingFiles[a.EntrypointID+"/_app.json"] = true
	}
	for _, o := range existingSet.Operations {
		existingFiles[o.EntrypointID+"/"+o.OperationID+".json"] = true
	}

	// Ensure app subdirectories exist inside root.
	for appID := range desiredApps {
		if st, err := root.Lstat(appID); err == nil {
			if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
				return plan, fmt.Errorf("invalid app path in snapshot root: %s", appID)
			}
		} else if os.IsNotExist(err) {
			if err := root.Mkdir(appID, 0o755); err != nil {
				return plan, err
			}
		} else {
			return plan, err
		}
	}

	// Write added / updated files atomically within root.
	desiredKeys := make([]string, 0, len(desired))
	for k := range desired {
		desiredKeys = append(desiredKeys, k)
	}
	slices.Sort(desiredKeys)

	for _, rel := range desiredKeys {
		content := desired[rel]
		if existingFiles[rel] {
			cur, rErr := readRootFile(root, rel, MaxSnapshotFileBytes)
			if rErr == nil && bytes.Equal(cur, content) {
				plan.Unchanged = append(plan.Unchanged, rel)
				continue
			}
			if err := writeAtomicInRoot(dir, root, rel, content); err != nil {
				return plan, err
			}
			plan.Updated = append(plan.Updated, rel)
		} else {
			if err := writeAtomicInRoot(dir, root, rel, content); err != nil {
				return plan, err
			}
			plan.Added = append(plan.Added, rel)
		}
	}

	// Delete only verified obsolete GOort snapshot files.
	existingKeys := make([]string, 0, len(existingFiles))
	for k := range existingFiles {
		existingKeys = append(existingKeys, k)
	}
	slices.Sort(existingKeys)

	for _, rel := range existingKeys {
		if _, keep := desired[rel]; keep {
			continue
		}
		if err := root.Remove(rel); err != nil {
			return plan, err
		}
		plan.Deleted = append(plan.Deleted, rel)
	}

	// Remove now-empty obsolete app directories.
	for _, a := range existingSet.Apps {
		if !desiredApps[a.EntrypointID] {
			_ = root.Remove(a.EntrypointID)
		}
	}

	return plan, nil
}

func writeAtomicInRoot(baseDir string, root *os.Root, rel string, data []byte) error {
	appDir, fileName, ok := strings.Cut(rel, "/")
	if !ok {
		return fmt.Errorf("invalid snapshot relative path %q", rel)
	}
	// Verify appDir inside root is a real directory (not a symlink).
	if st, err := root.Lstat(appDir); err != nil || st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
		return fmt.Errorf("unsafe app directory %q", appDir)
	}
	tmpRel := appDir + "/.tmp-" + fileName + ".json"
	f, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpRel)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = root.Remove(tmpRel)
		return err
	}
	if err := f.Close(); err != nil {
		_ = root.Remove(tmpRel)
		return err
	}
	if err := root.Rename(tmpRel, rel); err != nil {
		_ = root.Remove(tmpRel)
		return err
	}
	_ = baseDir
	return nil
}
