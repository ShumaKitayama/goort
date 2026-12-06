package contracts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// MigrationReport records the deterministic provenance and verification outcome of
// an explicit Snapshot migration (§7, A03).
type MigrationReport struct {
	FromVersion                       string `json:"fromVersion"`
	ToVersion                         string `json:"toVersion"`
	V1Directory                       string `json:"v1Directory"`
	V2Directory                       string `json:"v2Directory"`
	V1AggregateDigest                 string `json:"v1AggregateDigest"`
	V2AggregateDigest                 string `json:"v2AggregateDigest"`
	AppCount                          int    `json:"appCount"`
	OperationCount                    int    `json:"operationCount"`
	UnclassifiedFieldsMarkedAsUnknown int    `json:"unclassifiedFieldsMarkedAsUnknown"`
	MigrationOnly                     bool   `json:"migrationOnly"`
	ApprovalRequired                  bool   `json:"approvalRequired"`
}

// MigrateV1ToV2 performs an explicit, verified migration of a v1 snapshot directory into
// a separate v2 output directory. It NEVER modifies or deletes v1Dir, NEVER auto-upgrades
// legacy "none" leaf fields to "non_sensitive", and writes atomically via a staging directory.
func MigrateV1ToV2(v1Dir, v2OutDir string) (MigrationReport, error) {
	return migrateSnapshotDir(v1Dir, v2OutDir, SnapshotSchemaVersionV1)
}

// MigrateToCurrentV2 explicitly migrates either a v1 snapshot directory or a pre-Revision-2
// v2 snapshot directory into a separate current-v2 output directory.
func MigrateToCurrentV2(fromDir, toOutDir string) (MigrationReport, error) {
	return migrateSnapshotDir(fromDir, toOutDir, "")
}

func resolveCanonicalPath(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	cur := abs
	var tail []string
	for {
		resolved, err := filepath.EvalSymlinks(cur)
		if err == nil {
			parts := append([]string{resolved}, tail...)
			return filepath.Clean(filepath.Join(parts...)), nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func isSameOrSubpath(parent, child string) bool {
	rel, err := filepath.Rel(parent, child)
	if err != nil {
		return false
	}
	return rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))
}

func validateDistinctMigrationPaths(fromDir, toDir string) (string, string, error) {
	if strings.TrimSpace(fromDir) == "" || strings.TrimSpace(toDir) == "" {
		return "", "", errors.New("fromDir and toDir are required")
	}
	absFrom, err := filepath.Abs(fromDir)
	if err != nil {
		return "", "", err
	}
	absTo, err := filepath.Abs(toDir)
	if err != nil {
		return "", "", err
	}
	realFrom, err := resolveCanonicalPath(absFrom)
	if err != nil {
		return "", "", err
	}
	realTo, err := resolveCanonicalPath(absTo)
	if err != nil {
		return "", "", err
	}
	if isSameOrSubpath(realFrom, realTo) || isSameOrSubpath(realTo, realFrom) {
		return "", "", fmt.Errorf("destination %s must be outside and distinct from source %s", absTo, absFrom)
	}
	return absFrom, absTo, nil
}

func migrateSnapshotDir(fromDir, toOutDir, expectedVersion string) (MigrationReport, error) {
	absFrom, absTo, err := validateDistinctMigrationPaths(fromDir, toOutDir)
	if err != nil {
		return MigrationReport{}, err
	}

	// Refuse if toOutDir already exists and is non-empty (or is a file/symlink).
	if st, err := os.Lstat(absTo); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return MigrationReport{}, fmt.Errorf("destination %s exists and is not a directory", absTo)
		}
		entries, rErr := os.ReadDir(absTo)
		if rErr != nil {
			return MigrationReport{}, rErr
		}
		if len(entries) > 0 {
			return MigrationReport{}, fmt.Errorf("refusing to overwrite non-empty destination %s", absTo)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return MigrationReport{}, err
	}

	detectedVersion := expectedVersion
	var srcSet SnapshotSet
	if expectedVersion != "" {
		srcSet, err = LoadSnapshotDirForVersion(absFrom, expectedVersion)
		if err != nil {
			return MigrationReport{}, fmt.Errorf("validate %s snapshot directory: %w", expectedVersion, err)
		}
	} else {
		srcSet, err = LoadSnapshotDirForVersion(absFrom, SnapshotSchemaVersionV1)
		if err == nil {
			detectedVersion = SnapshotSchemaVersionV1
		} else {
			v2Set, v2Err := LoadSnapshotDirForVersion(absFrom, SnapshotSchemaVersion)
			if v2Err != nil {
				return MigrationReport{}, fmt.Errorf("validate source snapshot directory (v1 err: %v; v2 err: %w)", err, v2Err)
			}
			srcSet = v2Set
			detectedVersion = SnapshotSchemaVersion
		}
	}

	unknownCount := 0
	v2Apps := make([]AppSnapshotEnvelope, len(srcSet.Apps))
	for i, a := range srcSet.Apps {
		norm := migrateAppContractToCurrentV2(a.Contract)
		dig, err := ComputeContractDigest(norm)
		if err != nil {
			return MigrationReport{}, err
		}
		v2Apps[i] = AppSnapshotEnvelope{
			SnapshotSchemaVersion: SnapshotSchemaVersion,
			Kind:                  "app",
			EntrypointID:          a.EntrypointID,
			ContractDigest:        dig,
			Contract:              norm,
		}
	}

	v2Ops := make([]OperationSnapshotEnvelope, len(srcSet.Operations))
	for i, op := range srcSet.Operations {
		c := migrateOperationContractToCurrentV2(op.Contract, &unknownCount)
		norm := NormalizeOperationContract(c)
		dig, err := ComputeContractDigest(norm)
		if err != nil {
			return MigrationReport{}, err
		}
		v2Ops[i] = OperationSnapshotEnvelope{
			SnapshotSchemaVersion: SnapshotSchemaVersion,
			Kind:                  "operation",
			EntrypointID:          op.EntrypointID,
			OperationID:           op.OperationID,
			ContractDigest:        dig,
			Contract:              norm,
		}
	}

	v2Set := SnapshotSet{
		Apps:            v2Apps,
		Operations:      v2Ops,
		AggregateDigest: ComputeAggregateDigest(v2Apps, v2Ops),
	}

	// Write into staging dir, verify v2 semantics & digests, then atomically promote.
	parent := filepath.Dir(absTo)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return MigrationReport{}, err
	}
	stagingDir, err := os.MkdirTemp(parent, ".goort-v2-migrate-*")
	if err != nil {
		return MigrationReport{}, err
	}
	defer func() { _ = os.RemoveAll(stagingDir) }()

	if _, err := WriteSnapshotDir(stagingDir, v2Set); err != nil {
		return MigrationReport{}, fmt.Errorf("write staged v2 snapshots: %w", err)
	}
	verified, err := LoadSnapshotDir(stagingDir)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("verify staged v2 snapshots: %w", err)
	}
	if verified.AggregateDigest != v2Set.AggregateDigest {
		return MigrationReport{}, fmt.Errorf("staged v2 aggregate digest mismatch: %s vs %s", verified.AggregateDigest, v2Set.AggregateDigest)
	}

	// Remove empty toOutDir if it existed as an empty directory so Rename succeeds cross-platform.
	_ = os.Remove(absTo)
	if err := os.Rename(stagingDir, absTo); err != nil {
		return MigrationReport{}, fmt.Errorf("promote v2 snapshot directory: %w", err)
	}

	return MigrationReport{
		FromVersion:                       detectedVersion,
		ToVersion:                         SnapshotSchemaVersion,
		V1Directory:                       fromDir,
		V2Directory:                       toOutDir,
		V1AggregateDigest:                 srcSet.AggregateDigest,
		V2AggregateDigest:                 v2Set.AggregateDigest,
		AppCount:                          len(v2Set.Apps),
		OperationCount:                    len(v2Set.Operations),
		UnclassifiedFieldsMarkedAsUnknown: unknownCount,
		MigrationOnly:                     true,
		ApprovalRequired:                  true,
	}, nil
}

