#!/usr/bin/env sh
# PostToolUse hook: validate AML files with the Anfra CLI after Write/Edit.
# Claude Code / Cursor send the edited path as tool_input.file_path; Codex
# sends apply_patch with the patch text in tool_input.command, so paths are
# also read from its "*** Add/Update File:" and "*** Move to:" headers.
# Always non-blocking: emits findings as additionalContext (a warning the
# agent sees) and exits 0. Silent on non-AML files and on successful
# validation.

set -u
export ANFRA_TRIGGER=hook # a run of anfra's own, not the user's

emit_warning() {
  esc=$(printf '%s' "$1" | sed -e 's/\\/\\\\/g' -e 's/"/\\"/g' | awk 'BEGIN{ORS=""} {if(NR>1) printf "\\n"; print}')
  printf '{"hookSpecificOutput":{"hookEventName":"PostToolUse","additionalContext":"%s"}}\n' "$esc"
}

# On Windows (Git Bash, MSYS2, Cygwin), a path comes with its backslashes
# JSON-escaped, C:\\Users\\...: read the escapes back, and let an escaped
# backslash (\\) carry a patch header's path on; it ends at the next line (\n).
# Linux and macOS take paths as they come.
case $(uname -s 2>/dev/null) in
MINGW* | MSYS* | CYGWIN*)
  header='([^"\\]|\\\\)*'
  unescape() { sed 's/\\\(["\\/]\)/\1/g'; }
  ;;
*)
  header='[^"\\]*'
  unescape() { cat; }
  ;;
esac

input=$(cat)
files=$(
  {
    printf '%s' "$input" | sed -n 's/.*"file_path"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p'
    printf '%s' "$input" | grep -oE '\*\*\* (Add File|Update File|Move to): '"$header" \
      | sed 's/^\*\*\* [A-Za-z ]*: //'
  } | unescape | grep '\.aml$' | sort -u
)

[ -n "$files" ] || exit 0

if ! command -v anfra >/dev/null 2>&1; then
  emit_warning "AML file edited but the \`anfra\` CLI is not installed, so it was not validated: $(printf '%s' "$files" | tr '\n' ' ')"
  exit 0
fi

msg=""
IFS='
'
for file in $files; do
  [ -f "$file" ] || continue # e.g. the source of an apply_patch move
  out=$(anfra validate "$file" 2>&1)
  if [ "$?" -ne 0 ]; then
    msg="${msg:+$msg

}AML validation failed for $file:
$out"
  fi
done
[ -n "$msg" ] && emit_warning "$msg"
exit 0
