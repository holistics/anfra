#!/usr/bin/env bash
set -euo pipefail
# Byte order for sort, whatever the machine's locale: en_US's skips punctuation,
# so index.txt would differ from CI's.
export LC_ALL=C

# Writes the third-party notices every anfra ships into third_party_notices/,
# which is committed so a change in them shows in a diff
# (docs/implementations/third-party-notices.md):
#
# - anfra/, anfra's own: Go, its modules on every target, and the JS and fonts
#   of its pages and the SDK;
# - anfra-canal/ and anfra-node/, the sidecars' notices as their repos commit
#   them, at the tags manifest.yml pins, which VERSION names.
#
# Each folder's index.txt lists its projects; each project's license files are
# in a folder named after it, without its version, so a bump that keeps the
# license changes only index.txt.
#
# Run it, and commit what it changed, when go.mod, pnpm-lock.yaml or a
# sidecar's pin in manifest.yml changes:
#
#   pnpm notices:generate
#
# A sidecar's notices are read again only when its pin moved, which needs gh
# signed in with access to its private repo, or ANFRA_DIST_TOKEN. --check writes
# them too, then fails if they differ from the files it found, committed or
# not: CI's notices job runs it (pnpm notices:check) when its files change, and
# ci_passed waits for it.
# The release joins these files (scripts/join-notices.sh) and generates nothing.
#
# Which licenses are allowed is the dependency-review job's to check, on the
# PR; this fails only where a notice can't be written.

check=""
[ "${1:-}" != --check ] || check=1

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$(cd "$here/.." && pwd)"
notices="$here/notices"
dir="$root/third_party_notices"
mkdir -p "$dir"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
cp -R "$dir" "$tmp/before"
modules="$tmp/modules"
# go-licenses built for this machine: `go tool` under the target's GOOS would
# build it for the target instead.
(cd "$root" && go build -modfile=tools/go.mod -o "$tmp/go-licenses" github.com/google/go-licenses/v2)
# One line per module and license: name, version, license, its URL, its file.
# Every target's, merged: a few modules are built only on some, and a notice
# for a module that isn't in one target's build does no harm.
for target in linux/amd64 linux/arm64 darwin/amd64 darwin/arm64 windows/amd64; do
  (cd "$root" && GOOS="${target%/*}" GOARCH="${target#*/}" CGO_ENABLED=0 "$tmp/go-licenses" report ./cmd/anfra \
    --ignore github.com/holistics/anfra --template "$notices/modules.tmpl") 2> >(grep -v "contains non-Go code" >&2)
done | sort -u >"$modules"
if missing="$(awk -F'\t' '$3 == "" || $3 == "Unknown" || $5 == "" {print $1}' "$modules" | sort -u)" && [ -n "$missing" ]; then
  echo "No license found for: $missing" >&2
  exit 1
fi

# The Go the release builds with: setup-go reads go.mod's toolchain line, or
# else its go line, so the notices name the same Go wherever they're written.
go_version="$(awk '$1 == "toolchain" {print $2; t=1} $1 == "go" {g="go" $2} END {if (!t) print g}' "$root/go.mod")"

