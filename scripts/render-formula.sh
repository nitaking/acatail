#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
  echo 'Usage: bash scripts/render-formula.sh <version-tag> <checksums.txt>' >&2
  exit 2
fi

tag="$1"
checksums="$2"
version="${tag#v}"

digest() {
  awk -v file="acatail_$1.tar.gz" '$2 == file { print $1 }' "$checksums"
}

for target in darwin_arm64 darwin_amd64 linux_arm64 linux_amd64; do
  if [[ -z "$(digest "$target")" ]]; then
    echo "checksums.txt has no entry for acatail_$target.tar.gz" >&2
    exit 1
  fi
done

cat <<EOF
class Acatail < Formula
  desc "Terminal log viewer for Azure Container Apps and Jobs"
  homepage "https://github.com/nitaking/acatail"
  version "$version"

  on_macos do
    on_arm do
      url "https://github.com/nitaking/acatail/releases/download/$tag/acatail_darwin_arm64.tar.gz"
      sha256 "$(digest darwin_arm64)"
    end
    on_intel do
      url "https://github.com/nitaking/acatail/releases/download/$tag/acatail_darwin_amd64.tar.gz"
      sha256 "$(digest darwin_amd64)"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/nitaking/acatail/releases/download/$tag/acatail_linux_arm64.tar.gz"
      sha256 "$(digest linux_arm64)"
    end
    on_intel do
      url "https://github.com/nitaking/acatail/releases/download/$tag/acatail_linux_amd64.tar.gz"
      sha256 "$(digest linux_amd64)"
    end
  end

  def install
    bin.install "acatail"
  end

  test do
    assert_match "Usage: acatail", shell_output("#{bin}/acatail --help 2>&1")
  end
end
EOF
