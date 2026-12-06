package contracts

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// ChangeEvent represents a single typed semantic difference between Baseline and Candidate contracts.
type ChangeEvent struct {
	ChangeID      string                   `json:"changeId"`
	Kind          string                   `json:"kind"`
	EntrypointID  string                   `json:"entrypointId"`
	OperationID   string                   `json:"operationId,omitempty"`
	ContractPath  string                   `json:"contractPath"`
	Before        any                      `json:"before,omitempty"`
	After         any                      `json:"after,omitempty"`
	Compatibility DirectionalCompatibility `json:"compatibility"`
	Evidence      agc.Evidence             `json:"evidence"`
}

// DiffResult is the complete semantic diff output (with PolicyEvaluation strictly NOT_RUN in P0d-1).
type DiffResult struct {
	Validity         string                   `json:"validity"`
	BaselineDigest   string                   `json:"baselineDigest"`
	CandidateDigest  string                   `json:"candidateDigest"`
	ChangeSetDigest  string                   `json:"changeSetDigest"`
	HasChanges       bool                     `json:"hasChanges"`
	Compatibility    DirectionalCompatibility `json:"compatibility"`
	PolicyEvaluation string                   `json:"policyEvaluation"`
	Changes          []ChangeEvent            `json:"changes"`
	RenameCandidates []RenameCandidate        `json:"renameCandidates"`
}

// DiffSnapshotSets computes deterministic semantic change events and directional compatibility.
func DiffSnapshotSets(base, cand SnapshotSet) DiffResult {
	var changes []ChangeEvent

	// 1. Compare Apps (_app.json)
	baseApps := make(map[string]AppSnapshotEnvelope, len(base.Apps))
	for _, a := range base.Apps {
		baseApps[a.EntrypointID] = a
	}
	candApps := make(map[string]AppSnapshotEnvelope, len(cand.Apps))
	for _, a := range cand.Apps {
		candApps[a.EntrypointID] = a
	}

	for id, ba := range baseApps {
		ca, ok := candApps[id]
		if !ok {
			changes = append(changes, newChange("APP_REMOVED", id, "", "app", ba.Contract, nil,
				DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}))
			continue
		}
		if ba.ContractDigest != ca.ContractDigest {
			appEvs := diffAppContracts(ba.Contract, ca.Contract)
			if len(appEvs) == 0 {
				appEvs = append(appEvs, newChange("UNCLASSIFIED_CONTRACT_CHANGE", id, "", "app", ba.ContractDigest, ca.ContractDigest,
					DirectionalCompatibility{OldClientToNewServer: CompatUnknown, NewClientToOldServer: CompatUnknown}))
			}
			changes = append(changes, appEvs...)
		}
	}
	for id, ca := range candApps {
		if _, ok := baseApps[id]; !ok {
			changes = append(changes, newChange("APP_ADDED", id, "", "app", nil, ca.Contract,
				DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatCompatible}))
		}
	}

	// 2. Compare Operations
	type opKey struct{ ep, op string }
	baseOps := make(map[opKey]OperationSnapshotEnvelope, len(base.Operations))
	for _, o := range base.Operations {
		baseOps[opKey{o.EntrypointID, o.OperationID}] = o
	}
	candOps := make(map[opKey]OperationSnapshotEnvelope, len(cand.Operations))
	for _, o := range cand.Operations {
		candOps[opKey{o.EntrypointID, o.OperationID}] = o
	}

	var removedOps []agc.ContractOperation
	var addedOps []agc.ContractOperation

	for k, bo := range baseOps {
		co, ok := candOps[k]
		if !ok {
			removedOps = append(removedOps, bo.Contract)
			changes = append(changes, newChange("OPERATION_REMOVED", k.ep, k.op, "operation", bo.ContractDigest, nil,
				DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}))
			continue
		}
		if bo.ContractDigest != co.ContractDigest {
			opEvs := diffOperationContracts(bo.Contract, co.Contract)
			if len(opEvs) == 0 {
				opEvs = append(opEvs, newChange("UNCLASSIFIED_CONTRACT_CHANGE", k.ep, k.op, "operation", bo.ContractDigest, co.ContractDigest,
					DirectionalCompatibility{OldClientToNewServer: CompatUnknown, NewClientToOldServer: CompatUnknown}))
			}
			changes = append(changes, opEvs...)
		}
	}
	for k, co := range candOps {
		if _, ok := baseOps[k]; !ok {
			addedOps = append(addedOps, co.Contract)
			changes = append(changes, newChange("OPERATION_ADDED", k.ep, k.op, "operation", nil, co.ContractDigest,
				DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatBreaking}))
			changes = append(changes, emitAddedOperationFields(k.ep, k.op, co.Contract)...)
		}
	}

	// Sort changes deterministically and assign stable ChangeIDs.
	slices.SortFunc(changes, func(a, b ChangeEvent) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.OperationID, b.OperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.ContractPath, b.ContractPath); c != 0 {
			return c
		}
		return strings.Compare(a.Kind, b.Kind)
	})
	for i := range changes {
		changes[i].ChangeID = fmt.Sprintf("chg-%04d", i+1)
	}
	if changes == nil {
		changes = []ChangeEvent{}
	}

	renames := DetectRenameCandidates(removedOps, addedOps)

	compats := make([]DirectionalCompatibility, 0, len(changes))
	for _, c := range changes {
		compats = append(compats, c.Compatibility)
	}
	overall := CombineCompatibility(compats)

	res := DiffResult{
		Validity:         "VALID",
		BaselineDigest:   base.AggregateDigest,
		CandidateDigest:  cand.AggregateDigest,
		HasChanges:       len(changes) > 0 || base.AggregateDigest != cand.AggregateDigest,
		Compatibility:    overall,
		PolicyEvaluation: "NOT_RUN",
		Changes:          changes,
		RenameCandidates: renames,
	}
	res.ChangeSetDigest = ComputeChangeSetDigest(res)
	return res
}

