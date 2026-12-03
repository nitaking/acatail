#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo 'Usage: bash scripts/check-version.sh <command> <version-tag>' >&2
  exit 2
fi

read -r -a cmd <<< "$1"
last="${cmd[${#cmd[@]}-1]}"
name="${last##*/}"
if [[ "$name" == atail ]]; then
  name=azlogtail
fi
want="$name $2"
got="$("${cmd[@]}" --version)"
if [[ "$got" != "$want" ]]; then
  echo "::error::$1 --version printed '$got', want '$want'" >&2
  exit 1
fi
echo "$got"
