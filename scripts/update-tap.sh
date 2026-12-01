#!/usr/bin/env bash
set -euo pipefail

tag="${1:-}"
if [[ $# -ne 1 || ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Usage: mise run tap -- v0.3.0' >&2
  exit 2
fi

tap_repo=nitaking/homebrew-tap
formula_path=Formula/acatail.rb
root="$(cd "$(dirname "$0")/.." && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

gh release download "$tag" -R nitaking/acatail -p checksums.txt -D "$scratch"
bash "$root/scripts/render-formula.sh" "$tag" "$scratch/checksums.txt" > "$scratch/acatail.rb"

if gh api "repos/$tap_repo/contents/$formula_path" -H 'Accept: application/vnd.github.raw+json' > "$scratch/current.rb" 2>/dev/null &&
  cmp -s "$scratch/current.rb" "$scratch/acatail.rb"; then
  echo "$tap_repo already has the formula for $tag."
  exit 0
fi

sha="$(gh api "repos/$tap_repo/contents/$formula_path" --jq .sha 2>/dev/null || true)"
args=(-f message="acatail $tag" -f "content=$(base64 < "$scratch/acatail.rb" | tr -d '\n')")
if [[ -n "$sha" ]]; then
  args+=(-f sha="$sha")
fi
gh api -X PUT "repos/$tap_repo/contents/$formula_path" "${args[@]}" --jq '.commit.html_url'