func newChange(kind, epID, opID, path string, before, after any, compat DirectionalCompatibility) ChangeEvent {
	return ChangeEvent{
		Kind:          kind,
		EntrypointID:  epID,
		OperationID:   opID,
		ContractPath:  path,
		Before:        before,
		After:         after,
		Compatibility: compat,
		Evidence: agc.Evidence{
			Kind:        agc.EvidenceStatic,
			Enforcement: agc.EnforcementUnknown,
			Coverage:    "declared_canonical_contract",
		},
	}
}

func diffAppContracts(oldC, newC agc.ContractEntrypoint) []ChangeEvent {
	var evs []ChangeEvent
	id := oldC.EntrypointID

	if !intPtrEqual(oldC.GlobalConcurrency, newC.GlobalConcurrency) {
		evs = append(evs, newChange("APP_SETTING_CHANGED", id, "", "globalConcurrency", oldC.GlobalConcurrency, newC.GlobalConcurrency,
			DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}))
	}

	csrfOld, _ := CanonicalBytes(oldC.CSRFContract)
	csrfNew, _ := CanonicalBytes(newC.CSRFContract)
	if string(csrfOld) != string(csrfNew) {
		evs = append(evs, newChange("CSRF_CONTRACT_CHANGED", id, "", "csrfContract", oldC.CSRFContract, newC.CSRFContract,
			DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}))
	}
	return evs
}

