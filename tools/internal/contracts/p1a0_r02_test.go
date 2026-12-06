package contracts_test

import (
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

func makeConstraintSnapshot(minInt int64, isInput bool) contracts.SnapshotSet {
	f := schema.FieldSchema{
		Name:           "qty",
		WireFormat:     schema.WireInt32,
		Privacy:        schema.PrivacyNonSensitive,
		Constraints:    schema.Constraints{MinInt: &minInt},
		OutputOmission: schema.OmitNever,
	}
	var op agc.ContractOperation
	if isInput {
		f.Source = schema.SourceBody
		f.InputRequired = true
		op.InputSchema.Body = []schema.FieldSchema{f}
	} else {
		f.Source = schema.SourceOutput
		op.OutputSchema = []schema.FieldSchema{f}
	}
	op.EntrypointID = "c08-app"
	op.OperationID = "c08.op"
	op.Method = "POST"
	op.RoutePattern = "/c08"
	op.SuccessStatus = 200
	op.Access = agc.AccessContract{Level: "public"}
	op.Reliability.Profile = "InteractiveWrite"

	appDig, _ := contracts.ComputeContractDigest(agc.ContractEntrypoint{EntrypointID: "c08-app"})
	opDig, _ := contracts.ComputeContractDigest(op)
	return contracts.SnapshotSet{
		Apps: []contracts.AppSnapshotEnvelope{{
			SnapshotSchemaVersion: contracts.SnapshotSchemaVersion,
			Kind:                  "app",
			EntrypointID:          "c08-app",
			ContractDigest:        appDig,
			Contract:              agc.ContractEntrypoint{EntrypointID: "c08-app"},
		}},
		Operations: []contracts.OperationSnapshotEnvelope{{
			SnapshotSchemaVersion: contracts.SnapshotSchemaVersion,
			Kind:                  "operation",
			EntrypointID:          "c08-app",
			OperationID:           "c08.op",
			ContractDigest:        opDig,
			Contract:              op,
		}},
	}
}

func TestP1a0_C08_DirectionalConstraintCompatibility(t *testing.T) {
	cases := []struct {
		name     string
		isInput  bool
		oldMin   int64
		newMin   int64
		wantOCNS contracts.CompatibilityVerdict
		wantNCOS contracts.CompatibilityVerdict
	}{
		{"input relax min 1->0", true, 1, 0, contracts.CompatCompatible, contracts.CompatBreaking},
		{"input tighten min 0->1", true, 0, 1, contracts.CompatBreaking, contracts.CompatCompatible},
		{"output relax min 1->0", false, 1, 0, contracts.CompatBreaking, contracts.CompatCompatible},
		{"output tighten min 0->1", false, 0, 1, contracts.CompatCompatible, contracts.CompatBreaking},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := makeConstraintSnapshot(tc.oldMin, tc.isInput)
			cand := makeConstraintSnapshot(tc.newMin, tc.isInput)
			diff := contracts.DiffSnapshotSets(base, cand)
			if diff.Compatibility.OldClientToNewServer != tc.wantOCNS || diff.Compatibility.NewClientToOldServer != tc.wantNCOS {
				t.Fatalf("got OCNS=%s NCOS=%s, want OCNS=%s NCOS=%s",
					diff.Compatibility.OldClientToNewServer, diff.Compatibility.NewClientToOldServer, tc.wantOCNS, tc.wantNCOS)
			}
		})
	}
}

func TestP1a0_C09_MultiConstraintConservativeCompat(t *testing.T) {
	// Tightening minInt AND relaxing maxInt simultaneously is breaking in BOTH directions.
	base := makeConstraintSnapshot(1, true)
	max10 := int64(10)
	base.Operations[0].Contract.InputSchema.Body[0].Constraints.MaxInt = &max10

	cand := makeConstraintSnapshot(2, true)
	max20 := int64(20)
	cand.Operations[0].Contract.InputSchema.Body[0].Constraints.MaxInt = &max20

	diff := contracts.DiffSnapshotSets(base, cand)
	if diff.Compatibility.OldClientToNewServer != contracts.CompatBreaking || diff.Compatibility.NewClientToOldServer != contracts.CompatBreaking {
		t.Fatalf("expected BREAKING/BREAKING for mixed tighten+relax, got %+v", diff.Compatibility)
	}
}
