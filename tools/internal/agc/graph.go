package agc

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
)

const (
	GraphVersion    = "0.1"
	SchemaIRVersion = "goort.schema/v2"
)

type AccessContract struct {
	Level      string `json:"level"`
	Permission string `json:"permission,omitzero"`
}

type ErrorContract struct {
	Code   string `json:"code"`
	Status int    `json:"status"`
	Type   string `json:"type"`
	Title  string `json:"title"`
}

type LimitsContract struct {
	DeadlineMs            *int64 `json:"deadlineMs"`
	DeadlineNs            *int64 `json:"deadlineNs,omitzero"`
	MaxBodyBytes          *int64 `json:"maxBodyBytes"`
	MaxResponseBytes      *int64 `json:"maxResponseBytes"`
	MaxProfileConcurrency *int   `json:"maxProfileConcurrency"`
	MaxGlobalConcurrency  *int   `json:"maxGlobalConcurrency"`
}

type ReliabilityContract struct {
	Profile         string         `json:"profile"`
	EffectiveLimits LimitsContract `json:"effectiveLimits"`
}

type PrivacyContract struct {
	SensitiveInputFields []string `json:"sensitiveInputFields"`
}

// CSRFContract avoids abstract booleans and captures mechanism, static origins, and preconditions.
type CSRFContract struct {
	Mechanism           string   `json:"mechanism"`
	TrustedOrigins      []string `json:"trustedOrigins"`               // nil -> JSON null when dynamic/unknown
	TrustedOriginsState string   `json:"trustedOriginsState,omitzero"` // "STATIC_EMPTY" | "STATIC_NON_EMPTY" | "UNKNOWN"
	BypassPatterns      []string `json:"bypassPatterns"`
	Preconditions       []string `json:"preconditions"`
	Scope               string   `json:"scope"`
}

type ContractEntrypoint struct {
	EntrypointID      string       `json:"entrypointId"`
	GlobalConcurrency *int         `json:"globalConcurrency"`
	CSRFContract      CSRFContract `json:"csrfContract"`
}

type ContractOperation struct {
	EntrypointID  string               `json:"entrypointId"`
	OperationID   string               `json:"operationId"`
	Method        string               `json:"method"`
	RoutePattern  string               `json:"routePattern"`
	SuccessStatus int                  `json:"successStatus"`
	InputSchema   schema.InputSchema   `json:"inputSchema"`
	OutputSchema  []schema.FieldSchema `json:"outputSchema"`
	ErrorSpecs    []ErrorContract      `json:"errorSpecs"`
	Access        AccessContract       `json:"access"`
	Privacy       PrivacyContract      `json:"privacy"`
	Reliability   ReliabilityContract  `json:"reliability"`
}

// ContractProjection contains only semantic contract data (zero file paths, line numbers, or timestamps).
type ContractProjection struct {
	GraphVersion    string               `json:"graphVersion"`
	SchemaIRVersion string               `json:"schemaIRVersion"`
	Entrypoints     []ContractEntrypoint `json:"entrypoints"`
	Operations      []ContractOperation  `json:"operations"`
}