func migrateAppContractToCurrentV2(ep agc.ContractEntrypoint) agc.ContractEntrypoint {
	norm := NormalizeAppContract(ep)
	if norm.CSRFContract.TrustedOriginsState == "" {
		switch {
		case len(norm.CSRFContract.TrustedOrigins) > 0:
			norm.CSRFContract.TrustedOriginsState = "STATIC_NON_EMPTY"
		case norm.CSRFContract.TrustedOrigins != nil:
			norm.CSRFContract.TrustedOriginsState = "STATIC_EMPTY"
		default:
			norm.CSRFContract.TrustedOriginsState = "UNKNOWN"
		}
	}
	return norm
}

func migrateOperationContractToCurrentV2(c agc.ContractOperation, unknownCount *int) agc.ContractOperation {
	migrateFieldListToV2(c.InputSchema.Path, unknownCount)
	migrateFieldListToV2(c.InputSchema.Query, unknownCount)
	migrateFieldListToV2(c.InputSchema.Headers, unknownCount)
	migrateFieldListToV2(c.InputSchema.Body, unknownCount)
	migrateFieldListToV2(c.OutputSchema, unknownCount)
	if c.Reliability.EffectiveLimits.DeadlineNs == nil && c.Reliability.EffectiveLimits.DeadlineMs != nil {
		c.Reliability.EffectiveLimits.DeadlineNs = new(*c.Reliability.EffectiveLimits.DeadlineMs * 1_000_000)
	}
	return c
}

func migrateFieldListToV2(fields []schema.FieldSchema, unknownCount *int) {
	for i := range fields {
		migrateFieldToV2(&fields[i], unknownCount)
	}
}

func migrateFieldToV2(f *schema.FieldSchema, unknownCount *int) {
	if f.WireFormat == schema.WireObject || f.WireFormat == schema.WireArray {
		f.Privacy = schema.PrivacyNonSensitive
	} else if f.Privacy == schema.PrivacyNone || f.Privacy == "" {
		f.Privacy = schema.PrivacyUnknown
		*unknownCount++
	}
	migrateFieldListToV2(f.Children, unknownCount)
	if f.Element != nil {
		migrateFieldToV2(f.Element, unknownCount)
	}
}
