package contracts

import (
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"slices"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// NormalizeAppContract returns a deterministic copy of ContractEntrypoint with normalized slices.
func NormalizeAppContract(ep agc.ContractEntrypoint) agc.ContractEntrypoint {
	out := ep
	if ep.CSRFContract.TrustedOrigins != nil {
		origins := slices.Clone(ep.CSRFContract.TrustedOrigins)
		slices.Sort(origins)
		out.CSRFContract.TrustedOrigins = origins
	}
	if ep.CSRFContract.BypassPatterns == nil {
		out.CSRFContract.BypassPatterns = []string{}
	} else {
		bp := slices.Clone(ep.CSRFContract.BypassPatterns)
		slices.Sort(bp)
		out.CSRFContract.BypassPatterns = bp
	}
	if ep.CSRFContract.Preconditions == nil {
		out.CSRFContract.Preconditions = []string{}
	} else {
		pc := slices.Clone(ep.CSRFContract.Preconditions)
		slices.Sort(pc)
		out.CSRFContract.Preconditions = pc
	}
	return out
}

// NormalizeOperationContract returns a deterministic copy of ContractOperation with non-nil slices.
func NormalizeOperationContract(op agc.ContractOperation) agc.ContractOperation {
	out := op
	if out.OutputSchema == nil {
		out.OutputSchema = []schema.FieldSchema{}
	}
	if out.ErrorSpecs == nil {
		out.ErrorSpecs = []agc.ErrorContract{}
	} else {
		out.ErrorSpecs = slices.Clone(out.ErrorSpecs)
	}
	if out.Privacy.SensitiveInputFields == nil {
		out.Privacy.SensitiveInputFields = []string{}
	} else {
		sf := slices.Clone(out.Privacy.SensitiveInputFields)
		slices.Sort(sf)
		out.Privacy.SensitiveInputFields = sf
	}
	return out
}

// CanonicalBytes produces compact deterministic JSON bytes for Digest computation.
func CanonicalBytes(v any) ([]byte, error) {
	return jsonv2.Marshal(v, jsonv2.Deterministic(true))
}

// FormatSnapshotFile produces deterministic, indented UTF-8 JSON with a single trailing newline.
func FormatSnapshotFile(v any) ([]byte, error) {
	b, err := jsonv2.Marshal(v, jsonv2.Deterministic(true), jsontext.WithIndent("  "))
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
