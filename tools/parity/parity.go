package parity

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"fmt"
	"slices"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

type Status string

const (
	StatusMatch    Status = "MATCH"
	StatusMismatch Status = "MISMATCH"
	StatusUnknown  Status = "UNKNOWN"
	StatusNotRun   Status = "NOT_RUN"
)

// Diff describes a single mismatch between the static AGC Contract Projection
// and the runtime RegistrySnapshot.
type Diff struct {
	OperationID string `json:"operationId,omitzero"`
	Layer       string `json:"layer"`
	Field       string `json:"field"`
	Expected    string `json:"expected"`
	Actual      string `json:"actual"`
}

// Report is the result of a 4-layer Runtime Registry Parity check.
type Report struct {
	Status       Status `json:"status"`
	EntrypointID string `json:"entrypointId"`
	Diffs        []Diff `json:"diffs,omitzero"`
}

// CompareStaticAndRuntime runs Fresh AGC on dir/patterns/buildFlags and compares
// the resulting Contract Projection for entrypointID against runtime snap.
func CompareStaticAndRuntime(dir string, patterns, buildFlags []string, entrypointID string, snap goort.RegistrySnapshot) (Report, error) {
	res := agc.Analyze(dir, patterns, buildFlags)
	if res.LoadErr != nil {
		return Report{Status: StatusNotRun, EntrypointID: entrypointID}, res.LoadErr
	}
	if res.ExitCode() != 0 {
		return Report{Status: StatusNotRun, EntrypointID: entrypointID}, fmt.Errorf("static analysis failed with exit code %d (%d diagnostics)", res.ExitCode(), len(res.Graph.Diagnostics))
	}
	b, err := schema.CanonicalJSON(res.Contract)
	if err != nil {
		return Report{Status: StatusNotRun, EntrypointID: entrypointID}, err
	}
	return CompareContractJSON(b, entrypointID, snap)
}

