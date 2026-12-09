#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)"
cd "${ROOT_DIR}"

OASDIFF_BIN="${GOORT_OASDIFF_BIN:-/tmp/goort-p1a2-tools/oasdiff}"
if [ ! -x "${OASDIFF_BIN}" ]; then
  echo "ERROR: pinned oasdiff binary not found at ${OASDIFF_BIN} (set GOORT_OASDIFF_BIN)"
  exit 1
fi
export GOORT_OASDIFF_BIN="${OASDIFF_BIN}"
export GOORT_OASDIFF_SHA256="${GOORT_OASDIFF_SHA256:-$(shasum -a 256 "${OASDIFF_BIN}" | awk '{print $1}')}"

SDKGEN_DIR="${GOORT_SDKGEN_DIR:-/tmp/goort-p1a4-tools}"
if [ ! -f "${SDKGEN_DIR}/node_modules/@hey-api/openapi-ts/package.json" ] && [ -f "${ROOT_DIR}/tools/sdkgen/node_modules/@hey-api/openapi-ts/package.json" ]; then
  SDKGEN_DIR="${ROOT_DIR}/tools/sdkgen"
fi
if [ ! -f "${SDKGEN_DIR}/node_modules/@hey-api/openapi-ts/package.json" ] || [ ! -f "${SDKGEN_DIR}/node_modules/valibot/package.json" ] || [ ! -x "${SDKGEN_DIR}/node_modules/.bin/tsc" ]; then
  echo "ERROR: pinned sdkgen toolchain not installed in ${SDKGEN_DIR}"
  exit 1
fi
export GOORT_SDKGEN_DIR="${SDKGEN_DIR}"

echo "=== [1/7] gofmt check (F01) ==="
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

echo "=== [3/7] build & vet (-mod=readonly) across all 3 modules (F01) ==="
GOWORK=off go build -mod=readonly ./...
GOWORK=off go vet -mod=readonly ./...
(cd adapters/otel && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)
(cd tools && GOWORK=off go build -mod=readonly ./... && GOWORK=off go vet -mod=readonly ./...)

echo "=== [4/7] functional tests (-mod=readonly -count=1) across all 3 modules (F01) ==="
GOWORK=off go test -mod=readonly -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -count=1 ./...)

echo "=== [5/7] race detector (-mod=readonly -race -count=1) across all 3 modules (F01) ==="
GOWORK=off go test -mod=readonly -race -count=1 ./...
(cd adapters/otel && GOWORK=off go test -mod=readonly -race -count=1 ./...)
(cd tools && GOWORK=off go test -mod=readonly -p 1 -race -count=1 ./...)

echo "=== [6/7] all 10 fuzz targets (3s each, F02) ==="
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

echo "=== [7/7] fail-closed selected tests (P1a-0..P1a-4 + P1b-1 + F03 self-tests) ==="
python3 scripts/verify_selected_tests.py --dir . --pkg . --run '^TestP1a0_' \
  --expect 'TestP1a0_A01_A02_A03_A04_RequiredAndPathRules,TestP1a0_B01_B02_B03_B04_B05_OptionalAndNullability,TestP1a0_C01_to_C07_OutputEnforcementLoopback,TestP1a0_C04_OutputSerializationDoesNotMutateHandlerPointers,TestP1a0_NamedPointerTypeParity,TestP1a0_D01_to_D06_EffectiveBodyLimitLoopback'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/openapi --run '^TestP1a1_' \
  --expect 'TestP1a1_A02_A03_A05_EntrypointSelectionAndFailClosed,TestP1a1_B01_to_B05_MethodsPathsCollisionsAndHead,TestP1a1_C01_to_C10_WireTypesConstraintsAndPrivacy,TestP1a1_D01_to_D05_BodyPresenceSectionsAndHeaders,TestP1a1_E01_to_E06_ResponsesErrorsAndMasking,TestP1a1_F01_to_F05_SecurityAuthAndDynamicContracts,TestP1a1_G01_to_G03_G06_DeterminismIsolationRefsAndOAS311,TestP1a1_H01_RealWireParityLoopback,TestP1a1_H02_NegativeSchemaValidation'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/openapicompat --run '^TestP1a2_' \
  --expect 'TestP1a2_A01_to_A08_FreshInputProjectionAndDeterminism,TestP1a2_B01_to_B09_RealOASDiffAndSafeAdapter,TestP1a2_C01_to_C12_DirectionalAndRealWireParity,TestP1a2_D04_D06_D07_DecisionSynthesisAndMultiApp'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/cli --run '^TestP1a2_' \
  --expect 'TestP1a2_D01_to_D10_CLIDiffOpenAPI'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/sdkgen --run '^TestP1a3_' \
  --expect 'TestP1a3_A01_to_A07_InputProjectionAndFreshness,TestP1a3_B01_to_B09_TypeScriptTypeContracts,TestP1a3_C01_to_C11_RealHTTPE2E,TestP1a3_D02_to_D11_DeterminismSafetyAndManifest'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/cli --run '^TestP1a3_' \
  --expect 'TestP1a3_D01_D03_D04_D07_CLIGenSDK'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/sdkgen --run '^TestP1a4_' \
  --expect 'TestP1a4_A01_to_A07_GeneratorAndBinding,TestP1a4_B01_to_B09_RequestValidation,TestP1a4_C01_to_C11_ResponseAndProblemValidation,TestP1a4_D01_to_D06_TransportSREAndBrowser,TestP1a4_E01_to_E08_CompatManifestAndRegression'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/verify --run '^TestP1b1_Group' \
  --expect 'TestP1b1_GroupA_PlanAndModes,TestP1b1_GroupB_SemanticsAndRatchet,TestP1b1_GroupC_ContractAndGeneration,TestP1b1_GroupD_SafetyAndTrust,TestP1b1_GroupE_AgentInterface,TestP1b1_GroupF_F03_FailClosedTestStream,TestP1b1_GroupF_F08_P1a4WireContractRegression'
python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/cli --run '^TestP1b1_' \
  --expect 'TestP1b1_CLI_VerifyE2E'

# F03: fail-closed negative self-tests (0 matched, skip-only, truncated)
if python3 scripts/verify_selected_tests.py --dir tools --pkg ./internal/verify --run '^TestDoesNotExist_P1b1$' --expect 'TestDoesNotExist_P1b1' >/dev/null 2>&1; then
  echo "ERROR: F03 non-existent test ID unexpectedly returned 0"
  exit 1
fi
tmp_stream="$(mktemp)"
trap 'rm -f "${tmp_stream}"' EXIT
printf '{"Action":"run","Test":"TestOnlySkipped"}\n{"Action":"skip","Test":"TestOnlySkipped"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestOnlySkipped' >/dev/null 2>&1; then
  echo "ERROR: F03 skip-only stream unexpectedly returned 0"
  exit 1
fi
printf '{"Action":"run","Test":"TestTruncated"}\n' > "${tmp_stream}"
if python3 scripts/verify_selected_tests.py --json-input "${tmp_stream}" --expect 'TestTruncated' >/dev/null 2>&1; then
  echo "ERROR: F03 truncated stream unexpectedly returned 0"
  exit 1
fi
echo "P1b1-F03 (fail-closed test selection): OK"

echo "=== verify_p1b1.sh: ALL CHECKS PASSED ==="