# anfra's own, rewritten whole, so a dependency that's gone loses its folder.
own="$dir/anfra"
rm -rf "$own" "$dir"/*.txt
mkdir -p "$own"
put() { # <path in anfra/> <file>
  [ ! -e "$own/$1" ] || { echo "Two notices would be written to $own/$1: say how to name them in $0" >&2; exit 1; }
  mkdir -p "$(dirname "$own/$1")"
  cp "$2" "$own/$1"
}
put go/LICENSE "$(go env GOROOT)/LICENSE"
# Each module's license file, and the NOTICE files beside it: a module with two
# licenses has two lines but can have one file.
awk -F'\t' '!seen[$1 FS $5]++ {print $1 "\t" $5}' "$modules" | sort | while IFS=$'\t' read -r name license; do
  put "$name/$(basename "$license")" "$license"
  for notice in "$(dirname "$license")"/NOTICE*; do
    if [ -f "$notice" ] && [ ! -e "$own/$name/$(basename "$notice")" ]; then put "$name/$(basename "$notice")" "$notice"; fi
  done
done

# The pages' and the SDK's packages, as pnpm installed them: their license
# files into anfra/, their summary lines to $tmp/npm.
(cd "$root" && pnpm licenses list --prod --json --filter-prod 'anfra-appserve...' --filter-prod '@holistics/anfra-sdk...') |
  OUT="$own" SUMMARY="$tmp/npm" node --input-type=module -e '
import { existsSync, mkdirSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { dirname, join } from "node:path";
const listed = JSON.parse(readFileSync(0, "utf8"));
// Whether a package holds what the pages or the SDK can carry: code, styles or
// fonts. One with only type declarations (@types/*, csstype) adds nothing.
const isShipped = (f) => /\.(c|m)?jsx?$|\.(c|m)?tsx?$|\.css$|\.woff2?$|\.ttf$|\.wasm$/.test(f) && !/\.d\.(c|m)?ts$/.test(f);
const holds = (d) => readdirSync(d, { recursive: true, withFileTypes: true }).some((e) => e.isFile() && isShipped(e.name) && !join(e.parentPath, e.name).slice(d.length).includes("node_modules"));
const packages = [], bad = [];
for (const [license, entries] of Object.entries(listed)) for (const p of entries) {
  if (p.name.startsWith("@holistics/")) continue; // anfra'"'"'s own
  if (!license || /^(unknown|commercial|unlicensed)$/i.test(license)) { bad.push(`${p.name} (${license || "none"})`); continue; }
  p.versions.forEach((version, i) => holds(p.paths[i]) && packages.push({ name: p.name, version, license, url: p.homepage || `https://www.npmjs.com/package/${p.name}`, dir: p.paths[i] }));
}
if (bad.length) { console.error(`No license anfra can pass on, for: ${bad.join(", ")}`); process.exit(1); }
// Plain comparison, not localeCompare: the same order on every machine.
const cmp = (x, y) => (x < y ? -1 : x > y ? 1 : 0);
packages.sort((a, b) => cmp(a.name, b.name) || cmp(a.version, b.version));
// A package with no license file gets what its package.json says: the
// license, by its SPDX id, and the author.
function texts(p) {
  const names = readdirSync(p.dir).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f)).sort();
  if (names.length) return names.map((f) => [f, readFileSync(join(p.dir, f), "utf8")]);
  const pkg = JSON.parse(readFileSync(join(p.dir, "package.json"), "utf8"));
  const author = typeof pkg.author === "string" ? pkg.author : pkg.author?.name;
  return [["license-from-package-json.txt", `${p.name} ships no license file. Its package.json says: ${p.license}${author ? `, by ${author}` : ""} (https://spdx.org/licenses/${p.license}.html).\n`]];
}
// Versions of a package with the same license files share its folder; when
// they differ, each distinct set gets a folder under it, named for its first
// version.
const byName = new Map();
for (const p of packages) byName.set(p.name, [...(byName.get(p.name) ?? []), p]);
for (const [name, versions] of byName) {
  const sets = new Map();
  for (const p of versions) {
    const t = texts(p);
    const key = JSON.stringify(t);
    if (!sets.has(key)) sets.set(key, { version: p.version, texts: t });
  }
  for (const { version, texts: t } of sets.values()) for (const [file, text] of t) {
    const path = join(process.env.OUT, sets.size > 1 ? `${name}/${version}/${file}` : `${name}/${file}`);
    if (existsSync(path)) { console.error(`Two notices would be written to ${path}`); process.exit(1); }
    mkdirSync(dirname(path), { recursive: true });
    writeFileSync(path, text);
  }
}
writeFileSync(process.env.SUMMARY, packages.map((p) => `${p.name} (${p.version}) - ${p.license} - ${p.url}\n`).join(""));
'

{
  echo "Third-party code in anfra, each with its license files in the folder of its name:"
  echo
  echo "Go ($go_version) - BSD-3-Clause - https://go.dev/LICENSE"
  awk -F'\t' '{print $1 " (" $2 ") - " $3 " - " $4}' "$modules" | sort -u
  cat "$tmp/npm"
} >"$own/index.txt"
echo "wrote $own/"

# The sidecars' notices, as each repo commits them, at the tag manifest.yml
# pins, which VERSION names (scripts/join-notices.sh checks it). A folder
# already for its pin is left as it is: a tag never changes. Of the others,
# only files whose content changed are downloaded.
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }
sidecar() { # <name> <repo> <tag> <folder in the repo>
  local to="$dir/$1" new="$tmp/$1" parent sha
  if [ "$(cat "$to/VERSION" 2>/dev/null)" = "$3" ]; then
    echo "$to/ is for $3 already"
    return
  fi
  [ -z "${ANFRA_DIST_TOKEN:-}" ] || export GH_TOKEN="$ANFRA_DIST_TOKEN"
  parent="$(dirname "$4")"
  [ "$parent" != . ] || parent=""
  sha="$(gh api "repos/$2/contents/$parent?ref=$3" -q ".[] | select(.name == \"$(basename "$4")\" and .type == \"dir\") | .sha")" && [ -n "$sha" ] ||
    { echo "Couldn't read $4/ from $2 at $3: the release manifest.yml pins must have it committed" >&2; exit 1; }
  # Each file's git hash and path: a file whose hash is the local one's is kept.
  gh api "repos/$2/git/trees/$sha?recursive=1" \
    -q 'if .truncated then error("the list of files came back cut short") else .tree[] | select(.type == "blob") | "\(.sha)\t\(.path)" end' |
    while IFS=$'\t' read -r hash path; do
      mkdir -p "$(dirname "$new/$path")"
      if [ -f "$to/$path" ] && [ "$(git hash-object "$to/$path")" = "$hash" ]; then
        cp "$to/$path" "$new/$path"
      else
        gh api "repos/$2/git/blobs/$hash" -H "Accept: application/vnd.github.raw" >"$new/$path"
      fi
    done
  echo "$3" >"$new/VERSION"
  rm -rf "$to"
  mv "$new" "$to"
  echo "wrote $to/, from $2 at $3"
}
sidecar anfra-canal holistics/canal "$(pin anfra_canal)" third_party_notices
sidecar anfra-node holistics/holistics-core "$(pin anfra_node)" apps/anfra-node/third_party_notices

if [ -n "$check" ] && ! diff -rq "$tmp/before" "$dir"; then
  echo "The third-party notices are out of date. Run \`pnpm notices:generate\`, and commit what it changed (third_party_notices/)." >&2
  exit 1
fi
