package contracts

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

const (
	SnapshotSchemaVersion  = "goort.snapshot/v2"
	DiffEngineVersion      = "goort.diff/v1"
	AggregateDigestVersion = "goort.aggregate/v1"
	ChangeSetDigestVersion = "goort.changeset/v1"
	MaxSnapshotFileBytes   = 4 * 1024 * 1024
	MaxSnapshotFiles       = 10000
)

var (
	appIDRegexp = regexp.MustCompile(`^[a-z][a-z0-9-]{1,62}$`)
	opIDRegexp  = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

	windowsReservedNames = map[string]bool{
		"con": true, "prn": true, "aux": true, "nul": true,
		"com1": true, "com2": true, "com3": true, "com4": true,
		"com5": true, "com6": true, "com7": true, "com8": true, "com9": true,
		"lpt1": true, "lpt2": true, "lpt3": true, "lpt4": true,
		"lpt5": true, "lpt6": true, "lpt7": true, "lpt8": true, "lpt9": true,
	}
)

// ValidateAppID validates an explicit AppID against ^[a-z][a-z0-9-]{1,62}$ and filesystem safety rules.
func ValidateAppID(id string) error {
	if !appIDRegexp.MatchString(id) {
		return fmt.Errorf("invalid appId %q: must match ^[a-z][a-z0-9-]{1,62}$", id)
	}
	if windowsReservedNames[id] {
		return fmt.Errorf("invalid appId %q: reserved filesystem name", id)
	}
	return nil
}

// ValidateOperationID validates an OperationID against ^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$ and filesystem safety rules.
func ValidateOperationID(id string) error {
	if !opIDRegexp.MatchString(id) {
		return fmt.Errorf("invalid operationId %q: must match ^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)+$", id)
	}
	if len(id)+len(".json") > 200 {
		return fmt.Errorf("operationId %q exceeds safe filename length", id)
	}
	if id == "_app" || strings.HasPrefix(id, "_app.") {
		return fmt.Errorf("invalid operationId %q: reserved snapshot prefix", id)
	}
	base, _, _ := strings.Cut(id, ".")
	if windowsReservedNames[base] {
		return fmt.Errorf("invalid operationId %q: reserved filesystem base name", id)
	}
	return nil
}

// AppSnapshotEnvelope is the canonical `_app.json` snapshot envelope.
type AppSnapshotEnvelope struct {
	SnapshotSchemaVersion string                 `json:"snapshotSchemaVersion"`
	Kind                  string                 `json:"kind"`
	EntrypointID          string                 `json:"entrypointId"`
	ContractDigest        string                 `json:"contractDigest"`
	Contract              agc.ContractEntrypoint `json:"contract"`
}

// OperationSnapshotEnvelope is the canonical `<operationId>.json` snapshot envelope.
type OperationSnapshotEnvelope struct {
	SnapshotSchemaVersion string                `json:"snapshotSchemaVersion"`
	Kind                  string                `json:"kind"`
	EntrypointID          string                `json:"entrypointId"`
	OperationID           string                `json:"operationId"`
	ContractDigest        string                `json:"contractDigest"`
	Contract              agc.ContractOperation `json:"contract"`
}

// SnapshotSet represents a complete, validated set of App and Operation snapshots.
type SnapshotSet struct {
	Apps              []AppSnapshotEnvelope
	Operations        []OperationSnapshotEnvelope
	AggregateDigest   string
	NonCanonicalFiles []string
}

// BuildSnapshotSet constructs a validated SnapshotSet from a Fresh AGC AnalysisResult.
func BuildSnapshotSet(res agc.AnalysisResult) (SnapshotSet, error) {
	if res.LoadErr != nil {
		return SnapshotSet{}, fmt.Errorf("cannot build snapshots: analysis failed: %w", res.LoadErr)
	}
	if res.HasMandatoryUnknown {
		return SnapshotSet{}, errors.New("cannot build snapshots: analysis has mandatory UNKNOWN items")
	}
	for _, d := range res.Graph.Diagnostics {
		if d.Severity == agc.SeverityError {
			return SnapshotSet{}, fmt.Errorf("cannot build snapshots: AGC error diagnostic %s: %s", d.RuleID, d.Message)
		}
	}

	explicitByID := make(map[string]bool, len(res.Structure.Entrypoints))
	for _, sep := range res.Structure.Entrypoints {
		explicitByID[sep.EntrypointID] = sep.ExplicitAppID
	}

	apps := make([]AppSnapshotEnvelope, 0, len(res.Contract.Entrypoints))
	for _, cep := range res.Contract.Entrypoints {
		if !explicitByID[cep.EntrypointID] {
			return SnapshotSet{}, fmt.Errorf("entrypoint %q lacks explicit Options.AppID; explicit AppID is required for snapshots", cep.EntrypointID)
		}
		if err := ValidateAppID(cep.EntrypointID); err != nil {
			return SnapshotSet{}, err
		}
		norm := NormalizeAppContract(cep)
		if err := ValidateAppSemantics(norm); err != nil {
			return SnapshotSet{}, err
		}
		dig, err := ComputeContractDigest(norm)
		if err != nil {
			return SnapshotSet{}, err
		}
		apps = append(apps, AppSnapshotEnvelope{
			SnapshotSchemaVersion: SnapshotSchemaVersion,
			Kind:                  "app",
			EntrypointID:          norm.EntrypointID,
			ContractDigest:        dig,
			Contract:              norm,
		})
	}

	ops := make([]OperationSnapshotEnvelope, 0, len(res.Contract.Operations))
	for _, cop := range res.Contract.Operations {
		if err := ValidateAppID(cop.EntrypointID); err != nil {
			return SnapshotSet{}, err
		}
		if err := ValidateOperationID(cop.OperationID); err != nil {
			return SnapshotSet{}, err
		}
		norm := NormalizeOperationContract(cop)
		if err := ValidateOperationSemantics(norm); err != nil {
			return SnapshotSet{}, err
		}
		dig, err := ComputeContractDigest(norm)
		if err != nil {
			return SnapshotSet{}, err
		}
		ops = append(ops, OperationSnapshotEnvelope{
			SnapshotSchemaVersion: SnapshotSchemaVersion,
			Kind:                  "operation",
			EntrypointID:          norm.EntrypointID,
			OperationID:           norm.OperationID,
			ContractDigest:        dig,
			Contract:              norm,
		})
	}

	sortSnapshotSlices(apps, ops)
	agg := ComputeAggregateDigest(apps, ops)
	return SnapshotSet{
		Apps:            apps,
		Operations:      ops,
		AggregateDigest: agg,
	}, nil
}

func sortSnapshotSlices(apps []AppSnapshotEnvelope, ops []OperationSnapshotEnvelope) {
	slices.SortFunc(apps, func(a, b AppSnapshotEnvelope) int {
		return strings.Compare(a.EntrypointID, b.EntrypointID)
	})
	slices.SortFunc(ops, func(a, b OperationSnapshotEnvelope) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})
}
