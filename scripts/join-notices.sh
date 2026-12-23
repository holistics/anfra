#!/usr/bin/env bash
set -euo pipefail

# Writes the third-party notices one target's anfra embeds, which `anfra
# licenses` prints: a title, then third_party_notices/'s files as they are,
# anfra's own, anfra-canal's and anfra-node's, the same for every target.
# The release runs it; scripts/notices.sh writes those files.
#
#   scripts/join-notices.sh linux-x64 0.40.0 internal/licenses/files/THIRD_PARTY_NOTICES.txt

target="${1:?usage: scripts/join-notices.sh <target> <version> <out>}"
version="${2:?}"
out="${3:?}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$root/third_party_notices"
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }
canal="$dir/anfra-canal.txt"
node="$dir/anfra-node.txt"

# Each sidecar's file names its version on its first line, which must be the
# pinned one: a pin moved without scripts/notices.sh run since would ship
# another version's notices.
check() { # <file> <expected first line>
  [ -f "$1" ] || { echo "$1 is missing: run scripts/notices.sh, and commit what it writes" >&2; exit 1; }
  [ "$(head -n1 "$1")" = "$2" ] || { echo "$1 is for \"$(head -n1 "$1")\", not \"$2\": run scripts/notices.sh, and commit what it writes" >&2; exit 1; }
}
canal_tag="$(pin anfra_canal)"
node_tag="$(pin anfra_node)"
check "$canal" "anfra-canal ${canal_tag#anfra-canal-v} third-party notices"
check "$node" "anfra-node ${node_tag#anfra-node-v} third-party notices"
[ -s "$dir/anfra.txt" ] || { echo "$dir/anfra.txt is missing: run scripts/notices.sh, and commit what it writes" >&2; exit 1; }

title="anfra $version ($target) third-party notices"
{
  echo "$title"
  echo "${title//?/=}"
  echo
  cat "$dir/anfra.txt"
  echo
  cat "$canal"
  echo
  cat "$node"
} >"$out"
