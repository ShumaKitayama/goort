package contracts

import (
	"slices"
	"strings"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// RenameCandidate records a suspected operation rename or namespace move
// WITHOUT suppressing the underlying OPERATION_REMOVED / OPERATION_ADDED events.
type RenameCandidate struct {
	Kind             string   `json:"kind"` // "SUSPECTED_RENAME" or "SUSPECTED_NAMESPACE_MOVE"
	FromEntrypointID string   `json:"fromEntrypointId"`
	FromOperationID  string   `json:"fromOperationId"`
	ToEntrypointID   string   `json:"toEntrypointId"`
	ToOperationID    string   `json:"toOperationId"`
	Score            int      `json:"score"`
	MatchedSignals   []string `json:"matchedSignals"`
	Ambiguous        bool     `json:"ambiguous"`
}

// DetectRenameCandidates identifies likely rename or cross-App move pairs among removed and added operations.
func DetectRenameCandidates(removed, added []agc.ContractOperation) []RenameCandidate {
	if len(removed) == 0 || len(added) == 0 {
		return []RenameCandidate{}
	}

	type opHashes struct {
		op        agc.ContractOperation
		inDigest  string
		outDigest string
	}
	remH := make([]opHashes, len(removed))
	for i, op := range removed {
		inD, _ := ComputeContractDigest(op.InputSchema)
		outD, _ := ComputeContractDigest(op.OutputSchema)
		remH[i] = opHashes{op: op, inDigest: inD, outDigest: outD}
	}
	addH := make([]opHashes, len(added))
	for i, op := range added {
		inD, _ := ComputeContractDigest(op.InputSchema)
		outD, _ := ComputeContractDigest(op.OutputSchema)
		addH[i] = opHashes{op: op, inDigest: inD, outDigest: outD}
	}

	var candidates []RenameCandidate
	fromCount := make(map[string]int)
	toCount := make(map[string]int)

	for _, r := range remH {
		for _, a := range addH {
			score := 0
			var signals []string
			if r.op.Method == a.op.Method && r.op.RoutePattern == a.op.RoutePattern {
				score += 2
				signals = append(signals, "method_and_route_pattern")
			}
			if r.inDigest != "" && r.inDigest == a.inDigest {
				score += 2
				signals = append(signals, "input_schema")
			}
			if r.outDigest != "" && r.outDigest == a.outDigest {
				score += 2
				signals = append(signals, "output_schema")
			}
			if score < 4 {
				continue
			}

			kind := "SUSPECTED_RENAME"
			if r.op.EntrypointID != a.op.EntrypointID {
				kind = "SUSPECTED_NAMESPACE_MOVE"
			}
			fromKey := r.op.EntrypointID + "|" + r.op.OperationID
			toKey := a.op.EntrypointID + "|" + a.op.OperationID
			fromCount[fromKey]++
			toCount[toKey]++

			candidates = append(candidates, RenameCandidate{
				Kind:             kind,
				FromEntrypointID: r.op.EntrypointID,
				FromOperationID:  r.op.OperationID,
				ToEntrypointID:   a.op.EntrypointID,
				ToOperationID:    a.op.OperationID,
				Score:            score,
				MatchedSignals:   signals,
			})
		}
	}

	for i := range candidates {
		fk := candidates[i].FromEntrypointID + "|" + candidates[i].FromOperationID
		tk := candidates[i].ToEntrypointID + "|" + candidates[i].ToOperationID
		if fromCount[fk] > 1 || toCount[tk] > 1 {
			candidates[i].Ambiguous = true
		}
	}

	slices.SortFunc(candidates, func(a, b RenameCandidate) int {
		if c := strings.Compare(a.FromEntrypointID, b.FromEntrypointID); c != 0 {
			return c
		}
		if c := strings.Compare(a.FromOperationID, b.FromOperationID); c != 0 {
			return c
		}
		if c := strings.Compare(a.ToEntrypointID, b.ToEntrypointID); c != 0 {
			return c
		}
		return strings.Compare(a.ToOperationID, b.ToOperationID)
	})
	if candidates == nil {
		candidates = []RenameCandidate{}
	}
	return candidates
}
