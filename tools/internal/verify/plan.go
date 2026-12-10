package verify

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"time"
)

var validStageIDs = map[string]bool{
	StageAGCIncremental:          true,
	StageAGCFresh:                true,
	StageStaticDiagnostics:       true,
	StageImpactAnalysis:          true,
	StageContractEvalProvisional: true,
	StageArtifactLocalCheck:      true,
	StageSnapshotCheck:           true,
	StageContractRatchet:         true,
	StageOpenAPIDrift:            true,
	StageOpenAPICompat:           true,
	StageSDKDrift:                true,
	StageGoBuildVetTest:          true,
	StageTypeScriptTypecheck:     true,
	StageRuntimeRegistryParity:   true,
	StageRealHTTPE2E:             true,
	StageIndependentTests:        true,
}

func stageTimeout(req Request, stageID string, fallback time.Duration) time.Duration {
	if req.StageTimeouts != nil {
		if d, ok := req.StageTimeouts[stageID]; ok && d > 0 {
			return d
		}
	}
	if fallback > 0 {
		return fallback
	}
	return DefaultStageTimeout
}

// BuildPlan constructs and validates the deterministic verification plan for req (§6).
func BuildPlan(req Request) (Plan, error) {
	if req.Mode != ModeFast && req.Mode != ModeFull {
		return Plan{}, fmt.Errorf("invalid verification mode %q (expected fast or full)", req.Mode)
	}

	reqSet := make(map[string]bool, len(req.RequireStages))
	for _, id := range req.RequireStages {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !validStageIDs[id] {
			return Plan{}, fmt.Errorf("unknown required stageId %q", id)
		}
		reqSet[id] = true
	}

	exclSet := make(map[string]bool, len(req.ExcludeStages))
	for _, id := range req.ExcludeStages {
		id = strings.TrimSpace(id)
		if id == "" {
			continue
		}
		if !validStageIDs[id] {
			return Plan{}, fmt.Errorf("unknown excluded stageId %q", id)
		}
		exclSet[id] = true
	}

	var stages []StageSpec
	var mandatory []string

	if req.Mode == ModeFast {
		mandatory = []string{StageAGCIncremental, StageStaticDiagnostics, StageImpactAnalysis}
		hasBaseline := strings.TrimSpace(req.BaseContractsDir) != "" || strings.TrimSpace(req.BaseDir) != "" || req.Bootstrap
		hasArtifacts := strings.TrimSpace(req.OpenAPIPath) != "" || strings.TrimSpace(req.SDKDir) != ""

		stages = []StageSpec{
			{
				StageID:       StageAGCIncremental,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{},
				ExecutionMode: ExecIncremental,
				TimeoutDur:    stageTimeout(req, StageAGCIncremental, 20*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageStaticDiagnostics,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{StageAGCIncremental},
				ExecutionMode: ExecIncremental,
				TimeoutDur:    stageTimeout(req, StageStaticDiagnostics, 5*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageImpactAnalysis,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{StageAGCIncremental},
				ExecutionMode: ExecIncremental,
				TimeoutDur:    stageTimeout(req, StageImpactAnalysis, 5*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageContractEvalProvisional,
				Required:      reqSet[StageContractEvalProvisional],
				Applicable:    hasBaseline && !exclSet[StageContractEvalProvisional],
				Dependencies:  []string{StageAGCIncremental},
				ExecutionMode: ExecIncremental,
				TimeoutDur:    stageTimeout(req, StageContractEvalProvisional, 10*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageArtifactLocalCheck,
				Required:      reqSet[StageArtifactLocalCheck],
				Applicable:    hasArtifacts && !exclSet[StageArtifactLocalCheck],
				Dependencies:  []string{StageAGCIncremental},
				ExecutionMode: ExecInternal,
				TimeoutDur:    stageTimeout(req, StageArtifactLocalCheck, 5*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
		}
	} else {
		mandatory = []string{StageAGCFresh, StageStaticDiagnostics, StageSnapshotCheck, StageGoBuildVetTest}
		hasRatchet := strings.TrimSpace(req.BaseContractsDir) != "" || req.Bootstrap || reqSet[StageContractRatchet]
		hasOpenAPIDrift := strings.TrimSpace(req.OpenAPIPath) != "" || reqSet[StageOpenAPIDrift]
		hasOpenAPICompat := strings.TrimSpace(req.BaseDir) != "" || reqSet[StageOpenAPICompat]
		hasSDKDrift := strings.TrimSpace(req.SDKDir) != "" || reqSet[StageSDKDrift]
		hasTSTypecheck := strings.TrimSpace(req.SDKDir) != "" || reqSet[StageTypeScriptTypecheck]
		hasParity := req.ParityCmd != nil || reqSet[StageRuntimeRegistryParity]
		hasE2E := req.E2ECmd != nil || reqSet[StageRealHTTPE2E]
		hasIndep := req.IndependentTestCmd != nil || reqSet[StageIndependentTests]

		stages = []StageSpec{
			{
				StageID:       StageAGCFresh,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{},
				ExecutionMode: ExecFresh,
				TimeoutDur:    stageTimeout(req, StageAGCFresh, 60*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageStaticDiagnostics,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{StageAGCFresh},
				ExecutionMode: ExecFresh,
				TimeoutDur:    stageTimeout(req, StageStaticDiagnostics, 10*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageSnapshotCheck,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{StageAGCFresh},
				ExecutionMode: ExecFresh,
				TimeoutDur:    stageTimeout(req, StageSnapshotCheck, 15*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageContractRatchet,
				Required:      reqSet[StageContractRatchet] || strings.TrimSpace(req.BaseContractsDir) != "" || req.Bootstrap,
				Applicable:    hasRatchet && !exclSet[StageContractRatchet],
				Dependencies:  []string{StageAGCFresh, StageSnapshotCheck},
				ExecutionMode: ExecFresh,
				TimeoutDur:    stageTimeout(req, StageContractRatchet, 30*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageOpenAPIDrift,
				Required:      reqSet[StageOpenAPIDrift] || strings.TrimSpace(req.OpenAPIPath) != "",
				Applicable:    hasOpenAPIDrift && !exclSet[StageOpenAPIDrift],
				Dependencies:  []string{StageAGCFresh, StageStaticDiagnostics},
				ExecutionMode: ExecFresh,
				TimeoutDur:    stageTimeout(req, StageOpenAPIDrift, 30*time.Second),
				TrustBoundary: TrustStaticReadOnly,
			},
			{
				StageID:       StageOpenAPICompat,
				Required:      reqSet[StageOpenAPICompat] || strings.TrimSpace(req.BaseDir) != "",
				Applicable:    hasOpenAPICompat && !exclSet[StageOpenAPICompat],
				Dependencies:  []string{StageAGCFresh, StageStaticDiagnostics},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageOpenAPICompat, 120*time.Second),
				TrustBoundary: TrustPinnedExternal,
			},
			{
				StageID:       StageSDKDrift,
				Required:      reqSet[StageSDKDrift] || strings.TrimSpace(req.SDKDir) != "",
				Applicable:    hasSDKDrift && !exclSet[StageSDKDrift],
				Dependencies:  []string{StageAGCFresh, StageStaticDiagnostics},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageSDKDrift, 120*time.Second),
				TrustBoundary: TrustCandidateCodeExec,
			},
			{
				StageID:       StageGoBuildVetTest,
				Required:      true,
				Applicable:    true,
				Dependencies:  []string{StageAGCFresh},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageGoBuildVetTest, 180*time.Second),
				TrustBoundary: TrustCandidateCodeExec,
			},
			{
				StageID:       StageTypeScriptTypecheck,
				Required:      reqSet[StageTypeScriptTypecheck] || strings.TrimSpace(req.SDKDir) != "",
				Applicable:    hasTSTypecheck && !exclSet[StageTypeScriptTypecheck],
				Dependencies:  []string{StageSDKDrift},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageTypeScriptTypecheck, 60*time.Second),
				TrustBoundary: TrustCandidateCodeExec,
			},
			{
				StageID:       StageRuntimeRegistryParity,
				Required:      reqSet[StageRuntimeRegistryParity],
				Applicable:    hasParity && !exclSet[StageRuntimeRegistryParity],
				Dependencies:  []string{StageGoBuildVetTest},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageRuntimeRegistryParity, 60*time.Second),
				TrustBoundary: TrustCandidateCodeExec,
			},
			{
				StageID:       StageRealHTTPE2E,
				Required:      reqSet[StageRealHTTPE2E],
				Applicable:    hasE2E && !exclSet[StageRealHTTPE2E],
				Dependencies:  []string{StageGoBuildVetTest},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageRealHTTPE2E, 120*time.Second),
				TrustBoundary: TrustCandidateCodeExec,
			},
			{
				StageID:       StageIndependentTests,
				Required:      reqSet[StageIndependentTests],
				Applicable:    hasIndep && !exclSet[StageIndependentTests],
				Dependencies:  []string{StageGoBuildVetTest},
				ExecutionMode: ExecExternal,
				TimeoutDur:    stageTimeout(req, StageIndependentTests, 120*time.Second),
				TrustBoundary: TrustPinnedExternal,
			},
		}
	}

	present := make(map[string]bool, len(stages))
	for _, s := range stages {
		present[s.StageID] = true
	}
	for _, id := range mandatory {
		if exclSet[id] {
			return Plan{}, fmt.Errorf("mandatory stage %q cannot be excluded", id)
		}
	}
	for id := range reqSet {
		if !present[id] {
			return Plan{}, fmt.Errorf("required stage %q is not supported in %s verification mode", id, req.Mode)
		}
		if exclSet[id] {
			return Plan{}, fmt.Errorf("required stage %q cannot be excluded", id)
		}
	}
	for id := range exclSet {
		if !present[id] {
			return Plan{}, fmt.Errorf("excluded stage %q is not supported in %s verification mode", id, req.Mode)
		}
	}

	for i := range stages {
		stages[i].Timeout = stages[i].TimeoutDur.String()
	}

	return ValidatePlan(req.Mode, stages, mandatory)
}

// ValidatePlan validates stage definitions, checks for unknown/duplicate/cyclic dependencies,
// and produces a deterministic topological order and PlanDigest (§6).
func ValidatePlan(mode Mode, stages []StageSpec, mandatory []string) (Plan, error) {
	if mode != ModeFast && mode != ModeFull {
		return Plan{}, fmt.Errorf("invalid plan mode %q", mode)
	}

	byID := make(map[string]StageSpec, len(stages))
	for _, s := range stages {
		if !validStageIDs[s.StageID] {
			return Plan{}, fmt.Errorf("unknown stageId %q", s.StageID)
		}
		if _, dup := byID[s.StageID]; dup {
			return Plan{}, fmt.Errorf("duplicate stageId %q", s.StageID)
		}
		if s.Timeout == "" && s.TimeoutDur > 0 {
			s.Timeout = s.TimeoutDur.String()
		}
		if s.Dependencies == nil {
			s.Dependencies = []string{}
		}
		byID[s.StageID] = s
	}

	for _, m := range mandatory {
		s, ok := byID[m]
		if !ok {
			return Plan{}, fmt.Errorf("mandatory stage %q missing from plan", m)
		}
		if !s.Required || !s.Applicable {
			return Plan{}, fmt.Errorf("mandatory stage %q must be required and applicable", m)
		}
	}

	inDegree := make(map[string]int, len(stages))
	dependents := make(map[string][]string, len(stages))
	for _, s := range stages {
		inDegree[s.StageID] = 0
	}

	for _, s := range stages {
		seenDep := make(map[string]bool, len(s.Dependencies))
		for _, dep := range s.Dependencies {
			if dep == s.StageID {
				return Plan{}, fmt.Errorf("stage %q has self-dependency", s.StageID)
			}
			if _, ok := byID[dep]; !ok {
				return Plan{}, fmt.Errorf("stage %q depends on unknown stage %q", s.StageID, dep)
			}
			if seenDep[dep] {
				continue
			}
			seenDep[dep] = true
			inDegree[s.StageID]++
			dependents[dep] = append(dependents[dep], s.StageID)
		}
	}

	var ready []string
	for id, deg := range inDegree {
		if deg == 0 {
			ready = append(ready, id)
		}
	}
	slices.Sort(ready)

	order := make([]string, 0, len(stages))
	for len(ready) > 0 {
		cur := ready[0]
		ready = ready[1:]
		order = append(order, cur)
		for _, nxt := range dependents[cur] {
			inDegree[nxt]--
			if inDegree[nxt] == 0 {
				ready = append(ready, nxt)
				slices.Sort(ready)
			}
		}
	}

	if len(order) != len(stages) {
		return Plan{}, fmt.Errorf("cyclic dependency detected in verification plan")
	}

	orderedStages := make([]StageSpec, 0, len(order))
	for _, id := range order {
		s := byID[id]
		s.Dependencies = slices.Clone(s.Dependencies)
		slices.Sort(s.Dependencies)
		orderedStages = append(orderedStages, s)
	}
	slices.SortFunc(orderedStages, func(a, b StageSpec) int {
		ia := slices.Index(order, a.StageID)
		ib := slices.Index(order, b.StageID)
		return cmp.Compare(ia, ib)
	})

	plan := Plan{
		Mode:   mode,
		Stages: orderedStages,
		Order:  order,
	}
	raw, err := json.Marshal(plan, json.Deterministic(true))
	if err != nil {
		return Plan{}, fmt.Errorf("marshal plan digest: %w", err)
	}
	sum := sha256.Sum256(raw)
	plan.PlanDigest = "sha256:" + hex.EncodeToString(sum[:])
	return plan, nil
}