func diffOperationContracts(oldOp, newOp agc.ContractOperation) []ChangeEvent {
	var evs []ChangeEvent
	ep, op := oldOp.EntrypointID, oldOp.OperationID

	if oldOp.Method != newOp.Method {
		evs = append(evs, newChange("METHOD_CHANGED", ep, op, "method", oldOp.Method, newOp.Method,
			DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatBreaking}))
	}
	if oldOp.RoutePattern != newOp.RoutePattern {
		evs = append(evs, newChange("ROUTE_PATTERN_CHANGED", ep, op, "routePattern", oldOp.RoutePattern, newOp.RoutePattern,
			DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatBreaking}))
	}
	if oldOp.SuccessStatus != newOp.SuccessStatus {
		evs = append(evs, newChange("SUCCESS_STATUS_CHANGED", ep, op, "successStatus", oldOp.SuccessStatus, newOp.SuccessStatus,
			DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking,
				Assumptions: []string{"clients strictly checking exact HTTP status code (e.g. 200 vs 201) may fail"}}))
	}

	// Access & Permission
	if oldOp.Access.Level != newOp.Access.Level {
		compat := DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatPotentiallyBreaking}
		if accessLevelRank(newOp.Access.Level) > accessLevelRank(oldOp.Access.Level) {
			compat = DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatPotentiallyBreaking,
				Assumptions: []string{"old unauthenticated or non-tenant clients are rejected after tightening access level"}}
		}
		evs = append(evs, newChange("ACCESS_MODE_CHANGED", ep, op, "access.level", oldOp.Access.Level, newOp.Access.Level, compat))
	}
	if oldOp.Access.Permission != newOp.Access.Permission {
		evs = append(evs, newChange("PERMISSION_CHANGED", ep, op, "access.permission", oldOp.Access.Permission, newOp.Access.Permission,
			DirectionalCompatibility{OldClientToNewServer: CompatUnknown, NewClientToOldServer: CompatUnknown,
				Assumptions: []string{"permission string inclusion cannot be inferred statically"}}))
	}

	// Privacy
	privOld, _ := CanonicalBytes(oldOp.Privacy)
	privNew, _ := CanonicalBytes(newOp.Privacy)
	if string(privOld) != string(privNew) {
		evs = append(evs, newChange("SENSITIVE_CLASSIFICATION_CHANGED", ep, op, "privacy.sensitiveInputFields", oldOp.Privacy.SensitiveInputFields, newOp.Privacy.SensitiveInputFields,
			DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}))
	}

	// Reliability
	evs = append(evs, diffReliability(ep, op, oldOp.Reliability, newOp.Reliability)...)

	// ErrorSpecs
	evs = append(evs, diffErrorSpecs(ep, op, oldOp.ErrorSpecs, newOp.ErrorSpecs)...)

	// InputSchema (path, query, headers, body)
	evs = append(evs, diffSectionWithCoverage(ep, op, "input.path", oldOp.InputSchema.Path, newOp.InputSchema.Path, func() []ChangeEvent {
		return diffFieldList(ep, op, "input.path", true, oldOp.InputSchema.Path, newOp.InputSchema.Path)
	})...)
	evs = append(evs, diffSectionWithCoverage(ep, op, "input.query", oldOp.InputSchema.Query, newOp.InputSchema.Query, func() []ChangeEvent {
		return diffFieldList(ep, op, "input.query", true, oldOp.InputSchema.Query, newOp.InputSchema.Query)
	})...)
	evs = append(evs, diffSectionWithCoverage(ep, op, "input.headers", oldOp.InputSchema.Headers, newOp.InputSchema.Headers, func() []ChangeEvent {
		return diffFieldList(ep, op, "input.headers", true, oldOp.InputSchema.Headers, newOp.InputSchema.Headers)
	})...)
	evs = append(evs, diffSectionWithCoverage(ep, op, "input.body", oldOp.InputSchema.Body, newOp.InputSchema.Body, func() []ChangeEvent {
		return diffFieldList(ep, op, "input.body", true, oldOp.InputSchema.Body, newOp.InputSchema.Body)
	})...)

	// OutputSchema
	evs = append(evs, diffSectionWithCoverage(ep, op, "output", oldOp.OutputSchema, newOp.OutputSchema, func() []ChangeEvent {
		return diffFieldList(ep, op, "output", false, oldOp.OutputSchema, newOp.OutputSchema)
	})...)

	return evs
}

func diffSectionWithCoverage(ep, op, path string, oldVal, newVal any, fn func() []ChangeEvent) []ChangeEvent {
	ob, _ := CanonicalBytes(oldVal)
	nb, _ := CanonicalBytes(newVal)
	if string(ob) == string(nb) {
		return nil
	}
	sub := fn()
	if len(sub) == 0 {
		return []ChangeEvent{newChange("UNCLASSIFIED_CONTRACT_CHANGE", ep, op, path, oldVal, newVal,
			DirectionalCompatibility{OldClientToNewServer: CompatUnknown, NewClientToOldServer: CompatUnknown})}
	}
	return sub
}

