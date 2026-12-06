package gate

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"io"
	"os"
	"runtime"
	"runtime/debug"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
	"github.com/ShumaKitayama/goort/tools/internal/contracts"
	"github.com/ShumaKitayama/goort/tools/internal/policy"
)

// TrustTier distinguishes the verification assurance level of a Gate run.
type TrustTier int

const (
	TrustTierLocalUnverified TrustTier = 0
	TrustTierProtectedCI     TrustTier = 1
	TrustTierAttested        TrustTier = 2
)

// EnforcementLevel describes the actual enforcement strength observed by the Gate.
type EnforcementLevel string

const (
	EnforcementLocalSimulation        EnforcementLevel = "LOCAL_SIMULATION"
	EnforcementCIUnverifiedProtection EnforcementLevel = "CI_UNVERIFIED_PROTECTION"
	EnforcementCIProtectedBasic       EnforcementLevel = "CI_PROTECTED_BASIC"
	EnforcementCIProtectedStrict      EnforcementLevel = "CI_PROTECTED_STRICT"
)

// VerifierIdentity binds the exact trusted verifier binary and toolchain versions.
type VerifierIdentity struct {
	Commit                string `json:"commit"`
	BinaryDigest          string `json:"binaryDigest"`
	AGCVersion            string `json:"agcVersion"`
	SnapshotSchemaVersion string `json:"snapshotSchemaVersion"`
	PolicySchemaVersion   string `json:"policySchemaVersion"`
	EvalSemanticsVersion  string `json:"evalSemanticsVersion"`
	GoVersion             string `json:"goVersion"`
	BuildMode             string `json:"buildMode"`
	IdentityDigest        string `json:"identityDigest"`
}

// CandidateIdentity binds the untrusted candidate PR/commit/tree under evaluation.
type CandidateIdentity struct {
	BaseCommit          string `json:"baseCommit"`
	CandidateHead       string `json:"candidateHead"`
	EvaluatedTreeDigest string `json:"evaluatedTreeDigest"`
	PRNumber            int    `json:"prNumber,omitzero"`
	TargetBranch        string `json:"targetBranch,omitzero"`
}

// ResolveVerifierIdentity inspects the currently executing verifier binary and builds
// a deterministic VerifierIdentity. If commitOverride is empty, VCS revision from debug.BuildInfo is used.
func ResolveVerifierIdentity(commitOverride, buildMode string) VerifierIdentity {
	commit := commitOverride
	if commit == "" {
		if info, ok := debug.ReadBuildInfo(); ok {
			for _, s := range info.Settings {
				if s.Key == "vcs.revision" && s.Value != "" {
					commit = s.Value
					break
				}
			}
		}
	}
	if commit == "" {
		commit = "unknown"
	}
	if buildMode == "" {
		buildMode = "local_binary"
	}

	binDigest := computeExecutableSHA256()
	id := VerifierIdentity{
		Commit:                commit,
		BinaryDigest:          binDigest,
		AGCVersion:            agc.RuleSetVersion,
		SnapshotSchemaVersion: contracts.SnapshotSchemaVersion,
		PolicySchemaVersion:   policy.PolicySchemaVersion,
		EvalSemanticsVersion:  policy.PolicyEvalSemanticsVersion,
		GoVersion:             runtime.Version(),
		BuildMode:             buildMode,
	}
	id.IdentityDigest = ComputeVerifierIdentityDigest(id)
	return id
}

// ComputeVerifierIdentityDigest computes a deterministic SHA-256 over VerifierIdentity fields.
func ComputeVerifierIdentityDigest(id VerifierIdentity) string {
	h := sha256.New()
	writeLenStr(h, "goort.verifier.identity/v1")
	writeLenStr(h, id.Commit)
	writeLenStr(h, id.BinaryDigest)
	writeLenStr(h, id.AGCVersion)
	writeLenStr(h, id.SnapshotSchemaVersion)
	writeLenStr(h, id.PolicySchemaVersion)
	writeLenStr(h, id.EvalSemanticsVersion)
	writeLenStr(h, id.GoVersion)
	writeLenStr(h, id.BuildMode)
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func computeExecutableSHA256() string {
	exe, err := os.Executable()
	if err != nil {
		return "sha256:unavailable"
	}
	f, err := os.Open(exe)
	if err != nil {
		return "sha256:unavailable"
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "sha256:unavailable"
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil))
}

func writeLenStr(w io.Writer, s string) {
	var buf [4]byte
	binary.BigEndian.PutUint32(buf[:], uint32(len(s)))
	_, _ = w.Write(buf[:])
	_, _ = io.WriteString(w, s)
}

func writeLenInt64(w io.Writer, v int64) {
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(v))
	_, _ = w.Write(buf[:])
}
