package policy

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

func makeOp(ep, opID, method, path string, status int, accessLvl, perm string, inBody, out []schema.FieldSchema) contracts.OperationSnapshotEnvelope {
	op := contracts.NormalizeOperationContract(agc.ContractOperation{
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
	dig, _ := contracts.ComputeContractDigest(op)
	return contracts.OperationSnapshotEnvelope{
		SnapshotSchemaVersion: contracts.SnapshotSchemaVersion,
		Kind:                  "operation",
		EntrypointID:          ep,
		OperationID:           opID,
		ContractDigest:        dig,
		Contract:              op,
	}
}

func makeApp(ep string, conc int) contracts.AppSnapshotEnvelope {
	c := contracts.NormalizeAppContract(agc.ContractEntrypoint{
		EntrypointID:      ep,
		GlobalConcurrency: new(conc),
		CSRFContract: agc.CSRFContract{
			Mechanism:      "net_http_cross_origin_protection",
			TrustedOrigins: []string{"https://app.example.test"},
			Scope:          "goort_app_boundary_only",
		},
	})
	dig, _ := contracts.ComputeContractDigest(c)
	return contracts.AppSnapshotEnvelope{
		SnapshotSchemaVersion: contracts.SnapshotSchemaVersion,
		Kind:                  "app",
		EntrypointID:          ep,
		ContractDigest:        dig,
		Contract:              c,
	}
}

func evalPair(base, cand contracts.SnapshotSet) PolicyResult {
	diff := contracts.DiffSnapshotSets(base, cand)
	return Evaluate(diff, BuiltinDefaultPolicy(), "builtin")
}

func makeSnapSet(apps []contracts.AppSnapshotEnvelope, ops []contracts.OperationSnapshotEnvelope) contracts.SnapshotSet {
	return contracts.SnapshotSet{
		Apps:            apps,
		Operations:      ops,
		AggregateDigest: contracts.ComputeAggregateDigest(apps, ops),
	}
}

func TestAdversarialPolicyMatrix(t *testing.T) {
	app := makeApp("public-api", 48)
	sensField := schema.FieldSchema{Name: "secret", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireSensitiveString, Privacy: schema.PrivacySensitive}
	plainField := schema.FieldSchema{Name: "secret", Source: schema.SourceBody, InputRequired: true, WireFormat: schema.WireString, Privacy: schema.PrivacyNone}
	outID := schema.FieldSchema{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString}

	cases := []struct {
		name         string
		base, cand   contracts.SnapshotSet
		wantDecision Decision
	}{
		{
			name:         "tenant_to_public_block",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "orders:create", nil, nil)}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)}),
			wantDecision: DecisionBlock,
		},
		{
			name:         "permission_changed_block",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "billing:admin", nil, nil)}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "tenant", "billing:read", nil, nil)}),
			wantDecision: DecisionBlock,
		},
		{
			name:         "sensitive_downgrade_block",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", []schema.FieldSchema{sensField}, nil)}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", []schema.FieldSchema{plainField}, nil)}),
			wantDecision: DecisionBlock,
		},
		{
			name:         "required_output_removed_block",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, []schema.FieldSchema{outID})}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)}),
			wantDecision: DecisionBlock,
		},
		{
			name:         "rename_operation_block",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.create", "POST", "/orders", 201, "public", "", nil, nil)}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "orders.submit", "POST", "/orders", 201, "public", "", nil, nil)}),
			wantDecision: DecisionBlock,
		},
		{
			name:         "new_public_operation_review",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, nil),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "health.get", "GET", "/health", 200, "public", "", nil, nil)}),
			wantDecision: DecisionReview,
		},
		{
			name:         "no_change_pass",
			base:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "health.get", "GET", "/health", 200, "public", "", nil, nil)}),
			cand:         makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{makeOp("public-api", "health.get", "GET", "/health", 200, "public", "", nil, nil)}),
			wantDecision: DecisionPass,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res := evalPair(tc.base, tc.cand)
			if res.Decision != tc.wantDecision {
				t.Fatalf("got decision %s, want %s (findings=%+v)", res.Decision, tc.wantDecision, res.Findings)
			}
			if tc.wantDecision == DecisionBlock || tc.wantDecision == DecisionReview {
				if res.ApprovalState != ApprovalRequired || len(res.ApprovalRequirements) == 0 {
					t.Fatalf("expected ApprovalRequired with requirements, got state=%s reqs=%+v", res.ApprovalState, res.ApprovalRequirements)
				}
			}
		})
	}
}

