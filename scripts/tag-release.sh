#!/usr/bin/env bash
set -euo pipefail

tag="${1:-}"
if [[ $# -ne 1 || ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
  echo 'Usage: mise run release -- v0.2.1' >&2
  exit 2
fi

if [[ -n "$(git status --porcelain --untracked-files=no)" ]]; then
  echo 'Commit or stash tracked changes before releasing.' >&2
  exit 1
fi

commit="$(git rev-parse HEAD)"
remote_main="$(git ls-remote --exit-code origin refs/heads/main | cut -f1)"
if [[ "$commit" != "$remote_main" ]]; then
  echo 'Release from the commit already on origin/main.' >&2
  exit 1
fi

remote_tag="$(git ls-remote origin "refs/tags/$tag")"
if git show-ref --verify --quiet "refs/tags/$tag" || [[ -n "$remote_tag" ]]; then
  echo "Tag $tag already exists." >&2
  exit 1
fi

env -u GOROOT go test ./...
git tag -a "$tag" "$commit" -m "azlogtail $tag"
git push origin "refs/tags/$tag"