// CompareContractJSON compares a canonical ContractProjection JSON document
// against a runtime RegistrySnapshot for the given entrypointID.
func CompareContractJSON(contractJSON []byte, entrypointID string, snap goort.RegistrySnapshot) (Report, error) {
	var cp agc.ContractProjection
	if err := jsonv2.Unmarshal(contractJSON, &cp); err != nil {
		return Report{Status: StatusNotRun, EntrypointID: entrypointID}, fmt.Errorf("unmarshal contract projection: %w", err)
	}

	rep := Report{
		Status:       StatusMatch,
		EntrypointID: entrypointID,
	}

	var staticEP *agc.ContractEntrypoint
	for i := range cp.Entrypoints {
		if cp.Entrypoints[i].EntrypointID == entrypointID {
			staticEP = &cp.Entrypoints[i]
			break
		}
	}
	if staticEP == nil {
		rep.Status = StatusMismatch
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "entrypointId",
			Expected: entrypointID,
			Actual:   "<missing in static graph>",
		})
		return rep, nil
	}

	hasUnknown := false
	if staticEP.GlobalConcurrency == nil {
		hasUnknown = true
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "globalConcurrency",
			Expected: "<unknown/dynamic>",
			Actual:   fmt.Sprintf("%d", snap.GlobalConcurrency),
		})
	} else if *staticEP.GlobalConcurrency != snap.GlobalConcurrency {
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "globalConcurrency",
			Expected: fmt.Sprintf("%d", *staticEP.GlobalConcurrency),
			Actual:   fmt.Sprintf("%d", snap.GlobalConcurrency),
		})
	}
	if staticEP.CSRFContract.Mechanism != snap.CSRF.Mechanism {
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "csrf.mechanism",
			Expected: staticEP.CSRFContract.Mechanism,
			Actual:   snap.CSRF.Mechanism,
		})
	}
	if staticEP.CSRFContract.TrustedOriginsState == "UNKNOWN" || (staticEP.CSRFContract.TrustedOrigins == nil && staticEP.CSRFContract.TrustedOriginsState != "STATIC_EMPTY") {
		hasUnknown = true
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "csrf.trustedOrigins",
			Expected: "<unknown/dynamic>",
			Actual:   fmt.Sprintf("%v", snap.CSRF.TrustedOrigins),
		})
	} else if staticEP.CSRFContract.TrustedOrigins != nil && !slices.Equal(staticEP.CSRFContract.TrustedOrigins, snap.CSRF.TrustedOrigins) {
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "csrf.trustedOrigins",
			Expected: fmt.Sprintf("%v", staticEP.CSRFContract.TrustedOrigins),
			Actual:   fmt.Sprintf("%v", snap.CSRF.TrustedOrigins),
		})
	}
	if staticEP.CSRFContract.BypassPatterns != nil && !slices.Equal(staticEP.CSRFContract.BypassPatterns, snap.CSRF.BypassPatterns) {
		rep.Diffs = append(rep.Diffs, Diff{
			Layer:    "entrypoint",
			Field:    "csrf.bypassPatterns",
			Expected: fmt.Sprintf("%v", staticEP.CSRFContract.BypassPatterns),
			Actual:   fmt.Sprintf("%v", snap.CSRF.BypassPatterns),
		})
	}

	staticOps := make(map[string]agc.ContractOperation)
	for _, op := range cp.Operations {
		if op.EntrypointID == entrypointID {
			staticOps[op.OperationID] = op
		}
	}
	runtimeOps := make(map[string]goort.RegistryOperation, len(snap.Operations))
	for _, op := range snap.Operations {
		runtimeOps[op.ID] = op
	}

	for id, sop := range staticOps {
		rop, ok := runtimeOps[id]
		if !ok {
			rep.Diffs = append(rep.Diffs, Diff{
				OperationID: id,
				Layer:       "registry",
				Field:       "operation",
				Expected:    "registered",
				Actual:      "<missing in runtime>",
			})
			continue
		}
		compareOperation(&rep, sop, rop)
	}
	for id := range runtimeOps {
		if _, ok := staticOps[id]; !ok {
			rep.Diffs = append(rep.Diffs, Diff{
				OperationID: id,
				Layer:       "registry",
				Field:       "operation",
				Expected:    "<absent in static>",
				Actual:      "registered in runtime",
			})
		}
	}

	if len(rep.Diffs) > 0 {
		if !hasNonUnknownDiff(rep.Diffs) && (hasUnknown || hasAnyUnknownDiff(rep.Diffs)) {
			rep.Status = StatusUnknown
		} else {
			rep.Status = StatusMismatch
		}
	}
	return rep, nil
}

func hasAnyUnknownDiff(diffs []Diff) bool {
	for _, d := range diffs {
		if d.Expected == "<unknown/dynamic>" {
			return true
		}
	}
	return false
}

func hasNonUnknownDiff(diffs []Diff) bool {
	for _, d := range diffs {
		if d.Expected != "<unknown/dynamic>" {
			return true
		}
	}
	return false
}