func (c ContractProjection) Digest() (string, error) {
	b, err := schema.CanonicalJSON(c)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

type BuildIdentity struct {
	Patterns   []string `json:"patterns"`
	BuildFlags []string `json:"buildFlags,omitzero"`
}

type StructureEntrypoint struct {
	EntrypointID   string         `json:"entrypointId"`
	ExplicitAppID  bool           `json:"explicitAppId,omitzero"`
	PackagePath    string         `json:"packagePath"`
	FuncName       string         `json:"funcName"`
	SourceLocation SourceLocation `json:"sourceLocation"`
}

type StructureOperation struct {
	EntrypointID   string         `json:"entrypointId"`
	OperationID    string         `json:"operationId"`
	HandlerSymbol  string         `json:"handlerSymbol"`
	SourceLocation SourceLocation `json:"sourceLocation"`
	Dependencies   []string       `json:"dependencies"`
}

type OrphanRoute struct {
	Builder        string         `json:"builder"`
	OperationID    string         `json:"operationId,omitzero"`
	SourceLocation SourceLocation `json:"sourceLocation"`
}

type PackageNode struct {
	PkgPath string   `json:"pkgPath"`
	Imports []string `json:"imports"`
}

type StructureProjection struct {
	GraphVersion  string                `json:"graphVersion"`
	BuildIdentity BuildIdentity         `json:"buildIdentity"`
	Entrypoints   []StructureEntrypoint `json:"entrypoints"`
	Operations    []StructureOperation  `json:"operations"`
	OrphanRoutes  []OrphanRoute         `json:"orphanRoutes"`
	Packages      []PackageNode         `json:"packages"`
}

type ParityRecord struct {
	Status string `json:"status"` // Always "NOT_RUN" in static-only analysis
}

type EvidenceItem struct {
	Subject  string   `json:"subject"`
	Verdict  Verdict  `json:"verdict"`
	Evidence Evidence `json:"evidence"`
	Note     string   `json:"note,omitzero"`
}

type EvidenceProjection struct {
	GraphVersion          string         `json:"graphVersion"`
	Items                 []EvidenceItem `json:"items"`
	RuntimeRegistryParity ParityRecord   `json:"runtimeRegistryParity"`
	Diagnostics           []Diagnostic   `json:"diagnostics"`
}

// CanonicalGraph is the unified internal IR from which all 3 projections are derived.
type CanonicalGraph struct {
	GraphVersion          string
	SchemaIRVersion       string
	BuildIdentity         BuildIdentity
	ContractEntrypoints   []ContractEntrypoint
	ContractOperations    []ContractOperation
	StructureEntrypoints  []StructureEntrypoint
	StructureOperations   []StructureOperation
	OrphanRoutes          []OrphanRoute
	Packages              []PackageNode
	EvidenceItems         []EvidenceItem
	RuntimeRegistryParity ParityRecord
	Diagnostics           []Diagnostic
}

func (g *CanonicalGraph) Finalize() (ContractProjection, StructureProjection, EvidenceProjection) {
	slices.SortFunc(g.ContractEntrypoints, func(a, b ContractEntrypoint) int {
		return strings.Compare(a.EntrypointID, b.EntrypointID)
	})
	slices.SortFunc(g.ContractOperations, func(a, b ContractOperation) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})
	slices.SortFunc(g.StructureEntrypoints, func(a, b StructureEntrypoint) int {
		return strings.Compare(a.EntrypointID, b.EntrypointID)
	})
	slices.SortFunc(g.StructureOperations, func(a, b StructureOperation) int {
		if c := strings.Compare(a.EntrypointID, b.EntrypointID); c != 0 {
			return c
		}
		return strings.Compare(a.OperationID, b.OperationID)
	})
	slices.SortFunc(g.OrphanRoutes, func(a, b OrphanRoute) int {
		if c := strings.Compare(a.SourceLocation.File, b.SourceLocation.File); c != 0 {
			return c
		}
		return a.SourceLocation.Line - b.SourceLocation.Line
	})
	slices.SortFunc(g.Packages, func(a, b PackageNode) int {
		return strings.Compare(a.PkgPath, b.PkgPath)
	})
	slices.SortFunc(g.EvidenceItems, func(a, b EvidenceItem) int {
		return strings.Compare(a.Subject, b.Subject)
	})
	sortDiagnostics(g.Diagnostics)

	// Normalize non-nil empty slices so canonical JSON is always [] rather than null
	// (while leaving CSRFContract.TrustedOrigins nil when unknown/dynamic).
	if g.ContractEntrypoints == nil {
		g.ContractEntrypoints = []ContractEntrypoint{}
	}
	if g.ContractOperations == nil {
		g.ContractOperations = []ContractOperation{}
	}
	if g.StructureEntrypoints == nil {
		g.StructureEntrypoints = []StructureEntrypoint{}
	}
	if g.StructureOperations == nil {
		g.StructureOperations = []StructureOperation{}
	}
	if g.OrphanRoutes == nil {
		g.OrphanRoutes = []OrphanRoute{}
	}
	if g.Packages == nil {
		g.Packages = []PackageNode{}
	}
	if g.EvidenceItems == nil {
		g.EvidenceItems = []EvidenceItem{}
	}
	if g.Diagnostics == nil {
		g.Diagnostics = []Diagnostic{}
	}

	cp := ContractProjection{
		GraphVersion:    g.GraphVersion,
		SchemaIRVersion: g.SchemaIRVersion,
		Entrypoints:     g.ContractEntrypoints,
		Operations:      g.ContractOperations,
	}
	sp := StructureProjection{
		GraphVersion:  g.GraphVersion,
		BuildIdentity: g.BuildIdentity,
		Entrypoints:   g.StructureEntrypoints,
		Operations:    g.StructureOperations,
		OrphanRoutes:  g.OrphanRoutes,
		Packages:      g.Packages,
	}
	ep := EvidenceProjection{
		GraphVersion:          g.GraphVersion,
		Items:                 g.EvidenceItems,
		RuntimeRegistryParity: g.RuntimeRegistryParity,
		Diagnostics:           g.Diagnostics,
	}
	return cp, sp, ep
}
