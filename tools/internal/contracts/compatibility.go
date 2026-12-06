package contracts

import (
	"github.com/ShumaKitayama/goort/internal/schema"
)

type CompatibilityVerdict string

const (
	CompatCompatible          CompatibilityVerdict = "COMPATIBLE"
	CompatBreaking            CompatibilityVerdict = "BREAKING"
	CompatPotentiallyBreaking CompatibilityVerdict = "POTENTIALLY_BREAKING"
	CompatUnknown             CompatibilityVerdict = "UNKNOWN"
)

// DirectionalCompatibility captures independent forward and backward compatibility.
type DirectionalCompatibility struct {
	OldClientToNewServer CompatibilityVerdict `json:"oldClientToNewServer"`
	NewClientToOldServer CompatibilityVerdict `json:"newClientToOldServer"`
	Assumptions          []string             `json:"assumptions,omitempty"`
}

func verdictRank(v CompatibilityVerdict) int {
	switch v {
	case CompatBreaking:
		return 3
	case CompatUnknown:
		return 2
	case CompatPotentiallyBreaking:
		return 1
	case CompatCompatible:
		return 0
	default:
		return 2
	}
}

func worstVerdict(a, b CompatibilityVerdict) CompatibilityVerdict {
	if verdictRank(a) >= verdictRank(b) {
		return a
	}
	return b
}

// CombineCompatibility aggregates directional compatibility across multiple change events.
func CombineCompatibility(items []DirectionalCompatibility) DirectionalCompatibility {
	if len(items) == 0 {
		return DirectionalCompatibility{
			OldClientToNewServer: CompatCompatible,
			NewClientToOldServer: CompatCompatible,
		}
	}
	res := DirectionalCompatibility{
		OldClientToNewServer: CompatCompatible,
		NewClientToOldServer: CompatCompatible,
	}
	for _, it := range items {
		res.OldClientToNewServer = worstVerdict(res.OldClientToNewServer, it.OldClientToNewServer)
		res.NewClientToOldServer = worstVerdict(res.NewClientToOldServer, it.NewClientToOldServer)
	}
	return res
}

func evalInputFieldAdded(f schema.FieldSchema) DirectionalCompatibility {
	if f.InputRequired {
		return DirectionalCompatibility{
			OldClientToNewServer: CompatBreaking,
			NewClientToOldServer: CompatBreaking,
			Assumptions:          []string{"old client does not send newly required input field"},
		}
	}
	if f.Source == schema.SourceBody {
		return DirectionalCompatibility{
			OldClientToNewServer: CompatCompatible,
			NewClientToOldServer: CompatBreaking,
			Assumptions:          []string{"old server rejects unknown JSON body fields (DisallowUnknownFields)"},
		}
	}
	return DirectionalCompatibility{
		OldClientToNewServer: CompatCompatible,
		NewClientToOldServer: CompatPotentiallyBreaking,
		Assumptions:          []string{"non-body unknown inputs may be ignored or rejected depending on transport/proxy"},
	}
}

func evalInputFieldRemoved(f schema.FieldSchema) DirectionalCompatibility {
	oldToNew := CompatPotentiallyBreaking
	if f.Source == schema.SourceBody {
		oldToNew = CompatBreaking
	}
	newToOld := CompatCompatible
	if f.InputRequired {
		newToOld = CompatBreaking
	}
	return DirectionalCompatibility{
		OldClientToNewServer: oldToNew,
		NewClientToOldServer: newToOld,
		Assumptions:          []string{"body binding rejects unknown fields from old clients"},
	}
}

func evalOutputFieldAdded(f schema.FieldSchema) DirectionalCompatibility {
	newToOld := CompatBreaking
	assumptions := []string{
		"arbitrary old client unknown-field tolerance is not proven before P1a SDK",
	}
	if f.OutputOmission == schema.OmitOmitzero {
		newToOld = CompatCompatible
		assumptions = append(assumptions, "new client already treats omitzero output field as optional")
	} else {
		newToOld = CompatBreaking
		assumptions = append(assumptions, "old server omits required output field expected by new client (nullable value does not permit field omission)")
	}
	return DirectionalCompatibility{
		OldClientToNewServer: CompatPotentiallyBreaking,
		NewClientToOldServer: newToOld,
		Assumptions:          assumptions,
	}
}

