package docs

import (
	"regexp"
	"strings"
)

// snippetLength is about how long a snippet is, in bytes.
const snippetLength = 200

// snippet returns about 200 characters of a section around the words that
// matched: the window with the most of the query's stems. It takes the
// window from the section's prose, with link targets and markup removed, and
// from its code only when only the code matched.
func snippet(text string, stems map[string]bool) string {
	prose, code := plainText(text)
	if s, ok := window(prose, stems); ok {
		return s
	}
	if s, ok := window(code, stems); ok {
		return s
	}
	if prose == "" {
		prose = code
	}
	return cut(prose, 0)
}

var (
	blockMarkers = regexp.MustCompile(`^\s*(?:(?:[-*+>]|\d+\.)\s+|>)*`)
	tableRule    = regexp.MustCompile(`^\s*\|?\s*:?-{3,}`)
)

// plainText returns a section's prose and its code, each as one line, without
// markdown's markup.
func plainText(text string) (prose, code string) {
	var p, c []string
	for _, l := range scanLines(text) {
		s := text[l.start:l.end]
		switch {
		case l.code && !l.insideFence:
			// A fence's opening line.
		case l.code:
			if _, n, _ := fence(s); n == 0 {
				c = append(c, s)
			}
		case l.level > 0:
			if m := explicitAnchor.FindStringSubmatch(l.content); m != nil {
				p = append(p, inlineText(m[1]))
			} else {
				p = append(p, inlineText(l.content))
			}
		case tableRule.MatchString(s):
		default:
			s = blockMarkers.ReplaceAllString(s, "")
			p = append(p, strings.ReplaceAll(inlineText(s), "|", " "))
		}
	}
	return strings.Join(strings.Fields(strings.Join(p, " ")), " "), strings.Join(strings.Fields(strings.Join(c, " ")), " ")
}

// window returns the snippet of text with the most of the stems, if any of
// them is in the text.
func window(text string, stems map[string]bool) (string, bool) {
	toks := tokens(text)
	matched := make([]string, len(toks))
	found := false
	for i, t := range toks {
		if st := stem(t.word); stems[st] {
			matched[i], found = st, true
		}
	}
	if !found {
		return "", false
	}
	best, bestDistinct, bestTotal := 0, 0, 0
	for i, t := range toks {
		if matched[i] == "" {
			continue
		}
		start := max(0, t.start-snippetLength/5)
		distinct, total := map[string]bool{}, 0
		for j := i; j < len(toks) && toks[j].end <= start+snippetLength; j++ {
			if matched[j] != "" {
				distinct[matched[j]] = true
				total++
			}
		}
		if len(distinct) > bestDistinct || len(distinct) == bestDistinct && total > bestTotal {
			best, bestDistinct, bestTotal = start, len(distinct), total
		}
	}
	return cut(text, best), true
}

// cut returns about snippetLength bytes of text from start, at word
// boundaries, with "…" where it cuts the text.
func cut(text string, start int) string {
	if start > 0 {
		start = strings.LastIndexByte(text[:start], ' ') + 1
	}
	end := min(len(text), start+snippetLength)
	if end < len(text) {
		if i := strings.LastIndexByte(text[start:end], ' '); i > 0 {
			end = start + i
		}
	}
	s := text[start:end]
	if start > 0 {
		s = "… " + s
	}
	if end < len(text) {
		s += " …"
	}
	return s
}
