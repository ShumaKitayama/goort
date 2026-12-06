package contracts

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

func makeTestOp(ep, opID, method, path string, status int, accessLvl, perm string, inBody []schema.FieldSchema, out []schema.FieldSchema) OperationSnapshotEnvelope {
	op := NormalizeOperationContract(agc.ContractOperation{
		EntrypointID:  ep,
		OperationID:   opID,
		Method:        method,
		RoutePattern:  path,
		SuccessStatus: status,
		InputSchema:   schema.InputSchema{Body: inBody},
		OutputSchema:  out,
		Access:        agc.AccessContract{Level: accessLvl, Permission: perm},
		Reliability:   agc.ReliabilityContract{Profile: "InteractiveWrite"},
	})
	dig, _ := ComputeContractDigest(op)
	return OperationSnapshotEnvelope{
		SnapshotSchemaVersion: SnapshotSchemaVersion,
		Kind:                  "operation",
		EntrypointID:          ep,
		OperationID:           opID,
		ContractDigest:        dig,
		Contract:              op,
	}
}

func makeTestApp(ep string, conc int) AppSnapshotEnvelope {
	c := NormalizeAppContract(agc.ContractEntrypoint{
		EntrypointID:      ep,
		GlobalConcurrency: new(conc),
		CSRFContract: agc.CSRFContract{
			Mechanism:      "net_http_cross_origin_protection",
			TrustedOrigins: []string{"https://app.example.test"},
			Scope:          "goort_app_boundary_only",
		},
	})
	dig, _ := ComputeContractDigest(c)
	return AppSnapshotEnvelope{
		SnapshotSchemaVersion: SnapshotSchemaVersion,
		Kind:                  "app",
		EntrypointID:          ep,
		ContractDigest:        dig,
		Contract:              c,
	}
}

func makeSet(apps []AppSnapshotEnvelope, ops []OperationSnapshotEnvelope) SnapshotSet {
	sortSnapshotSlices(apps, ops)
	return SnapshotSet{
		Apps:            apps,
		Operations:      ops,
		AggregateDigest: ComputeAggregateDigest(apps, ops),
	}
}

func TestValidateIDsAndExplicitAppID(t *testing.T) {
	validApps := []string{"public-api", "admin-api", "a1"}
	for _, id := range validApps {
		if err := ValidateAppID(id); err != nil {
			t.Fatalf("expected valid appId %q, got %v", id, err)
		}
	}
	invalidApps := []string{"", "A", "Public-API", "../etc", "con", "nul", "a", strings.Repeat("a", 64)}
	for _, id := range invalidApps {
		if err := ValidateAppID(id); err == nil {
			t.Fatalf("expected invalid appId %q to fail", id)
		}
	}

	if err := ValidateOperationID("orders.create"); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, id := range []string{"orders", "_app.get", "con.get", "Orders.Create", "../x.y", strings.Repeat("a.", 100) + "b"} {
		if err := ValidateOperationID(id); err == nil {
			t.Fatalf("expected invalid operationId %q to fail", id)
		}
	}

	// BuildSnapshotSet must reject implicit AppID (ExplicitAppID == false)
	res := agc.AnalysisResult{
		Contract: agc.ContractProjection{
			Entrypoints: []agc.ContractEntrypoint{{
				EntrypointID: "public-api",
				CSRFContract: agc.CSRFContract{Mechanism: "net_http_cross_origin_protection"},
			}},
		},
		Structure: agc.StructureProjection{
			Entrypoints: []agc.StructureEntrypoint{{EntrypointID: "public-api", ExplicitAppID: false}},
		},
	}
	if _, err := BuildSnapshotSet(res); err == nil {
		t.Fatalf("expected BuildSnapshotSet to reject implicit AppID")
	}

	// 0-operation App is valid when ExplicitAppID == true
	res.Structure.Entrypoints[0].ExplicitAppID = true
	set, err := BuildSnapshotSet(res)
	if err != nil || len(set.Apps) != 1 || len(set.Operations) != 0 {
		t.Fatalf("expected 0-op App snapshot set, got err=%v set=%+v", err, set)
	}
}

