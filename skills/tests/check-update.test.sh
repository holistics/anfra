#!/usr/bin/env bash
# The SessionStart update notice (plugins/anfra/hooks/check-update.sh), against a fake
# `anfra` that prints a given `anfra version` answer, and another for
# `anfra version --skills`, which an older fake refuses as an unknown flag. The
# source's skills carry no stamp, so its hook takes the plain path; the facade's
# build, stamped, takes --skills.

set -uo pipefail

skills="$(cd "$(dirname "$0")/.." && pwd)"
hook="$skills/plugins/anfra/hooks/check-update.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/repo/.anfra" "$tmp/elsewhere"

failed=0
check() { # name, want ("" for silence, else a substring), got
  if { [ -z "$2" ] && [ -n "$3" ]; } || { [ -n "$2" ] && [[ "$3" != *"$2"* ]]; }; then
    echo "FAIL $1: got [$3]"
    failed=1
  else
    echo "ok   $1"
  fi
}

fake() { # the fake anfra's `version` answer and exit status; then its `version --skills` answer, if it knows --skills
  printf '%s' "$1" > "$tmp/plain"
  rm -f "$tmp/skills" "$tmp/ran" "$tmp/args"
  [ $# -ge 3 ] && printf '%s' "$3" > "$tmp/skills"
  cat > "$tmp/bin/anfra" <<EOS
#!/bin/sh
touch "$tmp/ran"
echo "\$* trigger=\${ANFRA_TRIGGER:-} passed_on=\${ANFRA_HINTS_PASSED_ON:-}" >> "$tmp/args"
if [ "\$2" = --skills ]; then
  [ -f "$tmp/skills" ] || { echo "unknown flag: --skills" >&2; exit 1; }
  cat "$tmp/skills"; exit 0
fi
cat "$tmp/plain"
exit ${2:-0}
EOS
  chmod +x "$tmp/bin/anfra"
}

run() { # the session's cwd, then any env assignments
  local cwd=$1; shift
  printf '{"session_id":"s","hook_event_name":"SessionStart","source":"startup","cwd":"%s"}' "$cwd" \
    | env PATH="$tmp/bin:/usr/bin:/bin" "$@" sh "$hook"
}

newer=$'version: 0.4.2\nupdate:\n    latest: 0.5.0\n    available: true\n'

fake "$newer"
out=$(run "$tmp/repo")
check "a newer release is announced" 'anfra 0.5.0 is available (installed: 0.4.2)' "$out"
check "as SessionStart context" '"hookEventName":"SessionStart","additionalContext":"' "$out"
check "valid JSON" '' "$(printf '%s' "$out" | python3 -c 'import json,sys; json.load(sys.stdin)' 2>&1)"
check "plain version: its hints aren't passed on" 'version trigger=hook passed_on=$' "$(sed 's/$/$/' "$tmp/args")"

fake $'version: 0.4.2\nupdate:\n    latest: 0.4.2\n    available: false\n'
check "current: silent" '' "$(run "$tmp/repo")"

fake $'version: 0.4.1\n'
check "an anfra that doesn't report updates: silent" '' "$(run "$tmp/repo")"

fake "$newer" 1
check "anfra fails: silent" '' "$(run "$tmp/repo")"

fake "$newer"
check "opted out: silent" '' "$(run "$tmp/repo" ANFRA_NO_UPDATE_NOTIFIER=1)"

fake "$newer"
check "not in an anfra repo: silent" '' "$(run "$tmp/elsewhere")"
check "not in an anfra repo: anfra not run" '' "$( [ -e "$tmp/ran" ] && echo ran)"

# On Windows, a path's backslashes come JSON-escaped (\\): the hook must read them
# back, or it never finds the repo. A fake uname says Windows, as Git Bash's does.
mkdir -p "$tmp/back\\slash/.anfra"
printf '#!/bin/sh\necho MINGW64_NT-10.0-26100\n' > "$tmp/bin/uname"
chmod +x "$tmp/bin/uname"
fake "$newer"
check "Windows, a path with a backslash: the repo is found" 'anfra 0.5.0 is available' "$(run "$(printf '%s' "$tmp/back\\slash" | sed 's/\\/\\\\/g')")"
rm -f "$tmp/bin/uname"
# Linux and macOS take the path as it comes, as before Windows.
fake "$newer"
check "Linux and macOS, a path with a backslash: taken as it comes" '' "$(run "$(printf '%s' "$tmp/back\\slash" | sed 's/\\/\\\\/g')")"

rm -f "$tmp/bin/anfra"
check "anfra not installed: silent" '' "$(run "$tmp/repo")"

# The facade's build, whose skills are stamped: --skills, and its hints.
node "$skills/scripts/build.mjs" --version 0.15.0 --source test --out "$tmp/facade" >/dev/null
hook="$tmp/facade/plugins/anfra/hooks/check-update.sh"

behind=$'version: 0.15.0\nskills:\n    version: 0.15.0\n    latest: 0.16.0\nhints:\n    - \'anfra skills 0.15.0 are behind the latest, 0.16.0: run `anfra agent setup --agent <your id>`.\'\n'
fake "$newer" 0 "$behind"
out=$(run "$tmp/repo")
check "the plugin's stamp is passed" "version --skills 0.15.0" "$(cat "$tmp/args")"
check "the skills behind: their hint" 'anfra says: anfra skills 0.15.0 are behind the latest, 0.16.0: run `anfra agent setup --agent <your id>`.' "$out"
check "and what to do with it" "Don't run these commands unless the user asks" "$out"
check "valid JSON" '' "$(printf '%s' "$out" | python3 -c 'import json,sys; json.load(sys.stdin)' 2>&1)"
check "in Claude Code, the hint names it" '--agent claude-code' "$(run "$tmp/repo" CLAUDE_PLUGIN_ROOT=/x)"

both=$'version: 0.15.0\nupdate:\n    latest: 0.16.0\n    available: true\nskills:\n    version: 0.15.0\n    latest: 0.16.0\nhints:\n    - \'anfra 0.16.0 is out: ask the user to run `anfra update`.\'\n    - \'anfra skills 0.15.0 are behind the latest, 0.16.0: run `anfra agent setup --agent <your id>`.\'\n'
fake "$newer" 0 "$both"
out=$(run "$tmp/repo")
check "both behind: anfra's hint" 'anfra 0.16.0 is out: ask the user to run `anfra update`.' "$out"
check "both behind: the skills' hint" 'anfra skills 0.15.0 are behind' "$out"

fake "$newer" 0 $'version: 0.15.0\nusage_stats:\n    mode: "on"\nhints:\n    - anfra records usage stats and sends them to Holistics.\n'
out=$(run "$tmp/repo" ANFRA_NO_UPDATE_NOTIFIER=1)
check "updates opted out: the usage stats hint is still passed" 'anfra says: anfra records usage stats and sends them to Holistics. Mention' "$out"
check "with nothing about updates" '' "$(printf '%s' "$out" | grep -o 'anfra update')"
check "anfra knows its hints are passed on" 'version --skills 0.15.0 trigger=hook passed_on=1' "$(cat "$tmp/args")"

fake "$newer"
check "updates opted out, and an anfra that refuses --skills: silent" '' "$(run "$tmp/repo" ANFRA_NO_UPDATE_NOTIFIER=1)"
check "the fallback's hints aren't passed on" 'version trigger=hook passed_on=$' "$(run "$tmp/repo" >/dev/null; sed 's/$/$/' "$tmp/args" | tail -n 1)"

fake "$newer" 0 $'version: 0.15.0\nskills:\n    version: 0.15.0\n    latest: 0.15.0\n'
check "nothing to act on: silent" '' "$(run "$tmp/repo")"

fake "$newer" 0 $'version: 0.15.0\nhints:\n    - it\'\'s quoted\n'
check "a plain hint is passed as it is" "anfra says: it''s quoted" "$(run "$tmp/repo")"

fake "$newer"
check "an anfra that refuses --skills: its update notice" 'anfra 0.5.0 is available (installed: 0.4.2)' "$(run "$tmp/repo")"

exit "$failed"
