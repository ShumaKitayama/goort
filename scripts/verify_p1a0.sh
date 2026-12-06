#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

echo "=== [1/7] gofmt check ==="
unformatted="$(gofmt -l .)"
if [ -n "${unformatted}" ]; then
  echo "ERROR: unformatted Go files detected:"
  echo "${unformatted}"
  exit 1
fi
echo "gofmt: OK"

echo "=== [2/7] root zero-external-dependency check ==="
mods="$(GOWORK=off go list -m all)"
if [ "${mods}" != "github.com/ShumaKitayama/goort" ]; then
  echo "ERROR: root module has unexpected dependencies:"
  echo "${mods}"
  exit 1
fi
echo "go list -m all: ${mods} (OK)"

echo "=== [3/7] build & vet (-mod=readonly) across all 3 modules ==="
GOWORK=off go build -mod=readonly ./...
GOWORK=off go vet -mod=readonly ./...
(cd adapters/otel && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)
(cd tools && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)

echo "=== [4/7] functional tests (-mod=readonly -count=1) across all 3 modules ==="
GOWORK=off go test -mod=readonly -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -count=1 ./...)

echo "=== [5/7] race detector (-mod=readonly -race -count=1) across all 3 modules ==="
GOWORK=off go test -mod=readonly -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -race -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -race -count=1 ./...)

echo "=== [6/7] all 10 fuzz targets (3s each) ==="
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

echo "=== [7/7] fail-closed selected tests & performance targets (R06 / I01-I03) ==="
python3 scripts/verify_selected_tests.py --dir . --pkg . --run '^TestP1a0_' \
  --expect 'TestP1a0_A01_A02_A03_A04_RequiredAndPathRules,TestP1a0_B01_B02_B03_B04_B05_OptionalAndNullability,TestP1a0_C01_to_C07_OutputEnforcementLoopback,TestP1a0_C04_OutputSerializationDoesNotMutateHandlerPointers,TestP1a0_NamedPointerTypeParity,TestP1a0_D01_to_D06_EffectiveBodyLimitLoopback'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/contracts --run '^TestP1a0_' \
  --expect 'TestP1a0_C08_DirectionalConstraintCompatibility,TestP1a0_C09_MultiConstraintConservativeCompat'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/agc --run '^TestP1a0_' \
  --expect 'TestP1a0_E01_LeafMidApiTagChange,TestP1a0_E02_FourLevelDiamondSharedDTO,TestP1a0_E03_AliasNestedSliceElement,TestP1a0_E04_CorruptCacheFallback,TestP1a0_E05_SameSizeRestoredMtimeEdit,TestP1a0_E06_F01_F02_SecurityChangeAndCommentInvariance,TestP1a0_AGC_R01_R03_RejectionsAndDynamicUnknown,TestP1a0_AGC_NamedPointerTypeParity'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/policy --run '^TestP1a0_' \
  --expect 'TestP1a0_G01_G02_G03_StructuralPrivacyAndDeterminism'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/policy --run '^TestP0d2_StandaloneP95Evidence$' \
  --expect 'TestP0d2_StandaloneP95Evidence'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/gate --run '^TestP0d3_PerformanceTargets$' \
  --expect 'TestP0d3_PerformanceTargets'

# I02: non-existent test ID MUST fail non-zero
if python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/contracts --run '^TestDoesNotExist_P1a0$' --expect 'TestDoesNotExist_P1a0' >/dev/null 2>&1; then
  echo "ERROR: I02 non-existent test ID unexpectedly returned 0"
  exit 1
fi
echo "I02 (non-existent test ID -> non-zero): OK"

# I03: skip-only / fail / malformed JSON stream MUST fail non-zero
tmp_stream="$(mktemp)"
trap 'rm -f "${tmp_stream}"' EXIT
printf '{"Action":"run","Test":"TestOnlySkipped"}\n{"Action":"skip","Test":"TestOnlySkipped"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestOnlySkipped' >/dev/null 2>&1; then
  echo "ERROR: I03 skip-only stream unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestParent"}\n{"Action":"run","Test":"TestParent/sub"}\n{"Action":"skip","Test":"TestParent/sub"}\n{"Action":"pass","Test":"TestParent"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestParent' >/dev/null 2>&1; then
  echo "ERROR: I03 parent PASS with skipped subtest unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestTruncated"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestTruncated' >/dev/null 2>&1; then
  echo "ERROR: I03 truncated stream without pass unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestBroken"\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestBroken' >/dev/null 2>&1; then
  echo "ERROR: I03 malformed JSON stream unexpectedly returned 0"
  exit 1
fi
echo "I03 (skip-only, subtest-skip, truncated, & malformed JSON -> non-zero): OK"

echo "=== verify_p1a0.sh: ALL CHECKS PASSED ==="
