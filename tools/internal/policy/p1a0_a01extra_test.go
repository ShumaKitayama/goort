package policy

import (
	"testing"

	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

func TestP1a0_G01_G02_G03_StructuralPrivacyAndDeterminism(t *testing.T) {
	// G01: scalar -> slice of unclassified struct via Fresh AGC -> Snapshot -> Diff -> Policy
	baseSrc := `
type In struct {
	Body struct {
		Items string ` + "`json:\"items\" goort:\"non_sensitive\"`" + `
	}
}
func Post(context.Context, In) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "g01-app"},
		g.PublicPost(g.PublicSpec{ID: "g01.post", Path: "/g01", Status: http.StatusOK}, Post),
	)
}
`
	candUnclassifiedSlice := `
type Item struct {
	Secret string ` + "`json:\"secret\"`" + `
}
type In struct {
	Body struct {
		Items []Item ` + "`json:\"items\" goort:\"non_sensitive\"`" + `
	}
}
func Post(context.Context, In) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "g01-app"},
		g.PublicPost(g.PublicSpec{ID: "g01.post", Path: "/g01", Status: http.StatusOK}, Post),
	)
}
`
	res := privEvaluate(t, baseSrc, candUnclassifiedSlice)
	// Must preserve compatibility BLOCK AND independently report GOORT-RATCHET-PRIV-003 for items.element.children.secret
	if res.Decision != DecisionBlock {
		t.Fatalf("P1a0-G01: expected DecisionBlock, got %s", res.Decision)
	}
	if findFinding(res, "GOORT-RATCHET-COMP-001", "input.body.items") == nil {
		t.Fatalf("P1a0-G01: expected GOORT-RATCHET-COMP-001 on input.body.items, got %+v", res.Findings)
	}
	if findFinding(res, "GOORT-RATCHET-PRIV-003", "input.body.items.element.children.secret") == nil {
		t.Fatalf("P1a0-G01: expected GOORT-RATCHET-PRIV-003 on input.body.items.element.children.secret, got %+v", res.Findings)
	}

	// G02: explicit non_sensitive element leaf -> PRIV-004
	candNonSensSlice := `
type Item struct {
	Label string ` + "`json:\"label\" goort:\"non_sensitive\"`" + `
}
type In struct {
	Body struct {
		Items []Item ` + "`json:\"items\" goort:\"non_sensitive\"`" + `
	}
}
func Post(context.Context, In) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "g01-app"},
		g.PublicPost(g.PublicSpec{ID: "g01.post", Path: "/g01", Status: http.StatusOK}, Post),
	)
}
`
	res2 := privEvaluate(t, baseSrc, candNonSensSlice)
	if findFinding(res2, "GOORT-RATCHET-PRIV-004", "input.body.items.element.children.label") == nil {
		t.Fatalf("P1a0-G02: expected GOORT-RATCHET-PRIV-004, got %+v", res2.Findings)
	}

	// G03: repeated Diff on unchanged snapshots produces 0 findings and identical ChangeSetDigest
	s1 := privSet(t, candUnclassifiedSlice)
	s2 := privSet(t, candUnclassifiedSlice)
	d := contracts.DiffSnapshotSets(s1, s2)
	if d.HasChanges {
		t.Fatalf("P1a0-G03: expected no changes on identical snapshots, got %+v", d.Changes)
	}
	p := Evaluate(d, BuiltinDefaultPolicy(), "builtin")
	if p.Decision != DecisionPass || len(p.Findings) != 0 {
		t.Fatalf("P1a0-G03: expected PASS with 0 findings, got %s %+v", p.Decision, p.Findings)
	}
}
