#!/usr/bin/env bash
set -euo pipefail

# Downloads the sidecars' third-party notices, as their repos commit them, at the
# tags manifest.yml pins, into <dir>/anfra-canal/ and <dir>/anfra-node/, for
# scripts/join-notices.sh. Each repo writes and checks its own notices; anfra
# keeps none of theirs. The release runs it beside the sidecars' binaries, with
# GH_TOKEN able to read both repos (docs/implementations/third-party-notices.md).
#
#   scripts/sidecar-notices.sh sidecars/notices

out="${1:?usage: scripts/sidecar-notices.sh <dir>}"
root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }
mkdir -p "$out"

fetch() { # <name> <repo> <tag> <folder in the repo>
  local to="$out/$1" parent sha
  parent="$(dirname "$4")"
  [ "$parent" != . ] || parent=""
  sha="$(gh api "repos/$2/contents/$parent?ref=$3" -q ".[] | select(.name == \"$(basename "$4")\" and .type == \"dir\") | .sha")" && [ -n "$sha" ] ||
    { echo "Couldn't read $4/ from $2 at $3: pin, in manifest.yml, a release that has its notices committed" >&2; exit 1; }
  rm -rf "$to"
  # Each file's git hash and path, then the files, eight at a time.
  gh api "repos/$2/git/trees/$sha?recursive=1" \
    -q 'if .truncated then error("the list of files came back cut short") else .tree[] | select(.type == "blob") | "\(.sha)\t\(.path)" end' >"$out/$1.list"
  cut -f2 "$out/$1.list" | while read -r path; do mkdir -p "$(dirname "$to/$path")"; done
  # shellcheck disable=SC2016 # expanded by the inner bash
  tr '\t' '\n' <"$out/$1.list" | xargs -n 2 -P 8 bash -c \
    'gh api "repos/'"$2"'/git/blobs/$0" -H "Accept: application/vnd.github.raw" >"'"$to"'/$1"'
  rm "$out/$1.list"
  [ -s "$to/index.txt" ] || { echo "$4/ from $2 at $3 has no index.txt" >&2; exit 1; }
  echo "fetched $to/, from $2 at $3: $(find "$to" -type f | wc -l | tr -d ' ') files"
}
fetch anfra-canal holistics/canal "$(pin anfra_canal)" third_party_notices
fetch anfra-node holistics/holistics-core "$(pin anfra_node)" apps/anfra-node/third_party_notices
