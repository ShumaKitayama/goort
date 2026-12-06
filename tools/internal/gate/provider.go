package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	jsonv2 "encoding/json/v2"
)

const MaxReviewsFileBytes = 2 * 1024 * 1024

// ProviderMetadata records provenance and limitations of the ReviewProvider fetch.
type ProviderMetadata struct {
	ProviderKind       string           `json:"providerKind"`
	Simulated          bool             `json:"simulated"`
	PagesFetched       int              `json:"pagesFetched,omitzero"`
	PRVerified         bool             `json:"prVerified,omitzero"`
	ObservedAuthorID   int64            `json:"observedAuthorId,omitzero"`
	ObservedBaseSHA    string           `json:"observedBaseSha,omitzero"`
	ObservedHeadSHA    string           `json:"observedHeadSha,omitzero"`
	ObservedRepoID     int64            `json:"observedRepoId,omitzero"`
	ObservedRepoName   string           `json:"observedRepoName,omitzero"`
	PermissionVerified bool             `json:"permissionVerified,omitzero"`
	ProtectionProof    *ProtectionProof `json:"protectionProof,omitzero"`
}

// ReviewProvider fetches normalized PR reviews for Approval Resolution (§17).
type ReviewProvider interface {
	FetchReviews(ctx context.Context, pc ProtectedContext) ([]ReviewRecord, ProviderMetadata, error)
}

// ProtectionVerifier is optionally implemented by ReviewProviders that can verify
// repository branch/ruleset protection directly via an external API (A06).
type ProtectionVerifier interface {
	FetchProtectionProof(ctx context.Context, pc ProtectedContext) (ProtectionProof, error)
}

// LocalSimulationProvider loads review fixtures from a local JSON file and explicitly tags
// every record as local_simulation so it can NEVER be treated as real GitHub approval (§17.1).
type LocalSimulationProvider struct {
	ReviewsPath string
}

// FetchReviews reads the local review fixture JSON if configured.
func (p LocalSimulationProvider) FetchReviews(_ context.Context, _ ProtectedContext) ([]ReviewRecord, ProviderMetadata, error) {
	meta := ProviderMetadata{
		ProviderKind: ProviderKindLocalSimulation,
		Simulated:    true,
	}
	if strings.TrimSpace(p.ReviewsPath) == "" {
		return nil, meta, nil
	}
	st, err := os.Lstat(p.ReviewsPath)
	if err != nil {
		return nil, meta, err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return nil, meta, fmt.Errorf("refusing symlinked reviews fixture: %s", p.ReviewsPath)
	}
	if !st.Mode().IsRegular() {
		return nil, meta, fmt.Errorf("reviews fixture is not a regular file: %s", p.ReviewsPath)
	}
	if st.Size() > MaxReviewsFileBytes {
		return nil, meta, fmt.Errorf("reviews fixture exceeds max size (%d bytes)", MaxReviewsFileBytes)
	}
	raw, err := os.ReadFile(p.ReviewsPath)
	if err != nil {
		return nil, meta, err
	}
	if err := checkNoDuplicateJSONKeys(raw); err != nil {
		return nil, meta, fmt.Errorf("reviews fixture JSON: %w", err)
	}
	var recs []ReviewRecord
	if err := jsonv2.Unmarshal(raw, &recs, jsonv2.RejectUnknownMembers(true)); err != nil {
		return nil, meta, fmt.Errorf("decode reviews fixture: %w", err)
	}
	for i := range recs {
		recs[i].ProviderKind = ProviderKindLocalSimulation
	}
	return recs, meta, nil
}

// StaticMemoryProvider is a non-file-based local simulation provider primarily for unit tests.
type StaticMemoryProvider struct {
	Records []ReviewRecord
}

func (p StaticMemoryProvider) FetchReviews(_ context.Context, _ ProtectedContext) ([]ReviewRecord, ProviderMetadata, error) {
	out := make([]ReviewRecord, len(p.Records))
	copy(out, p.Records)
	for i := range out {
		if out[i].ProviderKind == "" {
			out[i].ProviderKind = ProviderKindLocalSimulation
		}
	}
	return out, ProviderMetadata{
		ProviderKind: ProviderKindLocalSimulation,
		Simulated:    true,
	}, nil
}

var _ ReviewProvider = LocalSimulationProvider{}
var _ ReviewProvider = StaticMemoryProvider{}

var errNoReviewsProvider = errors.New("no review provider configured")
