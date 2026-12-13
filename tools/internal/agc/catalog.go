package agc

import (
	"slices"
	"strings"
)

const RuleSetVersion = "goort.rules/v1"

// RuleSpec is the canonical metadata entry for a GOort static analysis rule.
type RuleSpec struct {
	RuleID             string     `json:"ruleId"`
	Title              string     `json:"title"`
	Axis               string     `json:"axis"`
	DefaultSeverity    Severity   `json:"defaultSeverity"`
	Description        string     `json:"description"`
	Scope              string     `json:"scope"`
	DetectionCondition string     `json:"detectionCondition"`
	Coverage           string     `json:"coverage"`
	KnownLimitations   string     `json:"knownLimitations"`
	SafePattern        string     `json:"safePattern"`
	NextAction         NextAction `json:"nextAction"`
	RelatedDocs        []string   `json:"relatedDocs"`
	SupportedInVet     bool       `json:"supportedInVet"`
}

var ruleCatalog = []RuleSpec{
	{
		RuleID:             "GOORT-AGC-001",
		Title:              "Non-canonical entrypoint or route declaration",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Entrypoints (goort.New) and route builders must use static, canonical Go syntax so AGC can extract complete contracts without executing target code.",
		Scope:              "goort.New calls, Options.AppID, Route provider functions, and route builder Spec literals.",
		DetectionCondition: "Multiple goort.New calls in one function, non-constant Options.AppID/Spec.ID/Spec.Path, control flow or append() inside a Routes provider, or dynamic route slice elements.",
		Coverage:           "entrypoint_resolution, route_slice_resolution, route_spec_fields",
		KnownLimitations:   "Does not evaluate arbitrary helper functions or runtime configuration values.",
		SafePattern:        "Declare one goort.New per constructor function with constant AppID, static []goort.Route literals, and direct goort.Public*/Auth*/Tenant* calls.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/rfc/goort-RFC-v1.1.md", "docs/adr/ADR-023-p0c1-agc-correctness.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGC-002",
		Title:              "Duplicate entrypoint, operationId, or method+path conflict",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Each goort.New entrypoint must have a unique AppID, and within an entrypoint every route must have a unique OperationID and Method+Path pair.",
		Scope:              "All resolved entrypoints and operations across the analyzed workspace.",
		DetectionCondition: "Two goort.New entrypoints share an EntrypointID, or two routes in the same Entrypoint share an OperationID or Method+RoutePattern.",
		Coverage:           "entrypoint_uniqueness, operation_uniqueness, route_pattern_uniqueness",
		KnownLimitations:   "Only checks statically reachable routes under goort.New.",
		SafePattern:        "Assign distinct Options.AppID values per App and distinct Spec.ID and Method+Path combinations per App.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-023-p0c1-agc-correctness.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGC-003",
		Title:              "Unsupported DTO type, tag, or route type arguments",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Route input and output DTOs must conform to GOort's canonical Schema IR types, field tags, and generic type arguments [I, O].",
		Scope:              "Input and Output generic type arguments of canonical goort route builders.",
		DetectionCondition: "Missing generic type arguments [I, O], unsupported Go types (e.g. bare int, float32, map, chan, any), or invalid path/query/header/body/json/goort struct tags.",
		Coverage:           "route_type_args, schema_ir_types_and_tags",
		KnownLimitations:   "Validates statically visible struct fields and exported/tagged schema shapes.",
		SafePattern:        "Use explicit sized integers (int32, int64), string, bool, time.Time, structs, slices, or goort.Sensitive[T] with canonical section structs (Path, Query, Headers, Body).",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-021-p0a-schema-and-binder.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-AUTH-001",
		Title:              "Dynamic or missing authorization permission",
		Axis:               "security",
		DefaultSeverity:    SeverityError,
		Description:        "Auth and Tenant routes must declare a static compile-time constant Permission string in AuthSpec/TenantSpec.",
		Scope:              "goort.Auth* and goort.Tenant* route builder calls.",
		DetectionCondition: "Spec.Permission is empty or not a compile-time string constant.",
		Coverage:           "route_access_permission_declaration",
		KnownLimitations:   "Verifies static permission declaration only; handler-internal business authorization remains UNKNOWN statically.",
		SafePattern:        "Set Permission to a non-empty string constant (e.g. Permission: \"orders:create\") on AuthSpec and TenantSpec.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-022-p0b-security-and-reliability.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-AUTH-002",
		Title:              "Orphan route unreachable from any goort.New entrypoint",
		Axis:               "security",
		DefaultSeverity:    SeverityWarn,
		Description:        "A canonical route builder call exists in the workspace but is not statically reachable from any goort.New entrypoint.",
		Scope:              "All canonical route builder calls across the analyzed workspace.",
		DetectionCondition: "Builder call is not directly passed to goort.New and not returned by a static route provider called by goort.New.",
		Coverage:           "entrypoint_reachability",
		KnownLimitations:   "Cannot detect dynamic registration outside canonical goort.New syntax.",
		SafePattern:        "Register the route in a goort.New entrypoint or remove unused route declarations.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-023-p0c1-agc-correctness.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-PRIV-001",
		Title:              "Sensitive[T] type used in Output DTO",
		Axis:               "privacy",
		DefaultSeverity:    SeverityError,
		Description:        "goort.Sensitive[T] values must never be serialized into HTTP response Output DTOs.",
		Scope:              "Output DTO type O of all canonical goort route builders.",
		DetectionCondition: "Any field (directly or nested) in the Output DTO uses goort.Sensitive[T] or internal/privacy.Sensitive[T].",
		Coverage:           "output_dto_schema_fields",
		KnownLimitations:   "Tracks Sensitive[T] type usage; does not track plain string variables copied from a Sensitive value.",
		SafePattern:        "Remove Sensitive[T] fields from Output DTOs and return only non-sensitive response fields.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-022-p0b-security-and-reliability.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-PRIV-002",
		Title:              "Sensitive[T] type used in non-Body input (path/query/header)",
		Axis:               "privacy",
		DefaultSeverity:    SeverityError,
		Description:        "goort.Sensitive[T] is only permitted in the Body section of an Input DTO, never in Path, Query, or Headers (which are logged in URLs/proxies).",
		Scope:              "Input DTO type I of all canonical goort route builders.",
		DetectionCondition: "goort.Sensitive[T] appears in Path, Query, or Headers input sections.",
		Coverage:           "input_dto_schema_sections",
		KnownLimitations:   "Tracks declared Input DTO types; does not inspect raw *http.Request reads outside GOort.",
		SafePattern:        "Move Sensitive[T] fields into the Body struct of the Input DTO.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-022-p0b-security-and-reliability.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-PRIV-003",
		Title:              "Sensitive[T] referenced in package importing unsafe",
		Axis:               "privacy",
		DefaultSeverity:    SeverityWarn,
		Description:        "Importing package unsafe in the same package that references Sensitive[T] prevents static verification of memory/value isolation.",
		Scope:              "Package-level imports and type references.",
		DetectionCondition: "Package imports \"unsafe\" and TypesInfo.Uses references goort.Sensitive or privacy.Sensitive.",
		Coverage:           "package_imports_and_type_uses",
		KnownLimitations:   "Package-level check only; does not prove whether unsafe pointers actually touch Sensitive values.",
		SafePattern:        "Remove \"unsafe\" from packages handling Sensitive[T] or isolate low-level unsafe code into a separate package and escalate for security review.",
		NextAction:         ActionEscalateToHuman,
		RelatedDocs:        []string{"docs/adr/ADR-022-p0b-security-and-reliability.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-REL-001",
		Title:              "Direct context.Background() or context.TODO() inside handler",
		Axis:               "reliability",
		DefaultSeverity:    SeverityWarn,
		Description:        "Calling context.Background() or context.TODO() inside a route handler detaches downstream calls from request cancellation and deadlines.",
		Scope:              "Direct AST call expressions inside resolved route handler function bodies.",
		DetectionCondition: "Handler function body directly calls context.Background() or context.TODO().",
		Coverage:           "handler_ast_body_direct_calls",
		KnownLimitations:   "Inspects direct calls in the handler function body; does not trace into arbitrary helper functions.",
		SafePattern:        "Propagate the handler's ctx parameter (context.Context / AuthContext / TenantContext) to downstream calls.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/adr/ADR-022-p0b-security-and-reliability.md"},
		SupportedInVet:     true,
	},
	{
		RuleID:             "GOORT-AGENT-001",
		Title:              "AGENTS.md exceeds the 100-line budget",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Example AGENTS.md must stay thin (<= 100 lines) and link to canonical contracts instead of duplicating schemas or runbooks.",
		Scope:              "Line count of the generated or committed AGENTS.md file.",
		DetectionCondition: "AGENTS.md contains more than the configured maximum line count (default 100).",
		Coverage:           "agent_doc_line_count",
		KnownLimitations:   "Counts newline-delimited lines; does not measure token count.",
		SafePattern:        "Keep AGENTS.md at 100 lines or fewer and regenerate with `goort gen agents`.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/cli/ai-workflow.md", "docs/adr/ADR-039-p1b2b-agent-interface-and-repair-workflow.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGENT-002",
		Title:              "Stale or missing file reference in AGENTS.md",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Markdown links in AGENTS.md must resolve to existing files or directories relative to the AGENTS.md directory.",
		Scope:              "Local relative Markdown links inside AGENTS.md.",
		DetectionCondition: "A local relative Markdown link target does not exist on disk.",
		Coverage:           "agent_doc_markdown_links",
		KnownLimitations:   "Checks local relative paths on disk; external http/https URLs are not fetched.",
		SafePattern:        "Point Markdown links only to existing canonical contracts, directories, or documentation files.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/cli/ai-workflow.md", "docs/adr/ADR-039-p1b2b-agent-interface-and-repair-workflow.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGENT-003",
		Title:              "Unknown goort subcommand or flag in AGENTS.md example command",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Example goort commands in AGENTS.md must use valid subcommands and flags supported by the current CLI.",
		Scope:              "Fenced code block goort invocations in AGENTS.md.",
		DetectionCondition: "An example command references an unknown goort subcommand or unknown flag.",
		Coverage:           "agent_doc_cli_syntax",
		KnownLimitations:   "Parses fenced shell/unlabeled code blocks; does not execute arbitrary shell logic.",
		SafePattern:        "Use canonical goort commands documented in `docs/cli/reference.md` and `goort gen agents`.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/cli/reference.md", "docs/cli/ai-workflow.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGENT-004",
		Title:              "Stale path, entrypoint, operation, or rule target in AGENTS.md command",
		Axis:               "structure",
		DefaultSeverity:    SeverityError,
		Description:        "Paths, entrypoints, operation targets, and rule IDs in AGENTS.md example commands must match the current workspace and Fresh AGC graph.",
		Scope:              "Path flags, --entrypoint, --target, and explain rule IDs in AGENTS.md example commands.",
		DetectionCondition: "A referenced path is missing on disk, or an entrypoint/operation/ruleId does not exist in Fresh AGC or the rule catalog.",
		Coverage:           "agent_doc_command_targets",
		KnownLimitations:   "Validates concrete paths and targets; angle-bracket placeholders such as <ruleId> are skipped.",
		SafePattern:        "Regenerate AGENTS.md with `goort gen agents` after renaming paths, entrypoints, or operations.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/cli/ai-workflow.md", "docs/adr/ADR-039-p1b2b-agent-interface-and-repair-workflow.md"},
		SupportedInVet:     false,
	},
	{
		RuleID:             "GOORT-AGENT-005",
		Title:              "Forbidden self-approval or trust-escalation flag in AGENTS.md",
		Axis:               "security",
		DefaultSeverity:    SeverityError,
		Description:        "AGENTS.md must never instruct agents or scripts to pass self-attested trust, approval, or verification-skipping flags.",
		Scope:              "Fenced code block goort invocations in AGENTS.md.",
		DetectionCondition: "An example command contains --approved, --trusted, --trust-tier, --tier, --skip-required-verification, or --parity-result.",
		Coverage:           "agent_doc_trust_boundary",
		KnownLimitations:   "Checks CLI flags in fenced code blocks; prose is not parsed for arbitrary shell aliases.",
		SafePattern:        "Remove self-approval flags; escalate review-required items to a human reviewer.",
		NextAction:         ActionFix,
		RelatedDocs:        []string{"docs/trust/approval-protocol.md", "docs/cli/ai-workflow.md"},
		SupportedInVet:     false,
	},
}

// AllRules returns a sorted copy of all canonical GOort rules.
func AllRules() []RuleSpec {
	out := make([]RuleSpec, len(ruleCatalog))
	for i, r := range ruleCatalog {
		r.RelatedDocs = slices.Clone(r.RelatedDocs)
		out[i] = r
	}
	slices.SortFunc(out, func(a, b RuleSpec) int {
		return strings.Compare(a.RuleID, b.RuleID)
	})
	return out
}

// LookupRule finds a canonical RuleSpec by ruleId.
func LookupRule(ruleID string) (RuleSpec, bool) {
	for _, r := range ruleCatalog {
		if r.RuleID == ruleID {
			r.RelatedDocs = slices.Clone(r.RelatedDocs)
			return r, true
		}
	}
	return RuleSpec{}, false
}
