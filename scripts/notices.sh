#!/usr/bin/env bash
set -euo pipefail

# Writes the third-party notices one target's anfra embeds, which `anfra
# licenses` prints: anfra's own (Go, its modules, and the JS and fonts of its
# pages and the SDK), then anfra-canal's and anfra-node's files as their
# releases ship them (docs/implementations/third-party-notices/).
#
#   scripts/notices.sh linux-x64 0.40.0 sidecars internal/licenses/files/THIRD_PARTY_NOTICES.txt
#
# Which licenses are allowed is the dependency-review job's to check, on the
# PR; this fails only where a notice can't be written.

target="${1:?usage: scripts/notices.sh <target> <version> <sidecars dir> <out>}"
version="${2:?}"
sidecars="${3:?}"
out="${4:?}"

case "$target" in
linux-x64) goos=linux goarch=amd64 ;;
linux-arm64) goos=linux goarch=arm64 ;;
darwin-x64) goos=darwin goarch=amd64 ;;
darwin-arm64) goos=darwin goarch=arm64 ;;
windows-x64) goos=windows goarch=amd64 ;;
*) echo "unknown target $target" >&2 && exit 1 ;;
esac

here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
root="$here/.."
notices="$here/notices"
canal="$sidecars/anfra-canal-$target-NOTICES.txt"
node="$sidecars/anfra-node-NOTICES.txt"
for f in "$canal" "$node"; do
  [ -f "$f" ] || { echo "$f is missing: the pinned sidecar release must ship it" >&2; exit 1; }
  head -n1 "$f" | grep -q ' third-party notices$' || { echo "$f doesn't start with a notices title" >&2; exit 1; }
done

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
modules="$tmp/modules"
# go-licenses built for this machine: `go tool` under the target's GOOS would
# build it for the target instead.
(cd "$root" && go build -modfile=tools/go.mod -o "$tmp/go-licenses" github.com/google/go-licenses/v2)
# One line per module and license: name, version, license, its URL, its file.
(cd "$root" && GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 "$tmp/go-licenses" report ./cmd/anfra \
  --ignore github.com/holistics/anfra --template "$notices/modules.tmpl") 2> >(grep -v "contains non-Go code" >&2) >"$modules"
if missing="$(awk -F'\t' '$3 == "" || $3 == "Unknown" || $5 == "" {print $1}' "$modules" | sort -u)" && [ -n "$missing" ]; then
  echo "No license found for: $missing" >&2
  exit 1
fi

banner() {
  printf '\n================================================================================\n%s\n================================================================================\n\n' "$1"
}

go_version="$(go env GOVERSION)"
npm="$tmp/npm"
mkdir "$npm"
# The pages' and the SDK's packages, as pnpm installed them: the summary lines
# to $npm/summary, the texts to $npm/texts.
(cd "$root" && pnpm licenses list --prod --json --filter 'anfra-appserve...' --filter '@holistics/anfra-sdk...') |
  NOTICES="$notices" OUT="$npm" node --input-type=module -e '
import { existsSync, readdirSync, readFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
const listed = JSON.parse(readFileSync(0, "utf8"));
const banner = (t) => `\n${"=".repeat(80)}\n${t}\n${"=".repeat(80)}\n\n`;
const packages = [], bad = [];
for (const [license, entries] of Object.entries(listed)) for (const p of entries) {
  if (p.name.startsWith("@holistics/")) continue; // anfra'"'"'s own
  if (!license || /^(unknown|commercial|unlicensed)$/i.test(license)) { bad.push(`${p.name} (${license || "none"})`); continue; }
  p.versions.forEach((version, i) => packages.push({ name: p.name, version, license, url: p.homepage || `https://www.npmjs.com/package/${p.name}`, dir: p.paths[i] }));
}
if (bad.length) { console.error(`No license anfra can pass on, for: ${bad.join(", ")}`); process.exit(1); }
packages.sort((a, b) => a.name.localeCompare(b.name) || a.version.localeCompare(b.version));
// A package with no license file gets the standard text of its license, with
// its author as the holder: the license still asks for its text to go along.
function texts(p) {
  const files = readdirSync(p.dir).filter((f) => /^(licen[cs]e|copying|notice)/i.test(f)).sort();
  if (files.length) return files.map((f) => readFileSync(join(p.dir, f), "utf8")).join("\n");
  const standard = join(process.env.NOTICES, "standard", `${p.license}.txt`);
  if (!existsSync(standard)) { console.error(`${p.name}@${p.version} has no license file, and there is no standard text for ${p.license} in scripts/notices/standard/`); process.exit(1); }
  const pkg = JSON.parse(readFileSync(join(p.dir, "package.json"), "utf8"));
  const author = typeof pkg.author === "string" ? pkg.author : pkg.author?.name;
  return `${p.name} ships no license file; its package.json says ${p.license}, whose text follows.\n\n${readFileSync(standard, "utf8").replace("<copyright holders>", author || `the authors of ${p.name}`)}`;
}
writeFileSync(join(process.env.OUT, "summary"), packages.map((p) => `${p.name} (${p.version}) - ${p.license} - ${p.url}\n`).join(""));
writeFileSync(join(process.env.OUT, "texts"), packages.map((p) => banner(`${p.name} ${p.version}`) + texts(p)).join(""));
'

{
  title="anfra $version ($target) third-party notices"
  echo "$title"
  echo "${title//?/=}"
  echo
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

  echo
  cat "$canal"
  echo
  cat "$node"
} >"$out"
