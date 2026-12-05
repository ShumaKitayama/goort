package contracts

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"regexp"
)

var sha256DigestRegexp = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// IsValidDigestFormat verifies the `sha256:<64 lowercase hex>` format.
func IsValidDigestFormat(d string) bool {
	return sha256DigestRegexp.MatchString(d)
}

// ComputeContractDigest hashes the canonical JSON representation of a normalized contract body.
func ComputeContractDigest(contract any) (string, error) {
	b, err := CanonicalBytes(contract)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// ComputeAggregateDigest computes a domain-separated, length-prefixed SHA-256 digest
// over all sorted App and Operation snapshots.
func ComputeAggregateDigest(apps []AppSnapshotEnvelope, ops []OperationSnapshotEnvelope) string {
	h := sha256.New()
	writeLenStr(h, AggregateDigestVersion)
	writeUint64(h, uint64(len(apps)+len(ops)))

	type item struct {
		ep   string
		kind string
		op   string
		dig  string
	}
	items := make([]item, 0, len(apps)+len(ops))
	for _, a := range apps {
		items = append(items, item{ep: a.EntrypointID, kind: "app", dig: a.ContractDigest})
	}
	for _, o := range ops {
		items = append(items, item{ep: o.EntrypointID, kind: "operation", op: o.OperationID, dig: o.ContractDigest})
	}
	// Caller ensures apps and ops are sorted; sort unified list by (ep, kind ["app" < "operation"], op).
	for i := 1; i < len(items); i++ {
		for j := i; j > 0; j-- {
			a, b := items[j-1], items[j]
			if a.ep < b.ep || (a.ep == b.ep && (a.kind < b.kind || (a.kind == b.kind && a.op <= b.op))) {
				break
			}
			items[j-1], items[j] = b, a
		}
	}

	for _, it := range items {
		writeLenStr(h, it.ep)
		writeLenStr(h, it.kind)
		writeLenStr(h, it.op)
		writeLenStr(h, it.dig)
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
