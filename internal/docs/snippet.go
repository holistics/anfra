package docs

import (
	"cmp"
	"strings"
)

// snippetLength is about how long a snippet is, in bytes.
const snippetLength = 200

// snippet returns about 200 characters of a chunk, to tell what's in it:
// around the phrases that matched, or the function's syntax when function is
// the name of a function that the chunk defines, which says more to a search
// for its name than its prose does. A chunk that holds none of the phrases,
// such as one found by its name, gives its first characters.
func (l *Library) snippet(ch int32, function string, phrases []string) (string, error) {
	if function != "" {
		_, code, err := l.index.text(ch)
		if err != nil {
			return "", err
		}
		if call := firstCall(code, function); call != "" {
			return beginning(call), nil
		}
	}
	if s, err := l.index.snippet(ch, phrases); err != nil || s != "" {
		return s, err
	}
	prose, code, err := l.index.text(ch)
	if err != nil {
		return "", err
	}
	return beginning(cmp.Or(prose, code)), nil
}

// firstCall returns the code from its first line that starts with a call to
// the function, ignoring case, or "" if there's none.
func firstCall(code, function string) string {
	call := strings.ToLower(function) + "("
	for rest := code; rest != ""; _, rest, _ = strings.Cut(rest, "\n") {
		if len(rest) >= len(call) && strings.EqualFold(rest[:len(call)], call) {
			return rest
		}
	}
	return ""
}

// beginning returns about the first snippetLength bytes of a text, up to the
// end of a word and as one line, with "…" where it cuts the text.
func beginning(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	if len(s) <= snippetLength {
		return s
	}
	if i := strings.LastIndexByte(s[:snippetLength], ' '); i > 0 {
		return s[:i] + " …"
	}
	return s
}
