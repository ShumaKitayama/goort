package parity_test

import (
	"net/http"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ShumaKitayama/goort"
	"github.com/ShumaKitayama/goort/tools/parity"
	"github.com/ShumaKitayama/goort/tools/testdata/mediumapp/cmd/apps"
	"github.com/ShumaKitayama/goort/tools/testdata/smallapp"
)

func toolsRoot(t *testing.T) string {
	t.Helper()
	p, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestGroupF_ParityMatchSmallAndMedium(t *testing.T) {
	root := toolsRoot(t)

	sApp, err := smallapp.NewApp()
	if err != nil {
		t.Fatal(err)
	}
	rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, nil, "small-api", sApp.InspectRegistry())
	if err != nil {
		t.Fatalf("smallapp parity error: %v", err)
	}
	if rep.Status != parity.StatusMatch || len(rep.Diffs) != 0 {
		t.Fatalf("smallapp expected MATCH, got %+v", rep)
	}

	pubApp, err := apps.NewPublicApp()
	if err != nil {
		t.Fatal(err)
	}
	pubRep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/mediumapp/..."}, nil, "public-api", pubApp.InspectRegistry())
	if err != nil {
		t.Fatalf("mediumapp public-api parity error: %v", err)
	}
	if pubRep.Status != parity.StatusMatch || len(pubRep.Diffs) != 0 {
		t.Fatalf("mediumapp public-api expected MATCH, got %+v", pubRep)
	}

	admApp, err := apps.NewAdminApp()
	if err != nil {
		t.Fatal(err)
	}
	admRep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/mediumapp/..."}, nil, "admin-api", admApp.InspectRegistry())
	if err != nil {
		t.Fatalf("mediumapp admin-api parity error: %v", err)
	}
	if admRep.Status != parity.StatusMatch || len(admRep.Diffs) != 0 {
		t.Fatalf("mediumapp admin-api expected MATCH, got %+v", admRep)
	}
}

func TestGroupF_ParityNegativeMismatches(t *testing.T) {
	root := toolsRoot(t)

	sApp, err := smallapp.NewApp()
	if err != nil {
		t.Fatal(err)
	}
	baseSnap := sApp.InspectRegistry()

	hasDiffField := func(rep parity.Report, field string) bool {
		return slices.ContainsFunc(rep.Diffs, func(d parity.Diff) bool { return d.Field == field })
	}

	t.Run("1_unregistered_runtime_route", func(t *testing.T) {
		snap := baseSnap
		snap.Operations = append(slices.Clone(baseSnap.Operations), goort.RegistryOperation{
			ID: "extra.route", Method: http.MethodGet, RoutePattern: "/extra",
		})
		rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, nil, "small-api", snap)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Status != parity.StatusMismatch || !hasDiffField(rep, "operation") {
			t.Fatalf("expected MISMATCH on operation, got %+v", rep)
		}
	})

	t.Run("2_different_permission", func(t *testing.T) {
		snap := sApp.InspectRegistry()
		for i := range snap.Operations {
			if snap.Operations[i].ID == "orders.create" {
				snap.Operations[i].Access.Permission = "orders:admin"
			}
		}
		rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, nil, "small-api", snap)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Status != parity.StatusMismatch || !hasDiffField(rep, "permission") {
			t.Fatalf("expected MISMATCH on permission, got %+v", rep)
		}
	})

	t.Run("3_different_path", func(t *testing.T) {
		snap := sApp.InspectRegistry()
		for i := range snap.Operations {
			if snap.Operations[i].ID == "health.get" {
				snap.Operations[i].RoutePattern = "/api/v2/health"
			}
		}
		rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, nil, "small-api", snap)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Status != parity.StatusMismatch || !hasDiffField(rep, "routePattern") {
			t.Fatalf("expected MISMATCH on routePattern, got %+v", rep)
		}
	})

	t.Run("4_different_errorspec", func(t *testing.T) {
		snap := sApp.InspectRegistry()
		for i := range snap.Operations {
			if snap.Operations[i].ID == "orders.create" {
				snap.Operations[i].ErrorSpecs = nil
			}
		}
		rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, nil, "small-api", snap)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Status != parity.StatusMismatch || !hasDiffField(rep, "errorSpecs") {
			t.Fatalf("expected MISMATCH on errorSpecs, got %+v", rep)
		}
	})

	t.Run("5_build_tag_switch_mismatch", func(t *testing.T) {
		// Compare runtime snapshot from smallapp (default build) against static analysis with -tags=alt_small
		// where smallapp is excluded or altered. Here we verify buildFlags propagation causes MISMATCH or LoadErr.
		snap := sApp.InspectRegistry()
		snap.Operations[0].Method = http.MethodPost
		rep, err := parity.CompareStaticAndRuntime(root, []string{"./testdata/smallapp"}, []string{"-tags=custom_parity"}, "small-api", snap)
		if err != nil {
			t.Fatal(err)
		}
		if rep.Status != parity.StatusMismatch || !hasDiffField(rep, "method") {
			t.Fatalf("expected MISMATCH on build-tag comparison, got %+v", rep)
		}
	})
}
