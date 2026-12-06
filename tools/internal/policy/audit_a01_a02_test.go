package policy

import (
	"testing"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
)

func TestAuditA01_NewNonSensitiveFieldMustRequirePrivacyReview(t *testing.T) {
	cfg := BuiltinDefaultPolicy()
	cfg.CompatibilityAssumptions.AllowUnknownOutputFields = true

	// 1. Existing Operation: adding omitzero non_sensitive output field with AllowUnknownOutputFields=true
	// Before fix: compatibility relaxed OldClientToNewServer -> COMPATIBLE, Privacy returned no finding -> DecisionPass (BYPASS!).
	// After fix: Privacy axis MUST require REVIEW (PRIV-004).
	baseSrc := app("items.create", "/items", baseIn, baseRoute)
	candExisting := `
type In struct {
	Body struct {
		Name string ` + "`json:\"name\" goort:\"non_sensitive\"`" + `
	}
}
type OutExt struct {
	OK    string ` + "`json:\"ok\" goort:\"non_sensitive\"`" + `
	Extra string ` + "`json:\"extra,omitzero\" goort:\"non_sensitive\"`" + `
}
func Handle(context.Context, In) (OutExt, error) { return OutExt{OK: "ok"}, nil }
func NewApp() (*g.App, error) {
	return g.New(g.Options{AppID: "priv-api"},
		` + baseRoute + `,
	)
}
`
	res1 := Evaluate(contracts.DiffSnapshotSets(privSet(t, baseSrc), privSet(t, candExisting)), cfg, "file")
	if res1.Decision == DecisionPass || res1.Axes.Privacy != DecisionReview {
		t.Fatalf("A01: adding non_sensitive field with AllowUnknownOutputFields=true MUST require Privacy REVIEW, got decision=%s privacy=%s findings=%+v",
			res1.Decision, res1.Axes.Privacy, res1.Findings)
	}

	// 2. New Operation with all fields tagged goort:"non_sensitive" (including nested struct, pointer, slice)
	candNewOp := app("", "", baseIn+`
type NestedNS struct {
	Label string `+"`json:\"label\" goort:\"non_sensitive\"`"+`
}
type In2 struct {
	Body struct {
		Title  string    `+"`json:\"title\" goort:\"non_sensitive\"`"+`
		Ptr    *string   `+"`json:\"ptr\" goort:\"non_sensitive\"`"+`
		Tags   []string  `+"`json:\"tags\" goort:\"non_sensitive\"`"+`
		Nested NestedNS  `+"`json:\"nested\"`"+`
	}
}
func Handle2(context.Context, In2) (Out, error) { return Out{OK: "ok"}, nil }`,
		baseRoute+",\n\t\tg.PublicPost(g.PublicSpec{ID: \"items.new\", Path: \"/items/new\", Status: http.StatusCreated}, Handle2)")
	res2 := Evaluate(contracts.DiffSnapshotSets(privSet(t, baseSrc), privSet(t, candNewOp)), cfg, "file")
	if res2.Axes.Privacy != DecisionReview {
		t.Fatalf("A01: new Operation with non_sensitive fields MUST require Privacy REVIEW, got privacy=%s decision=%s", res2.Axes.Privacy, res2.Decision)
	}

	// 3. New App with non_sensitive fields MUST require Privacy REVIEW
	candNewApp := baseSrc + `
type In3 struct {
	Body struct {
		Code string ` + "`json:\"code\" goort:\"non_sensitive\"`" + `
	}
}
func Handle3(context.Context, In3) (Out, error) { return Out{OK: "ok"}, nil }
func NewApp2() (*g.App, error) {
	return g.New(g.Options{AppID: "priv-api-2"},
		g.PublicPost(g.PublicSpec{ID: "other.create", Path: "/other", Status: http.StatusCreated}, Handle3),
	)
}
`
	res3 := Evaluate(contracts.DiffSnapshotSets(privSet(t, baseSrc), privSet(t, candNewApp)), cfg, "file")
	if res3.Axes.Privacy != DecisionReview {
		t.Fatalf("A01: new App with non_sensitive fields MUST require Privacy REVIEW, got privacy=%s", res3.Axes.Privacy)
	}
}

func TestAuditA02_RequiredNullableOutputAddIsBreakingNewToOld(t *testing.T) {
	app := makeApp("public-api", 48)
	base := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders/{id}", 200, "public", "", nil, []schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
		}),
	})
	// Required (OmitNever) + OutputNullable: true -> old server does NOT send this field,
	// so strict new client expects it -> NewClientToOldServer MUST be BREAKING (not POTENTIALLY_BREAKING).
	cand := makeSnapSet([]contracts.AppSnapshotEnvelope{app}, []contracts.OperationSnapshotEnvelope{
		makeOp("public-api", "orders.get", "GET", "/orders/{id}", 200, "public", "", nil, []schema.FieldSchema{
			{Name: "id", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
			{Name: "nick", Source: schema.SourceOutput, OutputOmission: schema.OmitNever, OutputNullable: true, WireFormat: schema.WireString, Privacy: schema.PrivacyNonSensitive},
		}),
	})
	diff := contracts.DiffSnapshotSets(base, cand)
	if diff.Compatibility.NewClientToOldServer != contracts.CompatBreaking {
		t.Fatalf("A02: required nullable output field add MUST be BREAKING in NewClientToOldServer, got %s", diff.Compatibility.NewClientToOldServer)
	}
}
