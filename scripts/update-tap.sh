#!/usr/bin/env bash
set -euo pipefail

tag="${1:-}"
if [[ $# -ne 1 || ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Usage: mise run tap -- v0.3.0' >&2
  exit 2
fi

tap_repo=nitaking/homebrew-tap
root="$(cd "$(dirname "$0")/.." && pwd)"
scratch="$(mktemp -d)"
trap 'rm -rf "$scratch"' EXIT

gh release download "$tag" -R nitaking/azlogtail -p checksums.txt -D "$scratch"
for name in azlogtail acatail; do
  bash "$root/scripts/render-formula.sh" "$tag" "$scratch/checksums.txt" "$name" > "$scratch/$name.rb"
done

for name in azlogtail acatail; do
  formula_path="Formula/$name.rb"
  if gh api "repos/$tap_repo/contents/$formula_path" -H 'Accept: application/vnd.github.raw+json' > "$scratch/current.rb" 2>/dev/null &&
    cmp -s "$scratch/current.rb" "$scratch/$name.rb"; then
    echo "$tap_repo already has the $name formula for $tag."
    continue
  fi
  sha="$(gh api "repos/$tap_repo/contents/$formula_path" --jq .sha 2>/dev/null || true)"
  args=(-f message="$name $tag" -f "content=$(base64 < "$scratch/$name.rb" | tr -d '\n')")
  if [[ -n "$sha" ]]; then
    args+=(-f sha="$sha")
  fi
  gh api -X PUT "repos/$tap_repo/contents/$formula_path" "${args[@]}" --jq '.commit.html_url'
done
