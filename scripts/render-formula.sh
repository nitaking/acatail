#!/usr/bin/env bash
set -euo pipefail

name="${3:-azlogtail}"
if [[ $# -lt 2 || $# -gt 3 || ( "$name" != azlogtail && "$name" != acatail ) ]]; then
  echo 'Usage: bash scripts/render-formula.sh <version-tag> <checksums.txt> [azlogtail|acatail]' >&2
  exit 2
fi

tag="$1"
checksums="$2"
version="${tag#v}"
formula_class="$(tr '[:lower:]' '[:upper:]' <<< "${name:0:1}")${name:1}"
alias_install=""
alias_test=""
if [[ "$name" == azlogtail ]]; then
  alias_install='    bin.install_symlink "azlogtail" => "atail"'
  alias_test="    assert_equal \"$name $tag\", shell_output(\"#{bin}/atail --version\").strip"
fi

digest() {
  awk -v file="${name}_$1.tar.gz" '$2 == file { print $1 }' "$checksums"
}

for target in darwin_arm64 darwin_amd64 linux_arm64 linux_amd64; do
  if [[ -z "$(digest "$target")" ]]; then
    echo "checksums.txt has no entry for ${name}_$target.tar.gz" >&2
    exit 1
  fi
done

cat <<EOF
class $formula_class < Formula
  desc "Terminal log viewer for Azure Container Apps, Jobs, and App Service"
  homepage "https://github.com/nitaking/azlogtail"
  version "$version"

  on_macos do
    on_arm do
      url "https://github.com/nitaking/azlogtail/releases/download/$tag/${name}_darwin_arm64.tar.gz"
      sha256 "$(digest darwin_arm64)"
    end
    on_intel do
      url "https://github.com/nitaking/azlogtail/releases/download/$tag/${name}_darwin_amd64.tar.gz"
      sha256 "$(digest darwin_amd64)"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/nitaking/azlogtail/releases/download/$tag/${name}_linux_arm64.tar.gz"
      sha256 "$(digest linux_arm64)"
    end
    on_intel do
      url "https://github.com/nitaking/azlogtail/releases/download/$tag/${name}_linux_amd64.tar.gz"
      sha256 "$(digest linux_amd64)"
    end
  end

  def install
    bin.install "$name"
$alias_install
  end

  test do
    assert_equal "$name $tag", shell_output("#{bin}/$name --version").strip
$alias_test
  end
end
EOF
