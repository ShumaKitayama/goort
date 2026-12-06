package contracts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
)

func buildV1SnapshotDir(t *testing.T, dir string) SnapshotSet {
	t.Helper()
	app := makeTestApp("public-api", 48)
	app.SnapshotSchemaVersion = SnapshotSchemaVersionV1
	op := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
		[]schema.FieldSchema{{Name: "token", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireString, Privacy: schema.PrivacyNone}},
		[]schema.FieldSchema{{Name: "orderId", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNone}},
	)
	op.SnapshotSchemaVersion = SnapshotSchemaVersionV1

	set := SnapshotSet{
		Apps:            []AppSnapshotEnvelope{app},
		Operations:      []OperationSnapshotEnvelope{op},
		AggregateDigest: ComputeAggregateDigest([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op}),
	}
	if err := os.MkdirAll(filepath.Join(dir, "public-api"), 0o755); err != nil {
		t.Fatal(err)
	}
	ab, err := FormatSnapshotFile(app)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "public-api", "_app.json"), ab, 0o644); err != nil {
		t.Fatal(err)
	}
	ob, err := FormatSnapshotFile(op)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "public-api", "orders.create.json"), ob, 0o644); err != nil {
		t.Fatal(err)
	}
	return set
}

func TestAuditA03_MigrateV1ToV2(t *testing.T) {
	tmp := t.TempDir()
	v1Dir := filepath.Join(tmp, "v1")
	v2Dir := filepath.Join(tmp, "v2")
	v1Set := buildV1SnapshotDir(t, v1Dir)

	// 1. v2 loader MUST reject v1 directory directly
	if _, err := LoadSnapshotDir(v1Dir); err == nil {
		t.Fatal("expected v2 LoadSnapshotDir to reject v1 snapshots")
	}

	// 2. Explicit migration succeeds, preserves v1Dir untouched, converts "none" -> "unknown"
	rep, err := MigrateV1ToV2(v1Dir, v2Dir)
	if err != nil {
		t.Fatalf("MigrateV1ToV2 failed: %v", err)
	}
	if rep.FromVersion != SnapshotSchemaVersionV1 || rep.ToVersion != SnapshotSchemaVersion ||
		rep.V1AggregateDigest != v1Set.AggregateDigest || rep.UnclassifiedFieldsMarkedAsUnknown != 2 ||
		!rep.MigrationOnly || !rep.ApprovalRequired {
		t.Fatalf("unexpected migration report: %+v", rep)
	}

	v2Loaded, err := LoadSnapshotDir(v2Dir)
	if err != nil {
		t.Fatalf("LoadSnapshotDir(v2Dir) failed: %v", err)
	}
	if v2Loaded.Operations[0].Contract.InputSchema.Body[0].Privacy != schema.PrivacyUnknown ||
		v2Loaded.Operations[0].Contract.OutputSchema[0].Privacy != schema.PrivacyUnknown {
		t.Fatalf("expected legacy 'none' fields to become 'unknown' (never 'non_sensitive'), got %+v", v2Loaded.Operations[0].Contract)
	}
	// v1Dir remains intact
	if _, err := LoadSnapshotDirForVersion(v1Dir, SnapshotSchemaVersionV1); err != nil {
		t.Fatalf("v1Dir must remain intact after migration: %v", err)
	}

	// 3. Refuse overwriting non-empty v2Dir
	if _, err := MigrateV1ToV2(v1Dir, v2Dir); err == nil {
		t.Fatal("expected MigrateV1ToV2 to refuse non-empty v2Dir")
	}

	// 4. Reject corrupted v1 digest
	badV1 := filepath.Join(tmp, "bad-v1")
	_ = buildV1SnapshotDir(t, badV1)
	appFile := filepath.Join(badV1, "public-api", "_app.json")
	raw, _ := os.ReadFile(appFile)
	_ = os.WriteFile(appFile, []byte(strings.ReplaceAll(string(raw), `"globalConcurrency": 48`, `"globalConcurrency": 99`)), 0o644)
	if _, err := MigrateV1ToV2(badV1, filepath.Join(tmp, "out-bad")); err == nil {
		t.Fatal("expected MigrateV1ToV2 to reject corrupted v1 digest")
	}

	// 5. Reject mixed v1/v2 directory
	mixedDir := filepath.Join(tmp, "mixed")
	_ = buildV1SnapshotDir(t, mixedDir)
	opFile := filepath.Join(mixedDir, "public-api", "orders.create.json")
	opRaw, _ := os.ReadFile(opFile)
	_ = os.WriteFile(opFile, []byte(strings.ReplaceAll(string(opRaw), SnapshotSchemaVersionV1, SnapshotSchemaVersion)), 0o644)
	if _, err := MigrateV1ToV2(mixedDir, filepath.Join(tmp, "out-mixed")); err == nil {
		t.Fatal("expected MigrateV1ToV2 to reject mixed v1/v2 snapshots")
	}
}
