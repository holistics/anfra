#!/usr/bin/env bash
# The docs that `anfra docs` serves, built from the docs bundles manifest.yml pins: a release of
# holistics/amql-landing for the AML and AQL docs, and one of holistics/anfra-docs for anfra's.
# Everything it writes is in .docs/ (git-ignored).
#
#   scripts/docs.sh fetch   download the pinned bundles into .docs/bundles/, replacing others
#   scripts/docs.sh build   the same, then build the docs from them, as .docs/docs.gob.gz, which an
#                           anfra built from source reads and a release embeds
#
# To build with your own bundle instead, name the folder that a docs repo's
# `pnpm export-docs --out <folder>` wrote, in ANFRA_DOCS_AMQL_GUIDES_DIR or
# ANFRA_DOCS_ANFRA_DOCS_DIR. That bundle isn't downloaded, or held to its pin.
#
# Downloads with gh, from releases that are private: `gh auth login` as an account that can read
# both repos. It downloads nothing when .docs/bundles/ holds the pinned bundles already.
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."

dir="$PWD/.docs/bundles"

# The bundle's name, its key under docs: in manifest.yml, its GitHub repo, and the variable naming
# your own (scripts/docs-corpus reads it).
bundles=(
  "amql-guides amql holistics/amql-landing ANFRA_DOCS_AMQL_GUIDES_DIR"
  "anfra-docs anfra holistics/anfra-docs ANFRA_DOCS_ANFRA_DOCS_DIR"
)

usage() { sed -n '2,/^set /{/^set /d;s/^# \{0,1\}//;p;}' "$0" >&2; exit 2; }

# The release tag manifest.yml pins for a key under docs:, e.g. docs-2026.12.23-ed64545.
pin() {
  local tag
  tag=$(sed -n "/^docs:/,/^[^ #]/s/^  $1: *\([^ #]*\).*/\1/p" manifest.yml)
  [ -n "$tag" ] || { echo "manifest.yml pins no docs.$1" >&2; exit 1; }
  echo "$tag"
}

# The release a downloaded bundle says it is, or nothing if there's no bundle.
tag_of() { sed -n 's/^ *"tag": *"\([^"]*\)".*/\1/p' "$1/bundle.json" 2>/dev/null || true; }

download() {
  local name=$1 repo=$2 tag=$3 tmp got
  command -v gh >/dev/null || { echo "downloading $name needs gh (https://cli.github.com), logged in as an account that can read $repo" >&2; exit 1; }
  echo "Downloading $name.tar.gz from $repo's release $tag ..."
  mkdir -p "$dir"
  tmp=$(mktemp -d "$dir/.download.XXXXXX")
  if ! gh release download -R "$repo" "$tag" -p "$name.tar.gz" -D "$tmp"; then
    rm -rf "$tmp"
    echo "could not download $name.tar.gz from $repo's release $tag: can the account gh is logged in as read $repo?" >&2
    exit 1
  fi
  mkdir "$tmp/bundle"
  tar -xzf "$tmp/$name.tar.gz" -C "$tmp/bundle"
  got=$(tag_of "$tmp/bundle")
  if [ "$got" != "$tag" ]; then
    rm -rf "$tmp"
    echo "$name.tar.gz in $repo's release $tag says it is ${got:-no release}, not $tag" >&2
    exit 1
  fi
  rm -rf "${dir:?}/$name"
  mv "$tmp/bundle" "$dir/$name"
  rm -rf "$tmp"
}

mode=${1:-}
case "$mode" in fetch | build) ;; *) usage ;; esac

for b in "${bundles[@]}"; do
  read -r name key repo dir_var <<<"$b"
  if [ -n "${!dir_var:-}" ]; then echo "$name: $dir_var names your own, ${!dir_var}"; continue; fi
  tag=$(pin "$key")
  if [ "$(tag_of "$dir/$name")" = "$tag" ]; then echo "$name: $tag, as pinned"; else download "$name" "$repo" "$tag"; fi
  export "$dir_var=$dir/$name"
done

[ "$mode" = fetch ] || go run ./scripts/docs-corpus -out .docs
