#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$(go env GOROOT)/bin:$PATH" GOWORK=off
export GOORT_OASDIFF_BIN="${GOORT_OASDIFF_BIN:-/tmp/goort-p1a2-tools/oasdiff}"
export GOORT_SDKGEN_DIR="${GOORT_SDKGEN_DIR:-/tmp/goort-p1a4-tools}"
export GOORT_OASDIFF_SHA256=c76cdd3f75b2c3d87683538e113dc3a20018e83015efcfcff151d5330cd33a40
test "$(go version)" = "go version go1.27.4 darwin/arm64"
test "$(node -v)" = v26.12.0
test "$(npm -v)" = 11.20.0
test "$(python3 -V)" = "Python 3.14.8"
test "$(shasum -a 256 "$GOORT_OASDIFF_BIN" | awk '{print $1}')" = "$GOORT_OASDIFF_SHA256"
cmp tools/sdkgen/package-lock.json "$GOORT_SDKGEN_DIR/package-lock.json"
test "$(go list -m all)" = github.com/ShumaKitayama/goort
case "${1:-all}" in
    all) bash scripts/verify_p1b1.sh ;;
    public) echo "Regression suite NOT_RUN in public-only mode" ;;
    *) exit 2 ;;
esac
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
cd benchmarks/evaluation
evidence=../../docs/evidence/p1b3a
python3 -B freeze.py > "$out/digest"
cmp "$out/digest" "$evidence/protocol-digest.json"
python3 -B schedule.py > "$out/order"
cmp schedule.json "$out/order"
python3 -B schema.py > "$out/schema"
cmp run-record.schema.json "$out/schema"
python3 -B export_test.py
python3 -B materialize.py --verify
python3 -B selftest.py > "$out/results"
cmp "$evidence/scorer-selftest-results.json" "$out/results"
echo "Public protocol verified. Private oracle BLOCKED. Main trials NOT_RUN."
