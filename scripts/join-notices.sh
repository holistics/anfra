#!/usr/bin/env bash
set -euo pipefail

# Writes the third-party notices one target's anfra embeds, which `anfra
# licenses` prints: a title, anfra's own list (third_party_notices/anfra/), then
# anfra-canal's and anfra-node's, as scripts/sidecar-notices.sh downloaded them
# into <sidecar notices>, each headed by its name and pinned version; each list
# is followed by its license files, each under a line naming its path. The same
# for every target but the title. The release runs it.
#
#   scripts/join-notices.sh linux-x64 0.40.0 sidecars/notices internal/licenses/files/THIRD_PARTY_NOTICES.txt

target="${1:?usage: scripts/join-notices.sh <target> <version> <sidecar notices> <out>}"
version="${2:?}"
sidecars="${3:?}"
out="${4:?}"

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }

# The folder each part is read from.
folder() { # <name>
  if [ "$1" = anfra ]; then echo "$root/third_party_notices/anfra"; else echo "$sidecars/$1"; fi
}
for name in anfra anfra-canal anfra-node; do
  [ -s "$(folder "$name")/index.txt" ] ||
    { echo "$(folder "$name")/index.txt is missing: run pnpm notices:generate for anfra's, scripts/sidecar-notices.sh for the sidecars'" >&2; exit 1; }
done

banner() {
  printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
}
title="anfra $version ($target) third-party notices"
{
  echo "$title"
  echo "${title//?/=}"
  for name in anfra anfra-canal anfra-node; do
    dir="$(folder "$name")"
    # anfra's list follows the title, which names it.
    if [ "$name" = anfra ]; then echo; else banner "$name $(pin "${name//-/_}" | sed "s/^$name-v//")"; fi
    cat "$dir/index.txt"
    (cd "$dir" && find . -type f ! -name index.txt | sed 's|^\./||' | LC_ALL=C sort) | while read -r file; do
      banner "$name/$file"
      cat "$dir/$file"
    done
  done
} >"$out"
