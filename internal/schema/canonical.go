package schema

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"slices"
	"strings"
)

// CanonicalJSON serializes any schema IR value deterministically using encoding/json/v2.
func CanonicalJSON(v any) ([]byte, error) {
	return jsonv2.Marshal(v, jsonv2.Deterministic(true))
}

// OperationDigest computes the SHA-256 hex digest of an Operation's canonical JSON.
func OperationDigest(op Operation) (string, []byte, error) {
	b, err := CanonicalJSON(op)
	if err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), b, nil
}

// GraphDigest computes the length-prefixed SHA-256 digest across all operations
// sorted by operation ID, as specified in RFC v1.1 §6.1.
func GraphDigest(ops []Operation) (string, error) {
	sorted := slices.Clone(ops)
	slices.SortFunc(sorted, func(a, b Operation) int {
		return strings.Compare(a.ID, b.ID)
	})

	h := sha256.New()
	var lenBuf [8]byte
	for _, op := range sorted {
		b, err := CanonicalJSON(op)
		if err != nil {
			return "", err
		}
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(op.ID)))
		h.Write(lenBuf[:])
		h.Write([]byte(op.ID))
		binary.BigEndian.PutUint64(lenBuf[:], uint64(len(b)))
		h.Write(lenBuf[:])
		h.Write(b)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