func TestIndependentExpectedCompatibilityMatrix(t *testing.T) {
	baseField := schema.FieldSchema{
		Name: "amount", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireInt64String,
		Constraints: schema.Constraints{MinInt: new(int64(9007199254740992)), MaxInt: new(int64(9007199254740994))},
	}
	outField := schema.FieldSchema{
		Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString,
	}

	cases := []struct {
		name           string
		oldOp, newOp   OperationSnapshotEnvelope
		wantOldToNew   CompatibilityVerdict
		wantNewToOld   CompatibilityVerdict
		wantChangeKind string
	}{
		{
			name: "int64_min_widened_beyond_float64_precision",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
				[]schema.FieldSchema{{
					Name: "amount", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireInt64String,
					Constraints: schema.Constraints{MinInt: new(int64(9007199254740991)), MaxInt: new(int64(9007199254740994))},
				}}, []schema.FieldSchema{outField}),
			wantOldToNew:   CompatCompatible,
			wantNewToOld:   CompatBreaking,
			wantChangeKind: "VALIDATION_CONSTRAINT_CHANGED",
		},
		{
			name: "int64_min_narrowed_by_1_above_2p53",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
				[]schema.FieldSchema{{
					Name: "amount", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireInt64String,
					Constraints: schema.Constraints{MinInt: new(int64(9007199254740993)), MaxInt: new(int64(9007199254740994))},
				}}, []schema.FieldSchema{outField}),
			wantOldToNew:   CompatBreaking,
			wantNewToOld:   CompatCompatible,
			wantChangeKind: "VALIDATION_CONSTRAINT_CHANGED",
		},
		{
			name: "optional_body_field_added",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField, {Name: "note", Source: schema.SourceBody, InputRequired: false, WireFormat: schema.WireString}},
				[]schema.FieldSchema{outField}),
			wantOldToNew:   CompatCompatible,
			wantNewToOld:   CompatBreaking,
			wantChangeKind: "FIELD_ADDED",
		},
		{
			name: "required_output_field_added_breaks_new_client_to_old_server",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField, {Name: "extra", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString}}),
			wantOldToNew:   CompatPotentiallyBreaking,
			wantNewToOld:   CompatBreaking,
			wantChangeKind: "FIELD_ADDED",
		},
		{
			name: "optional_omitzero_output_field_added_is_compatible_new_to_old",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField, {Name: "extraOpt", Source: schema.SourceOutput, OutputOmission: schema.OmitOmitzero, WireFormat: schema.WireString}}),
			wantOldToNew:   CompatPotentiallyBreaking,
			wantNewToOld:   CompatCompatible,
			wantChangeKind: "FIELD_ADDED",
		},
		{
			name: "permission_changed_is_unknown_never_compatible",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "billing:admin",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "billing:read",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			wantOldToNew:   CompatUnknown,
			wantNewToOld:   CompatUnknown,
			wantChangeKind: "PERMISSION_CHANGED",
		},
		{
			name: "public_to_tenant_breaks_old_client",
			oldOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			newOp: makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create",
				[]schema.FieldSchema{baseField}, []schema.FieldSchema{outField}),
			wantOldToNew:   CompatBreaking,
			wantNewToOld:   CompatUnknown, // permission added -> UNKNOWN dominates POTENTIALLY_BREAKING
			wantChangeKind: "ACCESS_MODE_CHANGED",
		},
	}

	app := makeTestApp("public-api", 48)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			bSet := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{tc.oldOp})
			cSet := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{tc.newOp})
			diff := DiffSnapshotSets(bSet, cSet)
			if diff.PolicyEvaluation != "NOT_RUN" {
				t.Fatalf("expected PolicyEvaluation=NOT_RUN, got %q", diff.PolicyEvaluation)
			}
			if diff.Compatibility.OldClientToNewServer != tc.wantOldToNew || diff.Compatibility.NewClientToOldServer != tc.wantNewToOld {
				t.Fatalf("compat mismatch: got (%s, %s), want (%s, %s)",
					diff.Compatibility.OldClientToNewServer, diff.Compatibility.NewClientToOldServer,
					tc.wantOldToNew, tc.wantNewToOld)
			}
			foundKind := false
			for _, ch := range diff.Changes {
				if ch.Kind == tc.wantChangeKind {
					foundKind = true
					break
				}
			}
			if !foundKind {
				t.Fatalf("expected change kind %q in %+v", tc.wantChangeKind, diff.Changes)
			}
		})
	}
}

func TestRenameAndNamespaceMovePreservesRemoveAndAdd(t *testing.T) {
	app1 := makeTestApp("public-api", 48)
	app2 := makeTestApp("admin-api", 48)
	opOld := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)
	opNewSameApp := makeTestOp("public-api", "orders.submit", "POST", "/orders", 201, "public", "", nil, nil)
	opNewOtherApp := makeTestOp("admin-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)

	bSet := makeSet([]AppSnapshotEnvelope{app1, app2}, []OperationSnapshotEnvelope{opOld})
	cSet := makeSet([]AppSnapshotEnvelope{app1, app2}, []OperationSnapshotEnvelope{opNewSameApp, opNewOtherApp})

	diff := DiffSnapshotSets(bSet, cSet)

	var hasRemoved, hasAdded bool
	for _, ch := range diff.Changes {
		if ch.Kind == "OPERATION_REMOVED" {
			hasRemoved = true
		}
		if ch.Kind == "OPERATION_ADDED" {
			hasAdded = true
		}
	}
	if !hasRemoved || !hasAdded {
		t.Fatalf("rename detection MUST preserve OPERATION_REMOVED and OPERATION_ADDED, got %+v", diff.Changes)
	}
	if len(diff.RenameCandidates) != 2 || !diff.RenameCandidates[0].Ambiguous {
		t.Fatalf("expected 2 ambiguous rename/move candidates, got %+v", diff.RenameCandidates)
	}
}

