#!/usr/bin/env bash
set -euo pipefail

# GOort Reference Outer Harness Controller Script (P0d-3)
# Executes from a trusted Base checkout/binary; never executes Candidate scripts or Candidate verifier.

BASE_DIR="${GOORT_BASE_DIR:?GOORT_BASE_DIR (trusted base checkout) is required}"
CANDIDATE_DIR="${GOORT_CANDIDATE_DIR:?GOORT_CANDIDATE_DIR (candidate checkout) is required}"
CONTEXT_FILE="${GOORT_CONTEXT_FILE:?GOORT_CONTEXT_FILE (protected context JSON) is required}"
BASE_CONTRACTS="${GOORT_BASE_CONTRACTS:-${BASE_DIR}/.goort/contracts}"
POLICY_FILE="${GOORT_POLICY_FILE:-${BASE_DIR}/.goort/policy.json}"
VERIFIER_BIN="${GOORT_VERIFIER_BIN:-}"

TMP_TRUSTED="$(mktemp -d)"
trap 'rm -rf "${TMP_TRUSTED}"' EXIT

if [[ -z "${VERIFIER_BIN}" ]]; then
  VERIFIER_BIN="${TMP_TRUSTED}/goort-verifier"
  (
    cd "${BASE_DIR}/tools"
    GOWORK=off go build -trimpath -o "${VERIFIER_BIN}" ./cmd/goort
  )
fi

ARGS=(
  "gate"
  "--base-contracts=${BASE_CONTRACTS}"
  "--candidate-dir=${CANDIDATE_DIR}"
  "--context=${CONTEXT_FILE}"
  "--format=json"
)

if [[ -f "${POLICY_FILE}" ]]; then
  ARGS+=("--policy=${POLICY_FILE}")
else
  ARGS+=("--policy=builtin")
fi

if [[ -n "${GOORT_REVIEWS_FILE:-}" ]]; then
  ARGS+=("--reviews=${GOORT_REVIEWS_FILE}")
fi

if [[ -n "${GOORT_EVIDENCE_FILE:-}" ]]; then
  ARGS+=("--evidence=${GOORT_EVIDENCE_FILE}")
fi

if [[ -n "${GOORT_GITHUB_API:-}" ]]; then
  ARGS+=("--github-api=${GOORT_GITHUB_API}")
fi

exec "${VERIFIER_BIN}" "${ARGS[@]}"
