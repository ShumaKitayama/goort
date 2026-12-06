package goort_test

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/ShumaKitayama/goort"
)

func TestGroupB_InspectRegistryDefensiveAndSafe(t *testing.T) {
	app, _ := newCanonicalApp(t, func(o *goort.Options) {
		o.AppID = "public-api"
		o.TrustedOrigins = []string{"https://app.example.test"}
	})

	snap := app.InspectRegistry()
	if snap.AppID != "public-api" {
		t.Fatalf("expected AppID=public-api, got %q", snap.AppID)
	}
	if len(snap.Operations) != 3 {
		t.Fatalf("expected 3 operations, got %d", len(snap.Operations))
	}

	// Mutate every slice and byte slice in the returned snapshot.
	snap.AppID = "TAMPERED"
	snap.CSRF.TrustedOrigins[0] = "https://evil.example.test"
	for i := range snap.Operations {
		snap.Operations[i].ID = "tampered.op"
		if len(snap.Operations[i].ErrorSpecs) > 0 {
			snap.Operations[i].ErrorSpecs[0].Code = "TAMPERED"
		}
		if len(snap.Operations[i].SensitiveInputFields) > 0 {
			snap.Operations[i].SensitiveInputFields[0] = "tampered"
		}
		if len(snap.Operations[i].InputSchemaJSON) > 0 {
			snap.Operations[i].InputSchemaJSON[0] = 'X'
		}
		if len(snap.Operations[i].OutputSchemaJSON) > 0 {
			snap.Operations[i].OutputSchemaJSON[0] = 'X'
		}
	}
	snap.Operations = nil

	// Re-inspect: internal App state must be completely untouched.
	snap2 := app.InspectRegistry()
	if snap2.AppID != "public-api" || len(snap2.Operations) != 3 {
		t.Fatalf("snapshot mutation affected App: %+v", snap2)
	}
	if snap2.CSRF.TrustedOrigins[0] != "https://app.example.test" {
		t.Fatalf("CSRF TrustedOrigins mutated: %v", snap2.CSRF.TrustedOrigins)
	}
	for _, op := range snap2.Operations {
		if op.ID == "tampered.op" {
			t.Fatal("operation ID mutated")
		}
		if len(op.InputSchemaJSON) > 0 && op.InputSchemaJSON[0] == 'X' {
			t.Fatal("InputSchemaJSON mutated")
		}
	}

	// Verify RegistrySnapshot contains no func, interface, or Authenticator/Authorizer fields.
	assertNoFuncOrInterface(t, reflect.TypeFor[goort.RegistrySnapshot]())

	// Verify no debug/registry HTTP endpoint was exposed.
	for _, path := range []string{"/debug/goort", "/_goort/registry", "/.goort"} {
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("unexpected non-404 on %s: %d", path, rec.Code)
		}
	}
}

func assertNoFuncOrInterface(t *testing.T, typ reflect.Type) {
	t.Helper()
	switch typ.Kind() {
	case reflect.Func, reflect.Interface, reflect.Chan, reflect.UnsafePointer:
		t.Fatalf("RegistrySnapshot must not contain %s (%s)", typ.Kind(), typ.String())
	case reflect.Slice, reflect.Array, reflect.Pointer:
		assertNoFuncOrInterface(t, typ.Elem())
	case reflect.Map:
		assertNoFuncOrInterface(t, typ.Key())
		assertNoFuncOrInterface(t, typ.Elem())
	case reflect.Struct:
		for i := range typ.NumField() {
			assertNoFuncOrInterface(t, typ.Field(i).Type)
		}
	}
}