func TestSnapshotStoreSafetyAndCorruptionRejection(t *testing.T) {
	app := makeTestApp("public-api", 48)
	op := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)
	set := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op})

	dir := filepath.Join(t.TempDir(), "contracts")
	plan, err := WriteSnapshotDir(dir, set)
	if err != nil {
		t.Fatalf("WriteSnapshotDir failed: %v", err)
	}
	if len(plan.Added) != 2 {
		t.Fatalf("expected 2 added files, got %+v", plan)
	}

	// Second write with identical set -> Unchanged, 0 writes
	plan2, err := WriteSnapshotDir(dir, set)
	if err != nil {
		t.Fatalf("second WriteSnapshotDir failed: %v", err)
	}
	if len(plan2.Unchanged) != 2 || len(plan2.Updated) != 0 {
		t.Fatalf("expected 2 unchanged, got %+v", plan2)
	}

	loaded, err := LoadSnapshotDir(dir)
	if err != nil {
		t.Fatalf("LoadSnapshotDir failed: %v", err)
	}
	if loaded.AggregateDigest != set.AggregateDigest {
		t.Fatalf("aggregate digest mismatch: got %s want %s", loaded.AggregateDigest, set.AggregateDigest)
	}

	// Reject duplicate JSON key
	opPath := filepath.Join(dir, "public-api", "orders.create.json")
	origBytes, _ := os.ReadFile(opPath)
	dupBytes := strings.Replace(string(origBytes), `"kind": "operation",`, `"kind": "operation", "kind": "operation",`, 1)
	_ = os.WriteFile(opPath, []byte(dupBytes), 0o644)
	if _, err := LoadSnapshotDir(dir); err == nil {
		t.Fatalf("expected duplicate JSON key to be rejected")
	}

	// Reject unknown member
	unkBytes := strings.Replace(string(origBytes), `"kind": "operation",`, `"kind": "operation", "evil": true,`, 1)
	_ = os.WriteFile(opPath, []byte(unkBytes), 0o644)
	if _, err := LoadSnapshotDir(dir); err == nil {
		t.Fatalf("expected unknown JSON member to be rejected")
	}
	_ = os.WriteFile(opPath, origBytes, 0o644)

	// Reject unrecognized stray file (and refuse WriteSnapshotDir deletion of stray files)
	stray := filepath.Join(dir, "public-api", "notes.txt")
	_ = os.WriteFile(stray, []byte("keep"), 0o644)
	if _, err := LoadSnapshotDir(dir); err == nil {
		t.Fatalf("expected stray file to be rejected")
	}
	if _, err := WriteSnapshotDir(dir, set); err == nil {
		t.Fatalf("expected WriteSnapshotDir to refuse when unrecognized file exists")
	}
	_ = os.Remove(stray)

	// Symlink protection: symlinked snapshot dir must be rejected and external sentinel untouched
	extDir := t.TempDir()
	sentinel := filepath.Join(extDir, "sentinel.txt")
	_ = os.WriteFile(sentinel, []byte("safe"), 0o644)
	symDir := filepath.Join(t.TempDir(), "sym-contracts")
	_ = os.Symlink(extDir, symDir)
	if _, err := LoadSnapshotDir(symDir); err == nil {
		t.Fatalf("expected symlinked snapshot dir to be rejected")
	}
	if _, err := WriteSnapshotDir(symDir, set); err == nil {
		t.Fatalf("expected WriteSnapshotDir to reject symlinked dir")
	}
	if _, err := os.Stat(sentinel); err != nil {
		t.Fatalf("external sentinel affected: %v", err)
	}
}

func TestDiffPropertyInvariants(t *testing.T) {
	app := makeTestApp("public-api", 48)
	op1 := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)
	op2 := makeTestOp("public-api", "orders.create", "POST", "/orders", 200, "auth", "orders:write", nil, nil)
	s1 := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op1})
	s2 := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op2})

	// Diff(A, A) has no changes
	self := DiffSnapshotSets(s1, s1)
	if self.HasChanges || len(self.Changes) != 0 {
		t.Fatalf("expected Diff(A, A) to have no changes, got %+v", self)
	}

	// Direction reversal produces distinct ChangeSetDigest
	d12 := DiffSnapshotSets(s1, s2)
	d21 := DiffSnapshotSets(s2, s1)
	if d12.ChangeSetDigest == d21.ChangeSetDigest {
		t.Fatalf("expected reversed diff direction to produce distinct ChangeSetDigest")
	}
}

