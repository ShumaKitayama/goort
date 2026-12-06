package contracts_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

func writeMigrateRecheckApp(t *testing.T, timeoutExpr string) string {
	t.Helper()
	ws := t.TempDir()
	repoRoot, _ := filepath.Abs(filepath.Join("..", "..", ".."))
	goMod := "module example.com/migrecheck\n\ngo 1.27.4\n\nrequire github.com/ShumaKitayama/goort v0.0.0\n\nreplace github.com/ShumaKitayama/goort => " + repoRoot + "\n"
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte(goMod), 0o644); err != nil {
		t.Fatal(err)
	}
	mainSrc := `package main

import (
	"context"
	"net/http"
	"time"

	g "github.com/ShumaKitayama/goort"
)

type EchoBody struct {
	Name string ` + "`json:\"name\" goort:\"non_sensitive\"`" + `
}

type EchoIn struct {
	Body EchoBody
}

type EchoOut struct {
	Reply string ` + "`json:\"reply\" goort:\"non_sensitive\"`" + `
}

func Echo(_ context.Context, in EchoIn) (EchoOut, error) {
	return EchoOut{Reply: in.Body.Name}, nil
}

func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "mig-recheck-api", Deadline: ` + timeoutExpr + `},
		g.PublicPost(g.PublicSpec{ID: "echo.post", Path: "/echo", Status: http.StatusOK}, Echo),
	)
}

func main() {
	_ = time.Second
}
`
	if err := os.WriteFile(filepath.Join(ws, "main.go"), []byte(mainSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	return ws
}

func setFieldsPrivacyNone(fields []schema.FieldSchema) {
	for i := range fields {
		if fields[i].WireFormat != schema.WireObject && fields[i].WireFormat != schema.WireArray {
			fields[i].Privacy = schema.PrivacyNone
		}
		setFieldsPrivacyNone(fields[i].Children)
		if fields[i].Element != nil {
			setFieldsPrivacyNone([]schema.FieldSchema{*fields[i].Element})
		}
	}
}

func buildLegacyV1SnapshotDir(t *testing.T, cand contracts.SnapshotSet) string {
	t.Helper()
	v1Dir := filepath.Join(t.TempDir(), "v1")
	v1Apps := make([]contracts.AppSnapshotEnvelope, len(cand.Apps))
	for i, a := range cand.Apps {
		c := a.Contract
		// Legacy v1 snapshots did not emit trustedOriginsState.
		c.CSRFContract.TrustedOriginsState = ""
		dig, err := contracts.ComputeContractDigest(c)
		if err != nil {
			t.Fatal(err)
		}
		v1Apps[i] = contracts.AppSnapshotEnvelope{
			SnapshotSchemaVersion: contracts.SnapshotSchemaVersionV1,
			Kind:                  "app",
			EntrypointID:          a.EntrypointID,
			ContractDigest:        dig,
			Contract:              c,
		}
	}
	v1Ops := make([]contracts.OperationSnapshotEnvelope, len(cand.Operations))
	for i, op := range cand.Operations {
		c := op.Contract
		// Legacy v1 snapshots used deadlineMs (no deadlineNs) and "none" privacy on untagged leaf fields.
		if c.Reliability.EffectiveLimits.DeadlineNs != nil {
			ms := *c.Reliability.EffectiveLimits.DeadlineNs / 1_000_000
			c.Reliability.EffectiveLimits.DeadlineMs = &ms
			c.Reliability.EffectiveLimits.DeadlineNs = nil
		}
		dig, err := contracts.ComputeContractDigest(c)
		if err != nil {
			t.Fatal(err)
		}
		v1Ops[i] = contracts.OperationSnapshotEnvelope{
			SnapshotSchemaVersion: contracts.SnapshotSchemaVersionV1,
			Kind:                  "operation",
			EntrypointID:          op.EntrypointID,
			OperationID:           op.OperationID,
			ContractDigest:        dig,
			Contract:              c,
		}
	}
	if err := os.MkdirAll(v1Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, a := range v1Apps {
		appDir := filepath.Join(v1Dir, a.EntrypointID)
		if err := os.MkdirAll(appDir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := contracts.FormatSnapshotFile(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(appDir, "_app.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range v1Ops {
		opDir := filepath.Join(v1Dir, op.EntrypointID)
		if err := os.MkdirAll(opDir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := contracts.FormatSnapshotFile(op)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(opDir, op.OperationID+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return v1Dir
}

func TestAuditA03_MigratePreRev2V2ToCurrentV2(t *testing.T) {
	ws := writeMigrateRecheckApp(t, "5*time.Second")
	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatalf("fresh AGC failed: %v", chk.Analysis.LoadErr)
	}
	candSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		t.Fatal(err)
	}

	preDir := filepath.Join(t.TempDir(), "pre-rev2-v2")
	if err := os.MkdirAll(preDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, a := range candSet.Apps {
		c := a.Contract
		c.CSRFContract.TrustedOriginsState = ""
		dig, err := contracts.ComputeContractDigest(c)
		if err != nil {
			t.Fatal(err)
		}
		a.Contract = c
		a.ContractDigest = dig
		appDir := filepath.Join(preDir, a.EntrypointID)
		if err := os.MkdirAll(appDir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := contracts.FormatSnapshotFile(a)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(appDir, "_app.json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range candSet.Operations {
		c := op.Contract
		if c.Reliability.EffectiveLimits.DeadlineNs != nil {
			ms := *c.Reliability.EffectiveLimits.DeadlineNs / 1_000_000
			c.Reliability.EffectiveLimits.DeadlineMs = &ms
			c.Reliability.EffectiveLimits.DeadlineNs = nil
		}
		dig, err := contracts.ComputeContractDigest(c)
		if err != nil {
			t.Fatal(err)
		}
		op.Contract = c
		op.ContractDigest = dig
		opDir := filepath.Join(preDir, op.EntrypointID)
		if err := os.MkdirAll(opDir, 0o755); err != nil {
			t.Fatal(err)
		}
		b, err := contracts.FormatSnapshotFile(op)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(opDir, op.OperationID+".json"), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	outDir := filepath.Join(t.TempDir(), "current-v2")
	rep, err := contracts.MigrateToCurrentV2(preDir, outDir)
	if err != nil {
		t.Fatalf("MigrateToCurrentV2 failed: %v", err)
	}
	if rep.FromVersion != contracts.SnapshotSchemaVersion || rep.ToVersion != contracts.SnapshotSchemaVersion {
		t.Fatalf("unexpected migration versions: %+v", rep)
	}
	curSet, err := contracts.LoadSnapshotDir(outDir)
	if err != nil {
		t.Fatalf("LoadSnapshotDir(outDir) failed: %v", err)
	}
	diff := contracts.DiffSnapshotSets(curSet, candSet)
	eval := policy.Evaluate(diff, policy.BuiltinDefaultPolicy(), "builtin")
	if diff.HasChanges || eval.Decision != policy.DecisionPass {
		t.Fatalf("migrated pre-Rev2 v2 should match unchanged source: hasChanges=%v decision=%s changes=%+v",
			diff.HasChanges, eval.Decision, diff.Changes)
	}
}

func TestAuditA03_MigrateV1ToV2_MatchesUnchangedSourceAndDetectsRealChange(t *testing.T) {
	ws := writeMigrateRecheckApp(t, "5*time.Second")
	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatalf("fresh AGC failed: %v", chk.Analysis.LoadErr)
	}
	candSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		t.Fatalf("BuildSnapshotSet failed: %v", err)
	}

	v1Dir := buildLegacyV1SnapshotDir(t, candSet)
	v2Dir := filepath.Join(t.TempDir(), "v2")
	rep, err := contracts.MigrateV1ToV2(v1Dir, v2Dir)
	if err != nil {
		t.Fatalf("MigrateV1ToV2 failed: %v", err)
	}
	if rep.UnclassifiedFieldsMarkedAsUnknown != 0 {
		t.Fatalf("expected 0 unclassified fields for tagged app, got %d", rep.UnclassifiedFieldsMarkedAsUnknown)
	}

	v2Set, err := contracts.LoadSnapshotDir(v2Dir)
	if err != nil {
		t.Fatalf("LoadSnapshotDir(v2Dir) failed: %v", err)
	}

	// Unchanged source must match migrated v2 without spurious CSRF/timeout diffs.
	diff := contracts.DiffSnapshotSets(v2Set, candSet)
	eval := policy.Evaluate(diff, policy.BuiltinDefaultPolicy(), "builtin")
	if diff.HasChanges || eval.Decision != policy.DecisionPass {
		t.Fatalf("A03: migrated v2 should match unchanged source cleanly: hasChanges=%v decision=%s changes=%+v",
			diff.HasChanges, eval.Decision, diff.Changes)
	}

	// Real contract change (timeout 5s -> 10s) must still be detected and require review/approval.
	wsChanged := writeMigrateRecheckApp(t, "10*time.Second")
	chk2 := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: wsChanged, Patterns: []string{"./..."}, NoCache: true})
	if chk2.Analysis.LoadErr != nil {
		t.Fatalf("fresh AGC on changed app failed: %v", chk2.Analysis.LoadErr)
	}
	candChanged, err := contracts.BuildSnapshotSet(chk2.Analysis)
	if err != nil {
		t.Fatalf("BuildSnapshotSet(changed) failed: %v", err)
	}
	diffChanged := contracts.DiffSnapshotSets(v2Set, candChanged)
	evalChanged := policy.Evaluate(diffChanged, policy.BuiltinDefaultPolicy(), "builtin")
	if !diffChanged.HasChanges || evalChanged.Decision == policy.DecisionPass {
		t.Fatalf("A03: real timeout change must be detected after migration: hasChanges=%v decision=%s",
			diffChanged.HasChanges, evalChanged.Decision)
	}
}

func TestAuditA03_MigrateRejectsSelfNestedAndSymlinkTargets(t *testing.T) {
	ws := writeMigrateRecheckApp(t, "5*time.Second")
	chk := agc.NewService().Check(t.Context(), agc.CommonRequest{Dir: ws, Patterns: []string{"./..."}, NoCache: true})
	if chk.Analysis.LoadErr != nil {
		t.Fatalf("fresh AGC failed: %v", chk.Analysis.LoadErr)
	}
	candSet, err := contracts.BuildSnapshotSet(chk.Analysis)
	if err != nil {
		t.Fatal(err)
	}
	v1Dir := buildLegacyV1SnapshotDir(t, candSet)

	// 1. Self target
	if _, err := contracts.MigrateV1ToV2(v1Dir, v1Dir); err == nil {
		t.Fatalf("expected error when v2OutDir == v1Dir")
	}

	// 2. Nested inside v1Dir
	nested := filepath.Join(v1Dir, "nested-copy")
	if _, err := contracts.MigrateV1ToV2(v1Dir, nested); err == nil {
		t.Fatalf("A03: expected error when v2OutDir (%s) is nested inside v1Dir (%s)", nested, v1Dir)
	}
	if _, statErr := os.Lstat(nested); !os.IsNotExist(statErr) {
		t.Fatalf("A03: nested directory %s must not be created on rejection (statErr=%v)", nested, statErr)
	}

	// 3. Symlink alias pointing to v1Dir, with nested target inside it
	linkDir := filepath.Join(t.TempDir(), "v1-link")
	if err := os.Symlink(v1Dir, linkDir); err != nil {
		t.Fatalf("symlink failed: %v", err)
	}
	symlinkNested := filepath.Join(linkDir, "symlink-nested")
	if _, err := contracts.MigrateV1ToV2(v1Dir, symlinkNested); err == nil {
		t.Fatalf("A03: expected error when v2OutDir (%s) resolves inside v1Dir (%s) via symlink", symlinkNested, v1Dir)
	}
	if _, statErr := os.Lstat(filepath.Join(v1Dir, "symlink-nested")); !os.IsNotExist(statErr) {
		t.Fatalf("A03: symlink-nested directory must not be created inside v1Dir on rejection")
	}
}
