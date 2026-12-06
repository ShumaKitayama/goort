#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

echo "=== [1/7] gofmt check (P1a1-H05) ==="
unformatted="$(gofmt -l .)"
if [ -n "${unformatted}" ]; then
  echo "ERROR: unformatted Go files detected:"
  echo "${unformatted}"
  exit 1
fi
echo "gofmt: OK"

echo "=== [2/7] root zero-external-dependency check (P1a1-H05) ==="
mods="$(GOWORK=off go list -m all)"
if [ "${mods}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies:"
  echo "${mods}"
  exit 1
fi
echo "go list -m all: ${mods} (OK)"

echo "=== [3/7] build & vet (-mod=readonly) across all 3 modules (P1a1-H04) ==="
GOWORK=off go build -mod=readonly ./...
GOWORK=off go vet -mod=readonly ./...
(cd adapters/otel && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)
(cd tools && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)

echo "=== [4/7] functional tests (-mod=readonly -count=1) across all 3 modules (P1a1-H03/H04) ==="
GOWORK=off go test -mod=readonly -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -count=1 ./...)

echo "=== [5/7] race detector (-mod=readonly -race -count=1) across all 3 modules (P1a1-H04) ==="
GOWORK=off go test -mod=readonly -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -race -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -race -count=1 ./...)

echo "=== [6/7] all 10 fuzz targets (3s each, P1a1-H04) ==="
for f in FuzzStrictJSONBody FuzzSensitiveDecode; do
  GOWORK=off go test -mod=readonly -run=^$ -fuzz="^${f}$" -fuzztime=3s .
done
(
  cd tools
  for f in FuzzValidateIDs FuzzCheckNoDuplicateJSONKeys FuzzDiffSnapshotSets; do
    GOWORK=off go test -mod=readonly -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/contracts
  done
  for f in FuzzPolicyDecode FuzzPolicyEvaluate; do
    GOWORK=off go test -mod=readonly -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/policy
  done
  for f in FuzzParseApprovalBlock FuzzParseProtectedContext FuzzApprovalSubjectDigest; do
    GOWORK=off go test -mod=readonly -run=^$ -fuzz="^${f}$" -fuzztime=3s ./internal/gate
  done
)

echo "=== [7/7] fail-closed selected tests (P1a-0 regressions + P1a-1 acceptance + H07 self-tests) ==="
python3 scripts/verify_selected_tests.py --dir . --pkg . --run '^TestP1a0_' \
  --expect 'TestP1a0_A01_A02_A03_A04_RequiredAndPathRules,TestP1a0_B01_B02_B03_B04_B05_OptionalAndNullability,TestP1a0_C01_to_C07_OutputEnforcementLoopback,TestP1a0_C04_OutputSerializationDoesNotMutateHandlerPointers,TestP1a0_NamedPointerTypeParity,TestP1a0_D01_to_D06_EffectiveBodyLimitLoopback'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/contracts --run '^TestP1a0_' \
  --expect 'TestP1a0_C08_DirectionalConstraintCompatibility,TestP1a0_C09_MultiConstraintConservativeCompat'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/agc --run '^TestP1a0_' \
  --expect 'TestP1a0_E01_LeafMidApiTagChange,TestP1a0_E02_FourLevelDiamondSharedDTO,TestP1a0_E03_AliasNestedSliceElement,TestP1a0_E04_CorruptCacheFallback,TestP1a0_E05_SameSizeRestoredMtimeEdit,TestP1a0_E06_F01_F02_SecurityChangeAndCommentInvariance,TestP1a0_AGC_R01_R03_RejectionsAndDynamicUnknown,TestP1a0_AGC_NamedPointerTypeParity'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/policy --run '^TestP1a0_' \
  --expect 'TestP1a0_G01_G02_G03_StructuralPrivacyAndDeterminism'

python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/openapi --run '^TestP1a1_' \
  --expect 'TestP1a1_A02_A03_A05_EntrypointSelectionAndFailClosed,TestP1a1_B01_to_B05_MethodsPathsCollisionsAndHead,TestP1a1_C01_to_C10_WireTypesConstraintsAndPrivacy,TestP1a1_D01_to_D05_BodyPresenceSectionsAndHeaders,TestP1a1_E01_to_E06_ResponsesErrorsAndMasking,TestP1a1_F01_to_F05_SecurityAuthAndDynamicContracts,TestP1a1_G01_to_G03_G06_DeterminismIsolationRefsAndOAS311,TestP1a1_H01_RealWireParityLoopback,TestP1a1_H02_NegativeSchemaValidation'

python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/cli --run '^TestP1a1_' \
  --expect 'TestP1a1_A01_A04_A06_CLIFreshGraphAndOutputSeparation,TestP1a1_G04_G05_CLICheckAndAtomicWrite'

# P1a1-H07: fail-closed negative self-tests (0 matched tests, skip-only, subtest skip, truncated, malformed JSON)
if python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/openapi --run '^TestDoesNotExist_P1a1$' --expect 'TestDoesNotExist_P1a1' >/dev/null 2>&1; then
  echo "ERROR: H07 non-existent test ID unexpectedly returned 0"
  exit 1
fi

tmp_stream="$(mktemp)"
trap 'rm -f "${tmp_stream}"' EXIT
printf '{"Action":"run","Test":"TestOnlySkipped"}\n{"Action":"skip","Test":"TestOnlySkipped"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestOnlySkipped' >/dev/null 2>&1; then
  echo "ERROR: H07 skip-only stream unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestParent"}\n{"Action":"run","Test":"TestParent/sub"}\n{"Action":"skip","Test":"TestParent/sub"}\n{"Action":"pass","Test":"TestParent"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestParent' >/dev/null 2>&1; then
  echo "ERROR: H07 parent PASS with skipped subtest unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestTruncated"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestTruncated' >/dev/null 2>&1; then
  echo "ERROR: H07 truncated stream without pass unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestBroken"\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestBroken' >/dev/null 2>&1; then
  echo "ERROR: H07 malformed JSON stream unexpectedly returned 0"
  exit 1
fi
echo "P1a1-H07 (fail-closed test selection): OK"

echo "=== verify_p1a1.sh: ALL CHECKS PASSED ==="