func compareOperation(rep *Report, s agc.ContractOperation, r goort.RegistryOperation) {
	id := s.OperationID
	if s.Method != r.Method {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "route", Field: "method", Expected: s.Method, Actual: r.Method})
	}
	if s.RoutePattern != r.RoutePattern {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "route", Field: "routePattern", Expected: s.RoutePattern, Actual: r.RoutePattern})
	}
	if s.SuccessStatus != r.SuccessStatus {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "route", Field: "successStatus", Expected: fmt.Sprintf("%d", s.SuccessStatus), Actual: fmt.Sprintf("%d", r.SuccessStatus)})
	}
	if s.Access.Level != r.Access.Level {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "access", Field: "level", Expected: s.Access.Level, Actual: r.Access.Level})
	}
	if s.Access.Permission != r.Access.Permission {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "access", Field: "permission", Expected: s.Access.Permission, Actual: r.Access.Permission})
	}
	if s.Reliability.Profile != r.Profile {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "profile", Expected: s.Reliability.Profile, Actual: r.Profile})
	}
	lim := s.Reliability.EffectiveLimits
	switch {
	case lim.DeadlineNs == nil && lim.DeadlineMs == nil:
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.deadline", Expected: "<unknown/dynamic>", Actual: fmt.Sprintf("%dns", r.EffectiveLimits.DeadlineNs)})
	case lim.DeadlineNs != nil && r.EffectiveLimits.DeadlineNs != 0:
		if *lim.DeadlineNs != r.EffectiveLimits.DeadlineNs {
			rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.deadlineNs", Expected: fmt.Sprintf("%d", *lim.DeadlineNs), Actual: fmt.Sprintf("%d", r.EffectiveLimits.DeadlineNs)})
		}
	case lim.DeadlineMs != nil:
		if *lim.DeadlineMs != r.EffectiveLimits.DeadlineMs {
			rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.deadlineMs", Expected: fmt.Sprintf("%d", *lim.DeadlineMs), Actual: fmt.Sprintf("%d", r.EffectiveLimits.DeadlineMs)})
		}
	}
	if lim.MaxBodyBytes == nil {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxBodyBytes", Expected: "<unknown/dynamic>", Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxBodyBytes)})
	} else if *lim.MaxBodyBytes != r.EffectiveLimits.MaxBodyBytes {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxBodyBytes", Expected: fmt.Sprintf("%d", *lim.MaxBodyBytes), Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxBodyBytes)})
	}
	if lim.MaxResponseBytes == nil {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxResponseBytes", Expected: "<unknown/dynamic>", Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxResponseBytes)})
	} else if *lim.MaxResponseBytes != r.EffectiveLimits.MaxResponseBytes {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxResponseBytes", Expected: fmt.Sprintf("%d", *lim.MaxResponseBytes), Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxResponseBytes)})
	}
	if lim.MaxProfileConcurrency == nil {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxProfileConcurrency", Expected: "<unknown/dynamic>", Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxProfileConcurrency)})
	} else if *lim.MaxProfileConcurrency != r.EffectiveLimits.MaxProfileConcurrency {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxProfileConcurrency", Expected: fmt.Sprintf("%d", *lim.MaxProfileConcurrency), Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxProfileConcurrency)})
	}
	if lim.MaxGlobalConcurrency == nil {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxGlobalConcurrency", Expected: "<unknown/dynamic>", Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxGlobalConcurrency)})
	} else if *lim.MaxGlobalConcurrency != r.EffectiveLimits.MaxGlobalConcurrency {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "reliability", Field: "effectiveLimits.maxGlobalConcurrency", Expected: fmt.Sprintf("%d", *lim.MaxGlobalConcurrency), Actual: fmt.Sprintf("%d", r.EffectiveLimits.MaxGlobalConcurrency)})
	}

	sInJSON, _ := schema.CanonicalJSON(s.InputSchema)
	if !bytes.Equal(sInJSON, r.InputSchemaJSON) {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "schema", Field: "inputSchema", Expected: string(sInJSON), Actual: string(r.InputSchemaJSON)})
	}
	sOutJSON, _ := schema.CanonicalJSON(s.OutputSchema)
	if !bytes.Equal(sOutJSON, r.OutputSchemaJSON) {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "schema", Field: "outputSchema", Expected: string(sOutJSON), Actual: string(r.OutputSchemaJSON)})
	}

	sErrJSON, _ := schema.CanonicalJSON(s.ErrorSpecs)
	rErrs := make([]agc.ErrorContract, len(r.ErrorSpecs))
	for i, e := range r.ErrorSpecs {
		rErrs[i] = agc.ErrorContract{Code: string(e.Code), Status: e.Status, Type: e.Type, Title: e.Title}
	}
	rErrJSON, _ := schema.CanonicalJSON(rErrs)
	if !bytes.Equal(sErrJSON, rErrJSON) {
		rep.Diffs = append(rep.Diffs, Diff{OperationID: id, Layer: "errors", Field: "errorSpecs", Expected: string(sErrJSON), Actual: string(rErrJSON)})
	}

	if !slices.Equal(s.Privacy.SensitiveInputFields, r.SensitiveInputFields) {
		rep.Diffs = append(rep.Diffs, Diff{
			OperationID: id, Layer: "privacy", Field: "sensitiveInputFields",
			Expected: fmt.Sprintf("%v", s.Privacy.SensitiveInputFields),
			Actual:   fmt.Sprintf("%v", r.SensitiveInputFields),
		})
	}
}
