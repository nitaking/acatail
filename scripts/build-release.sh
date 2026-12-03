#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo "Usage: bash scripts/build-release.sh <output-directory>" >&2
  exit 2
fi

mkdir -p "$1"
output="$(cd "$1" && pwd)"
root="$(cd "$(dirname "$0")/.." && pwd)"
build="$(mktemp -d)"
trap 'rm -rf "$build"' EXIT
cd "$root"

archives=()
build_flags=(-trimpath)
mkdir "$build/bin"
# Malt links the prebuilt files in the archive's bin directory.
ln -s ../azlogtail "$build/bin/atail"
if [[ -n "${ACATAIL_VERSION:-}" ]]; then
  build_flags+=("-ldflags=-X github.com/nitaking/acatail/internal/azlogtail.releaseVersion=$ACATAIL_VERSION")
fi
for target in darwin/amd64 darwin/arm64 linux/amd64 linux/arm64; do
  os="${target%/*}"
  arch="${target#*/}"
  CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build "${build_flags[@]}" -o "$build/azlogtail" ./cmd/azlogtail
  cp "$build/azlogtail" "$build/acatail"
  for name in azlogtail acatail; do
    archive="${name}_${os}_${arch}.tar.gz"
    files=("$name")
    if [[ "$name" == azlogtail ]]; then
      files+=(bin/atail)
    fi
    tar -czf "$output/$archive" -C "$build" "${files[@]}"
    archives+=("$archive")
  done
done

cd "$output"
if command -v sha256sum >/dev/null; then
  sha256sum "${archives[@]}" > checksums.txt
else
  shasum -a 256 "${archives[@]}" > checksums.txt
fi
