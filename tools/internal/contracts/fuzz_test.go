package contracts

import (
	"testing"
)

func FuzzValidateIDs(f *testing.F) {
	f.Add("public-api", "orders.create")
	f.Add("../evil", "_app.bad")
	f.Add("con", "a.b.c")
	f.Fuzz(func(t *testing.T, appID, opID string) {
		_ = ValidateAppID(appID)
		_ = ValidateOperationID(opID)
	})
}

func FuzzCheckNoDuplicateJSONKeys(f *testing.F) {
	f.Add([]byte(`{"a":1,"b":{"c":2}}`))
	f.Add([]byte(`{"a":1,"a":2}`))
	f.Add([]byte(`{invalid`))
	f.Fuzz(func(t *testing.T, data []byte) {
		_ = checkNoDuplicateJSONKeys(data)
	})
}

func FuzzDiffSnapshotSets(f *testing.F) {
	f.Add("public-api", "orders.create", "POST", "/orders", 201, "public", "")
	f.Add("admin-api", "users.get", "GET", "/users", 200, "auth", "users:read")
	f.Fuzz(func(t *testing.T, ep, opID, method, path string, status int, access, perm string) {
		if ValidateAppID(ep) != nil || ValidateOperationID(opID) != nil {
			return
		}
		app := makeTestApp(ep, 48)
		op := makeTestOp(ep, opID, method, path, status, access, perm, nil, nil)
		s := makeSet([]AppSnapshotEnvelope{app}, []OperationSnapshotEnvelope{op})
		d := DiffSnapshotSets(s, s)
		if d.HasChanges || len(d.Changes) != 0 {
			t.Fatalf("Diff(s, s) reported changes: %+v", d)
		}
	})
}