func accessLevelRank(lvl string) int {
	switch lvl {
	case "public":
		return 0
	case "auth":
		return 1
	case "tenant":
		return 2
	default:
		return 1
	}
}

func diffReliability(ep, op string, oldR, newR agc.ReliabilityContract) []ChangeEvent {
	var evs []ChangeEvent
	compat := DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}
	if oldR.Profile != newR.Profile {
		evs = append(evs, newChange("PROFILE_CHANGED", ep, op, "reliability.profile", oldR.Profile, newR.Profile, compat))
	}
	ol, nl := oldR.EffectiveLimits, newR.EffectiveLimits
	if !int64PtrEqual(ol.DeadlineNs, nl.DeadlineNs) || (ol.DeadlineNs == nil && nl.DeadlineNs == nil && !int64PtrEqual(ol.DeadlineMs, nl.DeadlineMs)) {
		beforeDL, afterDL := ol.DeadlineNs, nl.DeadlineNs
		if beforeDL == nil && afterDL == nil {
			beforeDL, afterDL = ol.DeadlineMs, nl.DeadlineMs
		}
		evs = append(evs, newChange("TIMEOUT_CHANGED", ep, op, "reliability.effectiveLimits.deadline", beforeDL, afterDL, compat))
	}
	if !int64PtrEqual(ol.MaxBodyBytes, nl.MaxBodyBytes) {
		evs = append(evs, newChange("REQUEST_LIMIT_CHANGED", ep, op, "reliability.effectiveLimits.maxBodyBytes", ol.MaxBodyBytes, nl.MaxBodyBytes, compat))
	}
	if !int64PtrEqual(ol.MaxResponseBytes, nl.MaxResponseBytes) {
		evs = append(evs, newChange("RESPONSE_LIMIT_CHANGED", ep, op, "reliability.effectiveLimits.maxResponseBytes", ol.MaxResponseBytes, nl.MaxResponseBytes, compat))
	}
	if !intPtrEqual(ol.MaxProfileConcurrency, nl.MaxProfileConcurrency) || !intPtrEqual(ol.MaxGlobalConcurrency, nl.MaxGlobalConcurrency) {
		evs = append(evs, newChange("CONCURRENCY_LIMIT_CHANGED", ep, op, "reliability.effectiveLimits.concurrency",
			map[string]*int{"profile": ol.MaxProfileConcurrency, "global": ol.MaxGlobalConcurrency},
			map[string]*int{"profile": nl.MaxProfileConcurrency, "global": nl.MaxGlobalConcurrency}, compat))
	}
	return evs
}

func diffErrorSpecs(ep, op string, oldE, newE []agc.ErrorContract) []ChangeEvent {
	var evs []ChangeEvent
	om := make(map[string]agc.ErrorContract, len(oldE))
	for _, e := range oldE {
		om[e.Code] = e
	}
	nm := make(map[string]agc.ErrorContract, len(newE))
	for _, e := range newE {
		nm[e.Code] = e
	}
	for code, oe := range om {
		ne, ok := nm[code]
		if !ok {
			evs = append(evs, newChange("ERROR_SPEC_REMOVED", ep, op, "errorSpecs."+code, oe, nil,
				DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatPotentiallyBreaking}))
			continue
		}
		if oe != ne {
			evs = append(evs, newChange("ERROR_SPEC_CHANGED", ep, op, "errorSpecs."+code, oe, ne,
				DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}))
		}
	}
	for code, ne := range nm {
		if _, ok := om[code]; !ok {
			evs = append(evs, newChange("ERROR_SPEC_ADDED", ep, op, "errorSpecs."+code, nil, ne,
				DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatCompatible}))
		}
	}
	return evs
}

