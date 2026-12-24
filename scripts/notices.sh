#!/usr/bin/env bash
set -euo pipefail

# Writes the third-party notices every anfra ships into third_party_notices/,
# which is committed so a change in them shows in a diff
# (docs/implementations/third-party-notices.md):
#
# - anfra.txt, anfra's own: Go, its modules on every target, and the JS and
#   fonts of its pages and the SDK;
# - anfra-canal.txt and anfra-node.txt, the sidecars' notices as their repos
#   commit them, at the tags manifest.yml pins.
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

banner() {
  printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
}

# The Go the release builds with: setup-go reads go.mod's toolchain line, or
# else its go line, so the notices name the same Go wherever they're written.
go_version="$(awk '$1 == "toolchain" {print $2; t=1} $1 == "go" {g="go" $2} END {if (!t) print g}' "$root/go.mod")"
npm="$tmp/npm"
mkdir "$npm"
# The pages' and the SDK's packages, as pnpm installed them: the summary lines
# to $npm/summary, the texts to $npm/texts.
(cd "$root" && pnpm licenses list --prod --json --filter-prod 'anfra-appserve...' --filter-prod '@holistics/anfra-sdk...') |
  OUT="$npm" node --input-type=module -e '
import { readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const listed = JSON.parse(readFileSync(0, "utf8"));
// Whether a package holds what the pages or the SDK can carry: code, styles or
// fonts. One with only type declarations (@types/*, csstype) adds nothing.
const isShipped = (f) => /\.(c|m)?jsx?$|\.(c|m)?tsx?$|\.css$|\.woff2?$|\.ttf$|\.wasm$/.test(f) && !/\.d\.(c|m)?ts$/.test(f);
const holds = (d) => readdirSync(d, { recursive: true, withFileTypes: true }).some((e) => e.isFile() && isShipped(e.name) && !join(e.parentPath, e.name).slice(d.length).includes("node_modules"));
const banner = (t) => `\n${"=".repeat(80)}\n${t}\n${"=".repeat(80)}\n\n`;
const packages = [], bad = [];
for (const [license, entries] of Object.entries(listed)) for (const p of entries) {
  if (p.name.startsWith("@holistics/")) continue; // anfra'"'"'s own
  if (!license || /^(unknown|commercial|unlicensed)$/i.test(license)) { bad.push(`${p.name} (${license || "none"})`); continue; }
  p.versions.forEach((version, i) => holds(p.paths[i]) && packages.push({ name: p.name, version, license, url: p.homepage || `https://www.npmjs.com/package/${p.name}`, dir: p.paths[i] }));
}
if (bad.length) { console.error(`No license anfra can pass on, for: ${bad.join(", ")}`); process.exit(1); }
packages.sort((a, b) => a.name.localeCompare(b.name) || a.version.localeCompare(b.version));
// A package with no license file gets what its package.json says: the
// license, by its SPDX id, and the author.
function texts(p) {
  const files = readdirSync(p.dir).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f)).sort();
  if (files.length) return files.map((f) => readFileSync(join(p.dir, f), "utf8")).join("\n");
  const pkg = JSON.parse(readFileSync(join(p.dir, "package.json"), "utf8"));
  const author = typeof pkg.author === "string" ? pkg.author : pkg.author?.name;
  return `${p.name} ships no license file. Its package.json says: ${p.license}${author ? `, by ${author}` : ""} (https://spdx.org/licenses/${p.license}.html).\n`;
}
writeFileSync(join(process.env.OUT, "summary"), packages.map((p) => `${p.name} (${p.version}) - ${p.license} - ${p.url}\n`).join(""));
writeFileSync(join(process.env.OUT, "texts"), packages.map((p) => banner(`${p.name} ${p.version}`) + texts(p)).join(""));
'

{
  echo "Go ($go_version) - BSD-3-Clause - https://go.dev/LICENSE"
  awk -F'\t' '{print $1 " (" $2 ") - " $3 " - " $4}' "$modules" | sort -u
  cat "$npm/summary"

  banner "Go"
  cat "$(go env GOROOT)/LICENSE"
  # Each module's license file, and its NOTICE files beside it, once: a module
  # with two licenses has two lines but one file.
  awk -F'\t' '!seen[$1 FS $5]++ {print $1 "\t" $5}' "$modules" | sort | while IFS=$'\t' read -r name license; do
    banner "$name"
    cat "$license"
    for notice in "$(dirname "$license")"/NOTICE*; do
      [ -f "$notice" ] || continue
      echo
      cat "$notice"
    done
  done
  cat "$npm/texts"
} >"$dir/anfra.txt"
echo "wrote $dir/anfra.txt"

# The sidecars' notices, as each repo commits them, at the tag manifest.yml
# pins, with a title naming that version (scripts/join-notices.sh checks it).
# A file already for its pin is left as it is: a tag never changes.
pin() { sed -n "s/^  $1: *\([^ #]*\).*/\1/p" "$root/manifest.yml"; }
sidecar() { # <name> <repo> <tag> <path in the repo>
  local title="$1 ${3#"$1"-v} third-party notices" body
  if [ -f "$dir/$1.txt" ] && [ "$(head -n1 "$dir/$1.txt")" = "$title" ]; then
    echo "$dir/$1.txt is for $3 already"
    return
  fi
  body="$(
    [ -z "${ANFRA_DIST_TOKEN:-}" ] || export GH_TOKEN="$ANFRA_DIST_TOKEN"
    gh api "repos/$2/contents/$4?ref=$3" -H "Accept: application/vnd.github.raw"
  )" || { echo "Couldn't read $4 from $2 at $3: the release manifest.yml pins must have it committed" >&2; exit 1; }
  printf '%s\n%s\n\n%s\n' "$title" "${title//?/=}" "$body" >"$dir/$1.txt"
  echo "wrote $dir/$1.txt, from $2 at $3"
}
sidecar anfra-canal holistics/canal "$(pin anfra_canal)" third_party_notices/anfra-canal.txt
sidecar anfra-node holistics/holistics-core "$(pin anfra_node)" apps/anfra-node/third_party_notices/anfra-node.txt

if [ -n "$check" ] && ! diff -rq "$tmp/before" "$dir"; then
  echo "The third-party notices are out of date. Run \`pnpm notices:generate\`, and commit what it changed (third_party_notices/)." >&2
  exit 1
fi
