#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 1 ]]; then
  echo 'Usage: bash scripts/release-notes.sh <version-tag>' >&2
  exit 2
fi

tag="$1"
version="${tag#v}"
changelog="$(cd "$(dirname "$0")/.." && pwd)/CHANGELOG.md"

notes="$(awk -v version="$version" '
  /^## \[/ {
    if (found) exit
    found = index($0, "## [" version "]") == 1
    next
  }
  found { print }
' "$changelog")"

notes="$(printf '%s\n' "$notes" | awk 'NF { blank = 0 } !NF { blank++ } blank < 2 && (NR > 1 || NF)')"
if [[ -z "${notes//[[:space:]]/}" ]]; then
  echo "CHANGELOG.md has no section for $version. Add it before releasing." >&2
  exit 1
fi

heading="$(grep -m1 "^## \[$version\]" "$changelog")"
anchor="$(printf '%s' "${heading#\#\# }" | tr '[:upper:]' '[:lower:]' | tr -d '[].' | tr ' ' '-')"
printf '%s\n\nFull changelog: https://github.com/nitaking/azlogtail/blob/main/CHANGELOG.md#%s\n' "$notes" "$anchor"
