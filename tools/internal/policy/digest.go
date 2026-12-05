package policy

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"slices"
)

// ComputePolicyDigest computes a deterministic length-prefixed SHA-256 over normalized PolicyConfig
// and PolicyEvalSemanticsVersion.
func ComputePolicyDigest(cfg PolicyConfig) string {
	norm := normalizePolicyConfig(cfg)
	h := sha256.New()
	writeLenStr(h, "goort.policy.digest/v1")
	writeLenStr(h, norm.PolicySchemaVersion)
	writeLenStr(h, norm.RuleSetVersion)
	writeLenStr(h, PolicyEvalSemanticsVersion)
	writeLenStr(h, norm.Profile)
	if norm.CompatibilityAssumptions.AllowUnknownOutputFields {
		writeLenStr(h, "allow_unknown_out=1")
	} else {
		writeLenStr(h, "allow_unknown_out=0")
	}
	writeUint64(h, uint64(len(norm.ApprovedPermissions)))
	for _, ap := range norm.ApprovedPermissions {
		writeLenStr(h, ap.EntrypointID)
		writeLenStr(h, ap.Permission)
		writeLenStr(h, ap.AccessLevel)
	}

	writeUint64(h, uint64(len(norm.PrivilegedApprovers)))
	for _, pa := range norm.PrivilegedApprovers {
		writeUint64(h, uint64(pa.UserID))
		writeLenStr(h, pa.Login)
		writeLenStr(h, pa.Role)
	}

	writeUint64(h, uint64(len(norm.RequiredVerifications)))
	for _, rv := range norm.RequiredVerifications {
		writeLenStr(h, rv)
	}

	keys := make([]string, 0, len(norm.RuleOverrides))
	for k := range norm.RuleOverrides {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	writeUint64(h, uint64(len(keys)))
	for _, k := range keys {
		writeLenStr(h, k)
		writeLenStr(h, string(norm.RuleOverrides[k]))
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func writeLenStr(w io.Writer, s string) {
	writeUint64(w, uint64(len(s)))
	_, _ = io.WriteString(w, s)
}

func writeUint64(w io.Writer, v uint64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], v)
	_, _ = w.Write(buf[:])
}
