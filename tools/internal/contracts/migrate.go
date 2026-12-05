package contracts

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/goort-dev/goort/internal/schema"
)

// MigrationReport records the deterministic provenance and verification outcome of
// an explicit Snapshot v1 -> v2 migration (§7, A03).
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
	if strings.TrimSpace(v1Dir) == "" || strings.TrimSpace(v2OutDir) == "" {
		return MigrationReport{}, errors.New("v1Dir and v2OutDir are required")
	}
	absV1, err := filepath.Abs(v1Dir)
	if err != nil {
		return MigrationReport{}, err
	}
	absV2, err := filepath.Abs(v2OutDir)
	if err != nil {
		return MigrationReport{}, err
	}
	if absV1 == absV2 {
		return MigrationReport{}, errors.New("v2OutDir must be a separate directory from v1Dir")
	}

	// Refuse if v2OutDir already exists and is non-empty (or is a file/symlink).
	if st, err := os.Lstat(absV2); err == nil {
		if st.Mode()&os.ModeSymlink != 0 || !st.IsDir() {
			return MigrationReport{}, fmt.Errorf("v2OutDir %s exists and is not a directory", absV2)
		}
		entries, rErr := os.ReadDir(absV2)
		if rErr != nil {
			return MigrationReport{}, rErr
		}
		if len(entries) > 0 {
			return MigrationReport{}, fmt.Errorf("refusing to overwrite non-empty v2OutDir %s", absV2)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return MigrationReport{}, err
	}

	// 1 & 2. Strictly validate v1 syntax, semantics, and digests under v1 rules.
	v1Set, err := LoadSnapshotDirForVersion(absV1, SnapshotSchemaVersionV1)
	if err != nil {
		return MigrationReport{}, fmt.Errorf("validate v1 snapshot directory: %w", err)
	}

	// 3. Transform to v2, explicitly mapping legacy "none"/"" leaf fields -> "unknown".
	unknownCount := 0
	v2Apps := make([]AppSnapshotEnvelope, len(v1Set.Apps))
	for i, a := range v1Set.Apps {
		norm := NormalizeAppContract(a.Contract)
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

	v2Ops := make([]OperationSnapshotEnvelope, len(v1Set.Operations))
	for i, op := range v1Set.Operations {
		c := op.Contract
		migrateFieldListToV2(c.InputSchema.Path, &unknownCount)
		migrateFieldListToV2(c.InputSchema.Query, &unknownCount)
		migrateFieldListToV2(c.InputSchema.Headers, &unknownCount)
		migrateFieldListToV2(c.InputSchema.Body, &unknownCount)
		migrateFieldListToV2(c.OutputSchema, &unknownCount)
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

	// 4 & 5. Write into staging dir, verify v2 semantics & digests, then atomically promote.
	parent := filepath.Dir(absV2)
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

	// Remove empty v2OutDir if it existed as an empty directory so Rename succeeds cross-platform.
	_ = os.Remove(absV2)
	if err := os.Rename(stagingDir, absV2); err != nil {
		return MigrationReport{}, fmt.Errorf("promote v2 snapshot directory: %w", err)
	}

	return MigrationReport{
		FromVersion:                       SnapshotSchemaVersionV1,
		ToVersion:                         SnapshotSchemaVersion,
		V1Directory:                       v1Dir,
		V2Directory:                       v2OutDir,
		V1AggregateDigest:                 v1Set.AggregateDigest,
		V2AggregateDigest:                 v2Set.AggregateDigest,
		AppCount:                          len(v2Set.Apps),
		OperationCount:                    len(v2Set.Operations),
		UnclassifiedFieldsMarkedAsUnknown: unknownCount,
		MigrationOnly:                     true,
		ApprovalRequired:                  true,
	}, nil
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