func diffFieldList(ep, op, prefix string, isInput bool, oldF, newF []schema.FieldSchema) []ChangeEvent {
	var evs []ChangeEvent
	om := make(map[string]schema.FieldSchema, len(oldF))
	for _, f := range oldF {
		om[f.Name] = f
	}
	nm := make(map[string]schema.FieldSchema, len(newF))
	for _, f := range newF {
		nm[f.Name] = f
	}

	for name, of := range om {
		path := prefix + "." + name
		nf, ok := nm[name]
		if !ok {
			var compat DirectionalCompatibility
			if isInput {
				compat = evalInputFieldRemoved(of)
			} else {
				compat = evalOutputFieldRemoved(of)
			}
			evs = append(evs, newChange("FIELD_REMOVED", ep, op, path, of, nil, compat))
			continue
		}
		evs = append(evs, diffField(ep, op, path, isInput, of, nf)...)
	}
	for name, nf := range nm {
		if _, ok := om[name]; !ok {
			path := prefix + "." + name
			var compat DirectionalCompatibility
			if isInput {
				compat = evalInputFieldAdded(nf)
			} else {
				compat = evalOutputFieldAdded(nf)
			}
			evs = append(evs, newChange("FIELD_ADDED", ep, op, path, nil, nf, compat))
			evs = append(evs, emitNestedAddedFields(ep, op, path, nf, nestedFieldCompat("nested within an added field; compatibility is evaluated at the parent field"))...)
		}
	}
	return evs
}

// nestedFieldCompat is the neutral compatibility attached to FIELD_ADDED events that only exist
// so that every nested field of a newly added Operation/field is individually evaluated
// by the Policy Engine (Privacy coverage). The parent event carries the real compatibility.
func nestedFieldCompat(note string) DirectionalCompatibility {
	return DirectionalCompatibility{
		OldClientToNewServer: CompatCompatible,
		NewClientToOldServer: CompatCompatible,
		Assumptions:          []string{note},
	}
}

// emitNestedAddedFields recursively emits FIELD_ADDED events for every child and slice element of f.
func emitNestedAddedFields(ep, op, path string, f schema.FieldSchema, compat DirectionalCompatibility) []ChangeEvent {
	var evs []ChangeEvent
	for _, ch := range f.Children {
		cp := path + ".children." + ch.Name
		evs = append(evs, newChange("FIELD_ADDED", ep, op, cp, nil, ch, compat))
		evs = append(evs, emitNestedAddedFields(ep, op, cp, ch, compat)...)
	}
	if f.Element != nil {
		ep2 := path + ".element"
		evs = append(evs, newChange("FIELD_ADDED", ep, op, ep2, nil, *f.Element, compat))
		evs = append(evs, emitNestedAddedFields(ep, op, ep2, *f.Element, compat)...)
	}
	return evs
}

// emitAddedOperationFields emits FIELD_ADDED events for every (recursively nested) input and
// output field of a newly added Operation so Privacy and other field-level rules cover the
// entire new contract surface, not merely its digest.
func emitAddedOperationFields(ep, op string, c agc.ContractOperation) []ChangeEvent {
	compat := nestedFieldCompat("field of a newly added operation; operation-level compatibility is evaluated by OPERATION_ADDED")
	var evs []ChangeEvent
	sections := []struct {
		prefix string
		fields []schema.FieldSchema
	}{
		{"input.path", c.InputSchema.Path},
		{"input.query", c.InputSchema.Query},
		{"input.headers", c.InputSchema.Headers},
		{"input.body", c.InputSchema.Body},
		{"output", c.OutputSchema},
	}
	for _, s := range sections {
		for _, f := range s.fields {
			p := s.prefix + "." + f.Name
			evs = append(evs, newChange("FIELD_ADDED", ep, op, p, nil, f, compat))
			evs = append(evs, emitNestedAddedFields(ep, op, p, f, compat)...)
		}
	}
	return evs
}

