package ratchet

import (
	"bytes"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/goort-dev/goort/internal/schema"
)

var validOperationIDRe = regexp.MustCompile(`^[a-z0-9]+(\.[a-z0-9_]+)*$`)

// Diagnostic represents a structured Contract Ratchet evaluation finding.
type Diagnostic struct {
	RuleID      string `json:"ruleId"`
	Level       string `json:"level"` // INFO, REVIEW, BLOCK, ERROR
	Axis        string `json:"axis"`  // security, compatibility, privacy, reliability
	OperationID string `json:"operationId"`
	Message     string `json:"message"`
	Evidence    string `json:"evidence"`   // PROVEN
	NextAction  string `json:"nextAction"` // NONE, FIX, ESCALATE_TO_HUMAN
}

// Report summarizes the 3-way comparison between base, AGC-generated, and committed snapshots.
type Report struct {
	Decision    string       `json:"decision"` // PASS, BLOCK, ERROR
	NextAction  string       `json:"nextAction"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

// WriteSnapshots writes each operation in g to dir/<operation_id>.json deterministically.
func WriteSnapshots(dir string, g schema.Graph) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, op := range g.Operations {
		if !validOperationIDRe.MatchString(op.ID) {
			return fmt.Errorf("ratchet: invalid operation ID %q", op.ID)
		}
		b, err := schema.CanonicalJSON(op)
		if err != nil {
			return err
		}
		target := filepath.Join(dir, op.ID+".json")
		if err := os.WriteFile(target, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// LoadSnapshots reads all *.json operation snapshots from dir.
func LoadSnapshots(dir string) (map[string]schema.Operation, map[string][]byte, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	ops := make(map[string]schema.Operation)
	raws := make(map[string][]byte)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		id := strings.TrimSuffix(entry.Name(), ".json")
		if !validOperationIDRe.MatchString(id) {
			return nil, nil, fmt.Errorf("ratchet: invalid snapshot filename %q", entry.Name())
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return nil, nil, err
		}
		var op schema.Operation
		if err := jsonv2.Unmarshal(data, &op); err != nil {
			return nil, nil, fmt.Errorf("ratchet: invalid snapshot %s: %w", entry.Name(), err)
		}
		if op.ID != id {
			return nil, nil, fmt.Errorf("ratchet: snapshot filename %q mismatches operation ID %q", entry.Name(), op.ID)
		}
		ops[id] = op
		raws[id] = data
	}
	return ops, raws, nil
}

// EvaluateThreeWay performs RFC v1.1 §6.4 3-way comparison:
// 1. protected base snapshots
// 2. AGC-generated graph from candidate Go code
// 3. committed candidate snapshots
func EvaluateThreeWay(baseDir string, generated schema.Graph, committedDir string) Report {
	var diags []Diagnostic

	baseOps, _, err := LoadSnapshots(baseDir)
	if err != nil {
		return Report{
			Decision:   "ERROR",
			NextAction: "ESCALATE_TO_HUMAN",
			Diagnostics: []Diagnostic{{
				RuleID:     "goort-RATCHET-ERR",
				Level:      "ERROR",
				Axis:       "compatibility",
				Message:    fmt.Sprintf("failed to load base snapshots: %v", err),
				Evidence:   "PROVEN",
				NextAction: "ESCALATE_TO_HUMAN",
			}},
		}
	}

	committedOps, committedRaw, err := LoadSnapshots(committedDir)
	if err != nil {
		return Report{
			Decision:   "ERROR",
			NextAction: "ESCALATE_TO_HUMAN",
			Diagnostics: []Diagnostic{{
				RuleID:     "goort-RATCHET-ERR",
				Level:      "ERROR",
				Axis:       "compatibility",
				Message:    fmt.Sprintf("failed to load committed snapshots: %v", err),
				Evidence:   "PROVEN",
				NextAction: "ESCALATE_TO_HUMAN",
			}},
		}
	}

	genOps := make(map[string]schema.Operation, len(generated.Operations))
	for _, op := range generated.Operations {
		genOps[op.ID] = op
	}

	// Step A: Compare generated (2) vs committed (3) to detect manual snapshot tampering.
	for id, genOp := range genOps {
		genBytes, err := schema.CanonicalJSON(genOp)
		if err != nil {
			diags = append(diags, Diagnostic{
				RuleID: "goort-RATCHET-ERR", Level: "ERROR", Axis: "compatibility", OperationID: id,
				Message: err.Error(), Evidence: "PROVEN", NextAction: "ESCALATE_TO_HUMAN",
			})
			continue
		}
		commBytes, ok := committedRaw[id]
		if !ok || !bytes.Equal(genBytes, commBytes) {
			diags = append(diags, Diagnostic{
				RuleID:      "goort-SNAP-001",
				Level:       "BLOCK",
				Axis:        "compatibility",
				OperationID: id,
				Message:     "Committed snapshot does not match AGC-generated contract (possible manual tampering or stale snapshot).",
				Evidence:    "PROVEN",
				NextAction:  "ESCALATE_TO_HUMAN",
			})
		}
	}
	for id := range committedOps {
		if _, ok := genOps[id]; !ok {
			diags = append(diags, Diagnostic{
				RuleID:      "goort-SNAP-002",
				Level:       "BLOCK",
				Axis:        "compatibility",
				OperationID: id,
				Message:     "Committed snapshot contains operation absent from AGC-generated graph.",
				Evidence:    "PROVEN",
				NextAction:  "ESCALATE_TO_HUMAN",
			})
		}
	}

	// Step B: Compare base (1) vs generated (2) for security downgrades and breaking schema changes.
	for id, baseOp := range baseOps {
		genOp, exists := genOps[id]
		if !exists {
			diags = append(diags, Diagnostic{
				RuleID:      "goort-COMPAT-001",
				Level:       "BLOCK",
				Axis:        "compatibility",
				OperationID: id,
				Message:     "Previously approved operation was removed.",
				Evidence:    "PROVEN",
				NextAction:  "ESCALATE_TO_HUMAN",
			})
			continue
		}

		if isAccessDowngrade(baseOp.Access, genOp.Access) {
			diags = append(diags, Diagnostic{
				RuleID:      "goort-AUTH-004",
				Level:       "BLOCK",
				Axis:        "security",
				OperationID: id,
				Message:     fmt.Sprintf("Access level/permission downgraded from (%s, %q) to (%s, %q).", baseOp.Access.Level, baseOp.Access.Permission, genOp.Access.Level, genOp.Access.Permission),
				Evidence:    "PROVEN",
				NextAction:  "ESCALATE_TO_HUMAN",
			})
		}

		if msg := detectFieldDeletionOrBreakingChange(baseOp, genOp); msg != "" {
			diags = append(diags, Diagnostic{
				RuleID:      "goort-COMPAT-002",
				Level:       "BLOCK",
				Axis:        "compatibility",
				OperationID: id,
				Message:     msg,
				Evidence:    "PROVEN",
				NextAction:  "ESCALATE_TO_HUMAN",
			})
		}
	}

	slices.SortFunc(diags, func(a, b Diagnostic) int {
		if a.OperationID != b.OperationID {
			return strings.Compare(a.OperationID, b.OperationID)
		}
		return strings.Compare(a.RuleID, b.RuleID)
	})

	decision := "PASS"
	nextAction := "NONE"
	for _, d := range diags {
		if d.Level == "ERROR" {
			decision = "ERROR"
			nextAction = "ESCALATE_TO_HUMAN"
			break
		}
		if d.Level == "BLOCK" {
			decision = "BLOCK"
			nextAction = "ESCALATE_TO_HUMAN"
		}
	}

	return Report{
		Decision:    decision,
		NextAction:  nextAction,
		Diagnostics: diags,
	}
}

func accessRank(level string) int {
	switch level {
	case "public":
		return 0
	case "auth":
		return 1
	case "tenant":
		return 2
	default:
		return -1
	}
}

func isAccessDowngrade(before, after schema.AccessSpec) bool {
	if accessRank(after.Level) < accessRank(before.Level) {
		return true
	}
	if before.Permission != "" && after.Permission != before.Permission {
		return true
	}
	return false
}

func detectFieldDeletionOrBreakingChange(before, after schema.Operation) string {
	if before.Method != after.Method || before.Path != after.Path {
		return fmt.Sprintf("Method/path changed from %s %s to %s %s.", before.Method, before.Path, after.Method, after.Path)
	}
	if msg := checkRemovedOrChangedFields("input.body", before.Input.Body, after.Input.Body); msg != "" {
		return msg
	}
	if msg := checkRemovedOrChangedFields("output", before.Output, after.Output); msg != "" {
		return msg
	}
	return ""
}

func checkRemovedOrChangedFields(section string, before, after []schema.FieldSchema) string {
	afterMap := make(map[string]schema.FieldSchema, len(after))
	for _, f := range after {
		afterMap[f.WireName] = f
	}
	for _, bf := range before {
		af, ok := afterMap[bf.WireName]
		if !ok {
			return fmt.Sprintf("Field %s.%s was removed.", section, bf.WireName)
		}
		if bf.Type != af.Type || bf.Nullable != af.Nullable || bf.StringEncoded != af.StringEncoded {
			return fmt.Sprintf("Field %s.%s wire type changed.", section, bf.WireName)
		}
	}
	return ""
}