func TestCompoundChangesAndPriorityOrder(t *testing.T) {
	app := makeApp("public-api", 48)
	outID := schema.FieldSchema{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString}

	// Security improvement (Public -> Auth) + Compatibility BREAKING (output removed) -> Overall MUST be BLOCK
	base := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders", 200, "public", "", nil, []schema.FieldSchema{outID}),
	})
	cand := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders", 200, "auth", "orders:read", nil, nil),
	})
	res := evalPair(base, cand)
	if res.Decision != DecisionBlock {
		t.Fatalf("expected BLOCK when security improvement coincides with breaking compatibility, got %s", res.Decision)
	}
	if res.Axes.Compatibility != DecisionBlock {
		t.Fatalf("expected compatibility axis BLOCK, got %s", res.Axes.Compatibility)
	}

	// Unclassified change alongside valid REVIEW -> Overall MUST be INVALID
	diff := contracts.DiffSnapshotSets(base, cand)
	diff.Changes = append(diff.Changes, contracts.ChangeEvent{
		ChangeID:     "chg-9999",
		Kind:         "UNCLASSIFIED_CONTRACT_CHANGE",
		EntrypointID: "public-api",
		OperationID:  "orders.get",
		ContractPath: "unknown",
	})
	invRes := Evaluate(diff, BuiltinDefaultPolicy(), "builtin")
	if invRes.Decision != DecisionInvalid || invRes.Validity != "INVALID" {
		t.Fatalf("expected INVALID to dominate BLOCK/REVIEW, got decision=%s validity=%s", invRes.Decision, invRes.Validity)
	}
}

func TestPolicyFileSafetyFloorsAndParsing(t *testing.T) {
	// Reject weakening built-in BLOCK floor
	weak := []byte(`{"policySchemaVersion":"goort.policy/v1","ruleSetVersion":"goort.ratchet.rules/v1","profile":"conservative-default","ruleOverrides":{"GOORT-RATCHET-SEC-001":"INFO"}}`)
	if _, err := ParsePolicyJSON(weak); err == nil {
		t.Fatalf("expected weakening safety floor rule to fail")
	}

	// Allow tightening REVIEW -> BLOCK
	tight := []byte(`{"policySchemaVersion":"goort.policy/v1","ruleSetVersion":"goort.ratchet.rules/v1","profile":"strict","ruleOverrides":{"GOORT-RATCHET-REL-002":"BLOCK"}}`)
	cfg, err := ParsePolicyJSON(tight)
	if err != nil {
		t.Fatalf("expected tightening override to succeed, got %v", err)
	}
	if ComputePolicyDigest(cfg) == ComputePolicyDigest(BuiltinDefaultPolicy()) {
		t.Fatalf("expected distinct PolicyDigest for custom policy")
	}

	// Reject duplicate keys & symlinks
	dup := []byte(`{"policySchemaVersion":"goort.policy/v1","policySchemaVersion":"goort.policy/v1","ruleSetVersion":"goort.ratchet.rules/v1","profile":"strict"}`)
	if _, err := ParsePolicyJSON(dup); err == nil {
		t.Fatalf("expected duplicate JSON key to be rejected")
	}

	tmp := t.TempDir()
	realFile := filepath.Join(tmp, "real.json")
	_ = os.WriteFile(realFile, tight, 0o644)
	symFile := filepath.Join(tmp, "sym.json")
	_ = os.Symlink(realFile, symFile)
	if _, err := LoadPolicyFile(symFile); err == nil {
		t.Fatalf("expected symlinked policy file to be rejected")
	}
	_ = slices.Sort[[]string]
}

func FuzzPolicyDecode(f *testing.F) {
	f.Add([]byte(`{"policySchemaVersion":"goort.policy/v1","ruleSetVersion":"goort.ratchet.rules/v1","profile":"conservative-default"}`))
	f.Add([]byte(`{bad`))
	f.Fuzz(func(t *testing.T, data []byte) {
		_, _ = ParsePolicyJSON(data)
	})
}

func FuzzPolicyEvaluate(f *testing.F) {
	f.Add("OPERATION_REMOVED", "public-api", "orders.create")
	f.Add("UNCLASSIFIED_CONTRACT_CHANGE", "public-api", "orders.create")
	f.Fuzz(func(t *testing.T, kind, ep, op string) {
		diff := contracts.DiffResult{
			Validity: "VALID",
			Changes: []contracts.ChangeEvent{{
				ChangeID:     "chg-0001",
				Kind:         kind,
				EntrypointID: ep,
				OperationID:  op,
				ContractPath: "test",
			}},
		}
		res := Evaluate(diff, BuiltinDefaultPolicy(), "builtin")
		if kind == "UNCLASSIFIED_CONTRACT_CHANGE" && res.Decision != DecisionInvalid {
			t.Fatalf("UNCLASSIFIED_CONTRACT_CHANGE must yield INVALID, got %s", res.Decision)
		}
	})
}