func diffField(ep, op, path string, isInput bool, of, nf schema.FieldSchema) []ChangeEvent {
	var evs []ChangeEvent

	if of.WireFormat != nf.WireFormat {
		evs = append(evs, newChange("WIRE_FORMAT_CHANGED", ep, op, path+".wireFormat", of.WireFormat, nf.WireFormat,
			DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatBreaking}))
	}

	if isInput {
		if of.InputRequired != nf.InputRequired {
			compat := DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatBreaking}
			if nf.InputRequired {
				compat = DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}
			}
			evs = append(evs, newChange("FIELD_REQUIRED_CHANGED", ep, op, path+".inputRequired", of.InputRequired, nf.InputRequired, compat))
		}
		if of.InputNullable != nf.InputNullable {
			compat := DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatBreaking}
			if !nf.InputNullable {
				compat = DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}
			}
			evs = append(evs, newChange("FIELD_NULLABLE_CHANGED", ep, op, path+".inputNullable", of.InputNullable, nf.InputNullable, compat))
		}
	} else {
		if of.OutputNullable != nf.OutputNullable {
			compat := DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatBreaking}
			if nf.OutputNullable {
				compat = DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}
			}
			evs = append(evs, newChange("FIELD_NULLABLE_CHANGED", ep, op, path+".outputNullable", of.OutputNullable, nf.OutputNullable, compat))
		}
		if of.OutputOmission != nf.OutputOmission {
			compat := DirectionalCompatibility{OldClientToNewServer: CompatCompatible, NewClientToOldServer: CompatBreaking}
			if nf.OutputOmission == schema.OmitOmitzero {
				compat = DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatCompatible}
			}
			evs = append(evs, newChange("FIELD_OMISSION_CHANGED", ep, op, path+".outputOmission", of.OutputOmission, nf.OutputOmission, compat))
		}
	}

	if of.Privacy != nf.Privacy {
		evs = append(evs, newChange("SENSITIVE_CLASSIFICATION_CHANGED", ep, op, path+".privacy", of.Privacy, nf.Privacy,
			DirectionalCompatibility{OldClientToNewServer: CompatPotentiallyBreaking, NewClientToOldServer: CompatPotentiallyBreaking}))
	}

	ocb, _ := CanonicalBytes(of.Constraints)
	ncb, _ := CanonicalBytes(nf.Constraints)
	if string(ocb) != string(ncb) {
		evs = append(evs, newChange("VALIDATION_CONSTRAINT_CHANGED", ep, op, path+".constraints", of.Constraints, nf.Constraints,
			evalConstraintChange(of.Constraints, nf.Constraints, isInput)))
	}

	if len(of.Children) > 0 || len(nf.Children) > 0 {
		evs = append(evs, diffFieldList(ep, op, path+".children", isInput, of.Children, nf.Children)...)
	}
	if of.Element != nil && nf.Element != nil {
		evs = append(evs, diffField(ep, op, path+".element", isInput, *of.Element, *nf.Element)...)
	} else if (of.Element == nil) != (nf.Element == nil) {
		evs = append(evs, newChange("FIELD_TYPE_CHANGED", ep, op, path+".element", of.Element, nf.Element,
			DirectionalCompatibility{OldClientToNewServer: CompatBreaking, NewClientToOldServer: CompatBreaking}))
		if nf.Element != nil {
			compat := nestedFieldCompat("element introduced by structural type change; compatibility is evaluated by FIELD_TYPE_CHANGED")
			evs = append(evs, newChange("FIELD_ADDED", ep, op, path+".element", nil, *nf.Element, compat))
			evs = append(evs, emitNestedAddedFields(ep, op, path+".element", *nf.Element, compat)...)
		}
	}

	if len(evs) == 0 {
		ob, _ := CanonicalBytes(of)
		nb, _ := CanonicalBytes(nf)
		if string(ob) != string(nb) {
			evs = append(evs, newChange("UNCLASSIFIED_CONTRACT_CHANGE", ep, op, path, of, nf,
				DirectionalCompatibility{OldClientToNewServer: CompatUnknown, NewClientToOldServer: CompatUnknown}))
		}
	}

	return evs
}

// ComputeChangeSetDigest computes a direction-sensitive, domain-separated SHA-256 over the DiffResult.
func ComputeChangeSetDigest(res DiffResult) string {
	h := sha256.New()
	writeLenStr(h, ChangeSetDigestVersion)
	writeLenStr(h, DiffEngineVersion)
	writeLenStr(h, res.BaselineDigest)
	writeLenStr(h, res.CandidateDigest)
	writeLenStr(h, string(res.Compatibility.OldClientToNewServer))
	writeLenStr(h, string(res.Compatibility.NewClientToOldServer))
	b, _ := CanonicalBytes(res.Changes)
	writeLenStr(h, string(b))
	rb, _ := CanonicalBytes(res.RenameCandidates)
	writeLenStr(h, string(rb))
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func intPtrEqual(a, b *int) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func int64PtrEqual(a, b *int64) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}
