#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "Usage: $0 <A|B|C> <ABSOLUTE_EMPTY_DEST>" >&2
  exit 2
}

if [ "$#" -ne 2 ]; then
  usage
fi

ARM="$1"
DEST="$2"

case "${ARM}" in
  A|B|C) ;;
  *)
    echo "ERROR: invalid ARM ${ARM} (expected A, B, or C)" >&2
    usage
    ;;
esac

case "${DEST}" in
  /*) ;;
  *)
    echo "ERROR: DEST must be an absolute path (got ${DEST})" >&2
    exit 2
    ;;
esac

if [ "${DEST}" = "/" ]; then
  echo "ERROR: DEST cannot be /" >&2
  exit 2
fi

if [ -L "${DEST}" ]; then
  echo "ERROR: DEST must not be a symlink: ${DEST}" >&2
  exit 2
fi

if [ -e "${DEST}" ]; then
  if [ ! -d "${DEST}" ]; then
    echo "ERROR: DEST exists and is not a directory: ${DEST}" >&2
    exit 2
  fi
  if [ -n "$(ls -A "${DEST}")" ]; then
    echo "ERROR: DEST directory is not empty: ${DEST}" >&2
    exit 2
  fi
else
  mkdir -p "${DEST}"
fi

FIXTURES_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)"
REPO_ROOT="$(cd "${FIXTURES_DIR}/../../.." && pwd -P)"
PINNED_COMMIT="41f786170cfce0aa247a6c4df707449dd8d52cba"

case "${DEST}" in
  "${FIXTURES_DIR}"|"${FIXTURES_DIR}"/*)
    echo "ERROR: DEST must be outside ${FIXTURES_DIR}" >&2
    exit 2
    ;;
esac

copy_allowlisted() {
  local src_rel="$1"
  local dst_rel="$2"
  local src="${FIXTURES_DIR}/${src_rel}"
  local dst="${DEST}/${dst_rel}"

  if [ -L "${src}" ] || [ ! -f "${src}" ]; then
    echo "ERROR: allowlisted source missing or symlinked: ${src_rel}" >&2
    exit 1
  fi
  mkdir -p "$(dirname "${dst}")"
  cp "${src}" "${dst}"
  if [ -x "${src}" ]; then
    chmod 0755 "${dst}"
  else
    chmod 0644 "${dst}"
  fi
}

SHARED_FRONTEND_FILES=(
  "shared/frontend/package.json:frontend/package.json"
  "shared/frontend/package-lock.json:frontend/package-lock.json"
  "shared/frontend/tsconfig.json:frontend/tsconfig.json"
  "shared/frontend/vite.config.ts:frontend/vite.config.ts"
  "shared/frontend/index.html:frontend/index.html"
  "shared/frontend/src/main.tsx:frontend/src/main.tsx"
)

HUMA_STARTER_FILES=(
  "shared/huma/scripts/generate.mjs:scripts/generate.mjs"
  "shared/huma/backend/go.mod:backend/go.mod"
  "shared/huma/backend/go.sum:backend/go.sum"
  "shared/huma/backend/cmd/server/main.go:backend/cmd/server/main.go"
  "shared/huma/backend/cmd/server/main_test.go:backend/cmd/server/main_test.go"
  "shared/huma/backend/internal/fixtureauth/auth.go:backend/internal/fixtureauth/auth.go"
  "shared/huma/backend/internal/tasks/routes.go:backend/internal/tasks/routes.go"
  "shared/huma/backend/internal/tasks/store.go:backend/internal/tasks/store.go"
  "shared/huma/contracts/openapi.json:contracts/openapi.json"
  "shared/huma/frontend/src/App.tsx:frontend/src/App.tsx"
  "shared/huma/frontend/src/gen/sdk/index.ts:frontend/src/gen/sdk/index.ts"
  "shared/huma/frontend/src/gen/sdk/runtime.ts:frontend/src/gen/sdk/runtime.ts"
  "shared/huma/frontend/src/gen/sdk/sdk.gen.ts:frontend/src/gen/sdk/sdk.gen.ts"
  "shared/huma/frontend/src/gen/sdk/types.gen.ts:frontend/src/gen/sdk/types.gen.ts"
  "shared/huma/frontend/src/gen/sdk/valibot.gen.ts:frontend/src/gen/sdk/valibot.gen.ts"
)

ARM_A_FILES=(
  "arm-a/README.md:README.md"
  "arm-a/public.sh:public.sh"
)

ARM_B_FILES=(
  "arm-b/README.md:README.md"
  "arm-b/AGENTS.md:AGENTS.md"
  "arm-b/docs/repair-guide.md:docs/repair-guide.md"
  "arm-b/harness/contract-harness.mjs:harness/contract-harness.mjs"
  "arm-b/public.sh:public.sh"
)

ARM_C_FILES=(
  "arm-c/frontend/src/gen/sdk/goort-sdk.manifest.json:frontend/src/gen/sdk/goort-sdk.manifest.json"
  "arm-c/README.md:README.md"
  "arm-c/AGENTS.md:AGENTS.md"
  "arm-c/public.sh:public.sh"
  "arm-c/backend/go.mod:backend/go.mod"
  "arm-c/backend/cmd/server/main.go:backend/cmd/server/main.go"
  "arm-c/backend/cmd/server/main_test.go:backend/cmd/server/main_test.go"
  "arm-c/backend/internal/fixtureauth/auth.go:backend/internal/fixtureauth/auth.go"
  "arm-c/backend/internal/tasks/routes.go:backend/internal/tasks/routes.go"
  "arm-c/backend/internal/tasks/store.go:backend/internal/tasks/store.go"
  "arm-c/backend/.goort/contracts/tasks-api/_app.json:backend/.goort/contracts/tasks-api/_app.json"
  "arm-c/backend/.goort/contracts/tasks-api/tasks.list.json:backend/.goort/contracts/tasks-api/tasks.list.json"
  "arm-c/contracts/openapi.json:contracts/openapi.json"
  "arm-c/frontend/src/App.tsx:frontend/src/App.tsx"
  "arm-c/frontend/src/gen/sdk/goort-runtime.gen.ts:frontend/src/gen/sdk/goort-runtime.gen.ts"
  "arm-c/frontend/src/gen/sdk/goort-validators.gen.ts:frontend/src/gen/sdk/goort-validators.gen.ts"
  "arm-c/frontend/src/gen/sdk/index.ts:frontend/src/gen/sdk/index.ts"
  "arm-c/frontend/src/gen/sdk/sdk.gen.ts:frontend/src/gen/sdk/sdk.gen.ts"
  "arm-c/frontend/src/gen/sdk/types.gen.ts:frontend/src/gen/sdk/types.gen.ts"
  "arm-c/frontend/src/gen/sdk/valibot.gen.ts:frontend/src/gen/sdk/valibot.gen.ts"
)

for mapping in "${SHARED_FRONTEND_FILES[@]}"; do
  copy_allowlisted "${mapping%%:*}" "${mapping#*:}"
done

case "${ARM}" in
  A)
    for mapping in "${HUMA_STARTER_FILES[@]}" "${ARM_A_FILES[@]}"; do
      copy_allowlisted "${mapping%%:*}" "${mapping#*:}"
    done
    ;;
  B)
    for mapping in "${HUMA_STARTER_FILES[@]}" "${ARM_B_FILES[@]}"; do
      copy_allowlisted "${mapping%%:*}" "${mapping#*:}"
    done
    chmod 0755 "${DEST}/harness/contract-harness.mjs"
    ;;
  C)
    for mapping in "${ARM_C_FILES[@]}"; do
      copy_allowlisted "${mapping%%:*}" "${mapping#*:}"
    done

    tmp_archive="$(mktemp -d)"
    trap 'rm -rf "${tmp_archive}"' EXIT

    if ! git -C "${REPO_ROOT}" cat-file -e "${PINNED_COMMIT}^{commit}" 2>/dev/null; then
      echo "ERROR: pinned commit ${PINNED_COMMIT} not found in ${REPO_ROOT}" >&2
      exit 1
    fi

    git -C "${REPO_ROOT}" archive "${PINNED_COMMIT}" | tar -x -C "${tmp_archive}"

    GOORT_MINIMAL_ROOT_FILES=(
      "LICENSE"
      "go.mod"
      "app.go"
      "context.go"
      "error.go"
      "observer.go"
      "profile.go"
      "registry.go"
      "route.go"
      "sensitive.go"
    )
    mkdir -p "${DEST}/backend/_goort"
    for f in "${GOORT_MINIMAL_ROOT_FILES[@]}"; do
      if [ -L "${tmp_archive}/${f}" ] || [ ! -f "${tmp_archive}/${f}" ]; then
        echo "ERROR: pinned archive missing minimal root file ${f}" >&2
        exit 1
      fi
      cp "${tmp_archive}/${f}" "${DEST}/backend/_goort/${f}"
      chmod 0644 "${DEST}/backend/_goort/${f}"
    done

    while IFS= read -r rel_go; do
      src_go="${tmp_archive}/${rel_go}"
      dst_go="${DEST}/backend/_goort/${rel_go}"
      mkdir -p "$(dirname "${dst_go}")"
      cp "${src_go}" "${dst_go}"
      chmod 0644 "${dst_go}"
    done < <(cd "${tmp_archive}" && find internal -type f -name '*.go' ! -name '*_test.go' | sort)

    export PATH="$(go env GOROOT)/bin:${PATH}"
    mkdir -p "${DEST}/bin"
    (
      cd "${tmp_archive}/tools"
      GOWORK=off GOPROXY=off go build -trimpath -buildvcs=false -mod=readonly -o "${DEST}/bin/goort" ./cmd/goort
    )
    chmod 0755 "${DEST}/bin/goort"
    ;;
esac

chmod 0755 "${DEST}/public.sh"

# Fail-closed post-build hygiene checks: no .git, no symlinks, no .DS_Store/oracle leaks.
if [ -n "$(find "${DEST}" -name '.git' -o -name '.DS_Store')" ]; then
  echo "ERROR: forbidden .git or .DS_Store found in ${DEST}" >&2
  exit 1
fi
if [ -n "$(find "${DEST}" -type l)" ]; then
  echo "ERROR: symlink found in ${DEST}" >&2
  exit 1
fi

echo "Built Arm ${ARM} starter repository at ${DEST}"
