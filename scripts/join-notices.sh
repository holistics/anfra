#!/usr/bin/env bash
set -euo pipefail

# Writes the third-party notices one target's anfra embeds, which `anfra
# licenses` prints: a title, then each folder of third_party_notices/, anfra's
# own, anfra-canal's and anfra-node's, the same for every target: its
# index.txt, under a heading for the sidecars', then each license file under a
# line naming its path. The release
# runs it; scripts/notices.sh writes those folders.
#
#   scripts/join-notices.sh linux-x64 0.40.0 internal/licenses/files/THIRD_PARTY_NOTICES.txt

target="${1:?usage: scripts/join-notices.sh <target> <version> <out>}"
version="${2:?}"
out="${3:?}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
dir="$root/third_party_notices"
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }

# Each sidecar's folder names the tag it was read at, which must be the pinned
# one: a pin moved without scripts/notices.sh run since would ship another
# version's notices.
check() { # <folder> <pinned tag>
  [ -f "$dir/$1/index.txt" ] || { echo "$dir/$1/ is missing: run pnpm notices:generate, and commit what it writes" >&2; exit 1; }
  [ "$1" = anfra ] || [ "$(cat "$dir/$1/VERSION" 2>/dev/null)" = "$2" ] ||
    { echo "$dir/$1/ is for \"$(cat "$dir/$1/VERSION" 2>/dev/null)\", not \"$2\": run pnpm notices:generate, and commit what it writes" >&2; exit 1; }
}
check anfra ""
check anfra-canal "$(pin anfra_canal)"
check anfra-node "$(pin anfra_node)"

banner() {
  printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
}
title="anfra $version ($target) third-party notices"
# anfra's list follows the title, which names it; each sidecar's part is headed
# by its name and the version its folder was copied at.
heading() { # <folder>
  echo "$1 $(sed "s/^$1-v//" "$dir/$1/VERSION")"
}
{
  echo "$title"
  echo "${title//?/=}"
  for folder in anfra anfra-canal anfra-node; do
    if [ "$folder" = anfra ]; then echo; else banner "$(heading "$folder")"; fi
    cat "$dir/$folder/index.txt"
    (cd "$dir" && find "$folder" -type f ! -name index.txt ! -name VERSION | LC_ALL=C sort) | while read -r file; do
      banner "$file"
      cat "$dir/$file"
    done
  done
} >"$out"
