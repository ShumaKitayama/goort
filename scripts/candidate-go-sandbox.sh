#!/bin/bash
set -euo pipefail

# The controller installs this wrapper and its configuration outside the checkout.
wrapper_dir="$(dirname -- "$0")"
goroot="$(<"$wrapper_dir/goroot")"
workspace="$(<"$wrapper_dir/workspace")"
cwd="$(pwd -P)"
case "$cwd/" in
  "$workspace/"*) ;;
  *) printf '%s\n' 'candidate Go command must run inside the candidate checkout' >&2; exit 1 ;;
esac

args=(
  --unshare-all --die-with-parent --new-session --cap-drop ALL
  --clearenv --proc /proc --dev /dev --tmpfs /tmp
  --ro-bind /usr /usr
)
for system_path in /bin /lib /lib64 /etc/ld.so.cache; do
  if [[ -e "$system_path" ]]; then
    args+=(--ro-bind "$system_path" "$system_path")
  fi
done
args+=(
  --ro-bind "$goroot" "$goroot" --ro-bind "$workspace" "$workspace"
  --bind "$HOME" "$HOME" --bind "$GOPATH" "$GOPATH" --bind "$TMPDIR" "$TMPDIR"
  --bind "$GOCACHE" "$GOCACHE" --ro-bind "$GOMODCACHE" "$GOMODCACHE"
  --setenv PATH "$goroot/bin:/usr/bin:/bin" --setenv HOME "$HOME" --setenv GOPATH "$GOPATH"
  --setenv TMPDIR "$TMPDIR" --setenv GOCACHE "$GOCACHE" --setenv GOMODCACHE "$GOMODCACHE"
  --setenv GOENV off --setenv GOTOOLCHAIN local --setenv CGO_ENABLED 0
  --setenv GOWORK off --setenv GOPROXY off --setenv GOPACKAGESDRIVER off
)
for name in GOOS GOARCH; do
  if [[ -n "${!name:-}" ]]; then
    args+=(--setenv "$name" "${!name}")
  fi
done
exec /usr/bin/bwrap "${args[@]}" --chdir "$cwd" -- "$goroot/bin/go" "$@"