func evalOutputFieldRemoved(f schema.FieldSchema) DirectionalCompatibility {
	oldToNew := CompatBreaking
	if f.OutputOmission == schema.OmitOmitzero {
		oldToNew = CompatPotentiallyBreaking
	}
	return DirectionalCompatibility{
		OldClientToNewServer: oldToNew,
		NewClientToOldServer: CompatCompatible,
	}
}

// evalConstraintChange evaluates exact inclusion for Schema IR constraints without float64 precision loss.
// For inputs (isInput=true), widening accepted values is OCNS-compatible and NCOS-breaking.
// For outputs (isInput=false), tightening emitted values is OCNS-compatible and NCOS-breaking (§4.3, R02).
func evalConstraintChange(oldC, newC schema.Constraints, isInput bool) DirectionalCompatibility {
	oldSubsetNew := true
	newSubsetOld := true

	// MinInt (exact int64)
	if !int64LowerSubset(oldC.MinInt, newC.MinInt) {
		oldSubsetNew = false
	}
	if !int64LowerSubset(newC.MinInt, oldC.MinInt) {
		newSubsetOld = false
	}

	// MaxInt (exact int64)
	if !int64UpperSubset(oldC.MaxInt, newC.MaxInt) {
		oldSubsetNew = false
	}
	if !int64UpperSubset(newC.MaxInt, oldC.MaxInt) {
		newSubsetOld = false
	}

	// MinLen (int)
	if !intLowerSubset(oldC.MinLen, newC.MinLen) {
		oldSubsetNew = false
	}
	if !intLowerSubset(newC.MinLen, oldC.MinLen) {
		newSubsetOld = false
	}

	// MaxLen (int)
	if !intUpperSubset(oldC.MaxLen, newC.MaxLen) {
		oldSubsetNew = false
	}
	if !intUpperSubset(newC.MaxLen, oldC.MaxLen) {
		newSubsetOld = false
	}

	// MinFloat / MaxFloat
	if !floatLowerSubset(oldC.MinFloat, newC.MinFloat) {
		oldSubsetNew = false
	}
	if !floatLowerSubset(newC.MinFloat, oldC.MinFloat) {
		newSubsetOld = false
	}
	if !floatUpperSubset(oldC.MaxFloat, newC.MaxFloat) {
		oldSubsetNew = false
	}
	if !floatUpperSubset(newC.MaxFloat, oldC.MaxFloat) {
		newSubsetOld = false
	}

	// UUID / Email (adding format restriction narrows accepted/emitted set)
	if !oldC.UUID && newC.UUID {
		oldSubsetNew = false
	}
	if oldC.UUID && !newC.UUID {
		newSubsetOld = false
	}
	if !oldC.Email && newC.Email {
		oldSubsetNew = false
	}
	if oldC.Email && !newC.Email {
		newSubsetOld = false
	}

	ocnsCompat := oldSubsetNew
	ncosCompat := newSubsetOld
	if !isInput {
		ocnsCompat = newSubsetOld
		ncosCompat = oldSubsetNew
	}

	oldToNew := CompatCompatible
	if !ocnsCompat {
		oldToNew = CompatBreaking
	}
	newToOld := CompatCompatible
	if !ncosCompat {
		newToOld = CompatBreaking
	}
	return DirectionalCompatibility{
		OldClientToNewServer: oldToNew,
		NewClientToOldServer: newToOld,
	}
}

func int64LowerSubset(subMin, supMin *int64) bool {
	if supMin == nil {
		return true // superset has no lower bound
	}
	if subMin == nil {
		return false // subset is unbounded below, superset is bounded
	}
	return *subMin >= *supMin
}

func int64UpperSubset(subMax, supMax *int64) bool {
	if supMax == nil {
		return true
	}
	if subMax == nil {
		return false
	}
	return *subMax <= *supMax
}

func intLowerSubset(subMin, supMin *int) bool {
	if supMin == nil {
		return true
	}
	if subMin == nil {
		return false
	}
	return *subMin >= *supMin
}

func intUpperSubset(subMax, supMax *int) bool {
	if supMax == nil {
		return true
	}
	if subMax == nil {
		return false
	}
	return *subMax <= *supMax
}

func floatLowerSubset(subMin, supMin *float64) bool {
	if supMin == nil {
		return true
	}
	if subMin == nil {
		return false
	}
	return *subMin >= *supMin
}

func floatUpperSubset(subMax, supMax *float64) bool {
	if supMax == nil {
		return true
	}
	if subMax == nil {
		return false
	}
	return *subMax <= *supMax
}
