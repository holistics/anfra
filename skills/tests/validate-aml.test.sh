#!/usr/bin/env bash
# The AML check after an edit (plugins/anfra/hooks/validate-aml.sh), against a fake
# `anfra` whose `validate` passes, or fails with a given answer.

set -uo pipefail

skills="$(cd "$(dirname "$0")/.." && pwd)"
hook="$skills/plugins/anfra/hooks/validate-aml.sh"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/repo/models" "$tmp/back\\slash"
touch "$tmp/repo/models/x.model.aml" "$tmp/repo/notes.md" "$tmp/back\\slash/y.model.aml"

failed=0
check() { # name, want ("" for silence, else a substring), got
  if { [ -z "$2" ] && [ -n "$3" ]; } || { [ -n "$2" ] && [[ "$3" != *"$2"* ]]; }; then
    echo "FAIL $1: got [$3]"
    failed=1
  else
    echo "ok   $1"
  fi
}

fake() { # the fake anfra's `validate` answer; it fails when there is one
  printf '%s' "$1" > "$tmp/answer"
  rm -f "$tmp/args"
  cat > "$tmp/bin/anfra" <<EOS
#!/bin/sh
printf '%s\n' "\$*" >> "$tmp/args"
[ -s "$tmp/answer" ] || exit 0
cat "$tmp/answer"
exit 1
EOS
  chmod +x "$tmp/bin/anfra"
}

json() { # a path as a JSON string's content: backslashes and quotes escaped
  printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g'
}

edit() { # the edited file's path, as Claude Code sends it
  printf '{"hook_event_name":"PostToolUse","tool_name":"Write","tool_input":{"file_path":"%s"}}' "$(json "$1")" \
    | env PATH="$tmp/bin:/usr/bin:/bin" sh "$hook"
}

fake ""
check "a valid file: silent" '' "$(edit "$tmp/repo/models/x.model.aml")"
check "a valid file: validated" "validate $tmp/repo/models/x.model.aml" "$(cat "$tmp/args")"

fake "Expected '}'"
out=$(edit "$tmp/repo/models/x.model.aml")
check "a broken file: reported" "AML validation failed for $tmp/repo/models/x.model.aml" "$out"
check "with anfra's answer" "Expected '}'" "$out"
check "as PostToolUse context" '"hookEventName":"PostToolUse","additionalContext":"' "$out"
check "valid JSON" '' "$(printf '%s' "$out" | python3 -c 'import json,sys; json.load(sys.stdin)' 2>&1)"

fake "Expected '}'"
check "not an AML file: silent" '' "$(edit "$tmp/repo/notes.md")"
check "not an AML file: anfra not run" '' "$( [ -e "$tmp/args" ] && echo ran)"

# On Windows, a path's backslashes come JSON-escaped (\\): the hook must read them
# back, to find the file and to show it as it is. A fake uname says Windows, as
# Git Bash's does.
printf '#!/bin/sh\necho MINGW64_NT-10.0-26100\n' > "$tmp/bin/uname"
chmod +x "$tmp/bin/uname"
fake "Expected '}'"
out=$(edit "$tmp/back\\slash/y.model.aml")
check "a path with a backslash: validated" "validate $tmp/back\\slash/y.model.aml" "$(cat "$tmp/args" 2>/dev/null)"
check "a path with a backslash: shown as it is" "AML validation failed for $tmp/back\\slash/y.model.aml" \
  "$(printf '%s' "$out" | python3 -c 'import json,sys; print(json.load(sys.stdin)["hookSpecificOutput"]["additionalContext"])' 2>&1)"

# Codex's apply_patch: the paths are in the patch's headers, one a line (\n).
fake "Expected '}'"
printf '{"tool_name":"apply_patch","tool_input":{"command":"*** Begin Patch\\n*** Update File: %s\\n@@\\n*** End Patch"}}' "$(json "$tmp/back\\slash/y.model.aml")" \
  | env PATH="$tmp/bin:/usr/bin:/bin" sh "$hook" > /dev/null
check "apply_patch, a path with a backslash: validated" "validate $tmp/back\\slash/y.model.aml" "$(cat "$tmp/args" 2>/dev/null)"
rm -f "$tmp/bin/uname"

# Linux and macOS take a path as it comes, as before Windows: the escaped one
# names no file, so nothing is validated.
fake "Expected '}'"
check "Linux and macOS, a path with a backslash: taken as it comes" '' "$(edit "$tmp/back\\slash/y.model.aml")"

rm -f "$tmp/bin/anfra"
check "anfra not installed: warned" 'the `anfra` CLI is not installed' "$(edit "$tmp/repo/models/x.model.aml")"

exit "$failed"