func TestAuditP0d2_PrivacyAndFullPolicyProtection(t *testing.T) {
	// §3.1: Sensitive -> unknown triggers BLOCK
	chSensToUnknown := contracts.ChangeEvent{
		ChangeID:     "chg-priv-1",
		Kind:         "SENSITIVE_CLASSIFICATION_CHANGED",
		EntrypointID: "public-api",
		OperationID:  "orders.create",
		ContractPath: "input.body.ssn.privacy",
		Before:       schema.PrivacySensitive,
		After:        schema.PrivacyClass("unknown"),
	}
	res1 := Evaluate(contracts.DiffResult{Validity: "VALID", Changes: []contracts.ChangeEvent{chSensToUnknown}}, BuiltinDefaultPolicy(), "builtin")
	if res1.Decision != DecisionBlock {
		t.Fatalf("expected Sensitive -> unknown to yield BLOCK, got %s", res1.Decision)
	}

	// §3.1: New field lacking privacy classification yields REVIEW
	chNewUnclassified := contracts.ChangeEvent{
		ChangeID:     "chg-priv-2",
		Kind:         "FIELD_ADDED",
		EntrypointID: "public-api",
		OperationID:  "orders.create",
		ContractPath: "input.body.taxId",
		After:        schema.FieldSchema{Name: "taxId", WireFormat: schema.WireString, Privacy: ""},
		Compatibility: contracts.DirectionalCompatibility{
			OldClientToNewServer: contracts.CompatCompatible,
			NewClientToOldServer: contracts.CompatCompatible,
		},
	}
	res2 := Evaluate(contracts.DiffResult{Validity: "VALID", Changes: []contracts.ChangeEvent{chNewUnclassified}}, BuiltinDefaultPolicy(), "builtin")
	if res2.Decision != DecisionReview {
		t.Fatalf("expected unclassified new field to yield REVIEW, got %s", res2.Decision)
	}

	// §3.4: PolicyDigest binds PrivilegedApprovers and RequiredVerifications
	p1 := BuiltinDefaultPolicy()
	p2 := BuiltinDefaultPolicy()
	p2.PrivilegedApprovers = []PrivilegedApprover{{UserID: 42, Login: "alice", Role: "security"}}
	if ComputePolicyDigest(p1) == ComputePolicyDigest(p2) {
		t.Fatal("expected PolicyDigest to change when PrivilegedApprovers changes")
	}
	p3 := BuiltinDefaultPolicy()
	p3.RequiredVerifications = []string{"runtime_registry_parity"}
	if ComputePolicyDigest(p1) == ComputePolicyDigest(p3) {
		t.Fatal("expected PolicyDigest to change when RequiredVerifications changes")
	}
}

func TestH05_DirectionalOutputCompatibility(t *testing.T) {
	app := makeApp("public-api", 48)
	base := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders/{id}", 200, "public", "", nil, []schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
		}),
	})

	// 1. Adding required (non-omitzero) output field: NewClientToOldServer MUST be BREAKING,
	// and AllowUnknownOutputFields MUST NOT relax NewClientToOldServer to COMPATIBLE.
	candReq := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders/{id}", 200, "public", "", nil, []schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
			{Name: "total", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireInt32, Privacy: schema.PrivacyNonSensitive},
		}),
	})
	diffReq := contracts.DiffSnapshotSets(base, candReq)
	if diffReq.Compatibility.OldClientToNewServer != contracts.CompatPotentiallyBreaking ||
		diffReq.Compatibility.NewClientToOldServer != contracts.CompatBreaking {
		t.Fatalf("unexpected directional compat for required output add: %+v", diffReq.Compatibility)
	}
	cfgAllowUnknown := BuiltinDefaultPolicy()
	cfgAllowUnknown.CompatibilityAssumptions.AllowUnknownOutputFields = true
	resReq := Evaluate(diffReq, cfgAllowUnknown, "file")
	if resReq.Decision != DecisionReview {
		t.Fatalf("AllowUnknownOutputFields must still REVIEW required output add (NewClientToOldServer=BREAKING), got %s", resReq.Decision)
	}
	if len(resReq.Findings) == 0 || resReq.Findings[0].Compatibility.NewClientToOldServer != contracts.CompatBreaking ||
		resReq.Findings[0].Compatibility.OldClientToNewServer != contracts.CompatCompatible {
		t.Fatalf("expected Old->New=COMPATIBLE and New->Old=BREAKING, got %+v", resReq.Findings)
	}

	// 2. Adding optional (omitzero) output field with AllowUnknownOutputFields=true ->
	// Compatibility axis is INFO/PASS, while Privacy axis still requires REVIEW (PRIV-004, A01).
	candOpt := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders/{id}", 200, "public", "", nil, []schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
			{Name: "note", Source: schema.SourceOutput, OutputOmission: schema.OmitOmitzero, OutputNullable: true, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
		}),
	})
	diffOpt := contracts.DiffSnapshotSets(base, candOpt)
	if diffOpt.Compatibility.NewClientToOldServer != contracts.CompatCompatible {
		t.Fatalf("expected NewClientToOldServer=COMPATIBLE for omitzero output add, got %+v", diffOpt.Compatibility)
	}
	resOpt := Evaluate(diffOpt, cfgAllowUnknown, "file")
	if resOpt.Axes.Compatibility != DecisionInfo || resOpt.Axes.Privacy != DecisionReview || resOpt.Decision != DecisionReview {
		t.Fatalf("expected Compatibility=INFO and Privacy=REVIEW for omitzero non_sensitive output add, got axes=%+v decision=%s", resOpt.Axes, resOpt.Decision)
	}
}