func TestAuditGate_DiffCoverageAndSemanticValidity(t *testing.T) {
	// 1. Multi-change simultaneous mutation: Permission + Timeout + Output field added + Sensitive classification
	app := makeTestApp("public-api", 48)
	dl5 := int64(5000)
	dl30 := int64(30000)
	op1 := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:admin",
		[]schema.FieldSchema{{Name: "token", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireSensitiveString, Privacy: schema.PrivacySensitive}},
		[]schema.FieldSchema{{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString}})
	op1.Contract.Reliability.EffectiveLimits.DeadlineMs = &dl5
	op1.ContractDigest, _ = ComputeContractDigest(op1.Contract)

	op2 := makeTestOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:read",
		[]schema.FieldSchema{{Name: "token", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireString, Privacy: schema.PrivacyNone}},
		[]schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString},
			{Name: "extra", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString},
		})
	op2.Contract.Reliability.EffectiveLimits.DeadlineMs = &dl30
	op2.ContractDigest, _ = ComputeContractDigest(op2.Contract)

	diff := DiffSnapshotSets(makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op1}),
		makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op2}))

	wantKinds := map[string]bool{
		"PERMISSION_CHANGED":               false,
		"TIMEOUT_CHANGED":                  false,
		"WIRE_FORMAT_CHANGED":              false,
		"SENSITIVE_CLASSIFICATION_CHANGED": false,
		"FIELD_ADDED":                      false,
	}
	for _, ch := range diff.Changes {
		if _, ok := wantKinds[ch.Kind]; ok {
			wantKinds[ch.Kind] = true
		}
	}
	for k, seen := range wantKinds {
		if !seen {
			t.Fatalf("multi-change diff missed %s; got changes=%+v", k, diff.Changes)
		}
	}

	// 2. Self-consistent SHA-256 with semantically invalid GlobalConcurrency: -1 MUST be rejected by LoadSnapshotDir
	badApp := makeTestApp("public-api", -1)
	badDir := t.TempDir()
	_ = os.MkdirAll(filepath.Join(badDir, "public-api"), 0o755)
	b, _ := FormatSnapshotFile(badApp)
	_ = os.WriteFile(filepath.Join(badDir, "public-api", "_app.json"), b, 0o644)
	if _, err := LoadSnapshotDir(badDir); err == nil {
		t.Fatalf("expected LoadSnapshotDir to reject globalConcurrency: -1 even with valid SHA-256")
	}
}

func TestAuditP0d2_RuntimeSemanticValidity(t *testing.T) {
	// §3.2: Bodyless GET / HEAD with MaxBodyBytes == 0 is valid
	zeroLimit := int64(0)
	opGet := makeTestOp("public-api", "health.get", "GET", "/health", 200, "public", "", nil, nil)
	opGet.Contract.Reliability.EffectiveLimits.MaxBodyBytes = &zeroLimit
	if err := ValidateOperationSemantics(opGet.Contract); err != nil {
		t.Fatalf("GET with maxBodyBytes=0 should be valid, got: %v", err)
	}
	opHead := makeTestOp("public-api", "health.head", "HEAD", "/health", 204, "public", "", nil, nil)
	opHead.Contract.Reliability.EffectiveLimits.MaxBodyBytes = &zeroLimit
	if err := ValidateOperationSemantics(opHead.Contract); err != nil {
		t.Fatalf("HEAD 204 with maxBodyBytes=0 and empty output should be valid, got: %v", err)
	}

	// §3.2: 204 No Content with non-empty OutputSchema MUST be INVALID
	opBad204 := makeTestOp("public-api", "orders.del", "DELETE", "/orders/{id}", 204, "auth", "", nil, []schema.FieldSchema{
		{Name: "deleted", WireFormat: schema.WireBool, Privacy: schema.PrivacyNone},
	})
	if err := ValidateOperationSemantics(opBad204.Contract); err == nil {
		t.Fatalf("expected 204 No Content with outputSchema to be rejected as INVALID")
	}

	// §3.1: Sensitive field in OutputSchema or non-body Input MUST be INVALID
	opSensOut := makeTestOp("public-api", "users.get", "GET", "/users/{id}", 200, "auth", "", nil, []schema.FieldSchema{
		{Name: "secret", WireFormat: schema.WireSensitiveString, Privacy: schema.PrivacySensitive},
	})
	if err := ValidateOperationSemantics(opSensOut.Contract); err == nil {
		t.Fatalf("expected Sensitive field in outputSchema to be rejected as INVALID")
	}
}
