package docs

import (
	"html"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Heading is a markdown heading in a page.
type Heading struct {
	Level int `json:"level"`
	// Text is the heading's text, without its markup or its explicit anchor.
	Text string `json:"text"`
	// Anchor is the heading's explicit anchor, as in "## Syntax [#syntax]",
	// or else the slug of its text, as the docs' websites make it.
	Anchor string `json:"anchor"`
	// Start is the offset of the heading's line in the page's text.
	Start int `json:"start"`
}

// Headings returns the ATX headings in a page's markdown, in order. Lines in
// code fences aren't headings.
func Headings(text string) []Heading {
	var headings []Heading
	slugs := slugger{}
	for _, l := range scanLines(text) {
		if l.level == 0 {
			continue
		}
		h := Heading{Level: l.level, Start: l.start}
		content := l.content
		if m := explicitAnchor.FindStringSubmatch(content); m != nil {
			content, h.Anchor = m[1], m[2]
		}
		h.Text = inlineText(content)
		if h.Anchor == "" {
			h.Anchor = slugs.slug(h.Text)
		}
		headings = append(headings, h)
	}
	return headings
}

// explicitAnchor is Fumadocs' explicit heading anchor: "## Syntax [#syntax]".
var explicitAnchor = regexp.MustCompile(`^(.*?)\s*\[#(.+?)\]$`)

// line is a line of a page's markdown, and what chunking and link checks need
// to know about it.
type line struct {
	start, end int // end is before the line's newline
	// code is true for a code fence's lines, its delimiters included.
	code bool
	// insideFence is true for a fence's content and its closing delimiter, which
	// a chunk can't start at, so that a fence is never cut in half.
	insideFence bool
	blank       bool
	// level is the line's heading level, or 0 when it isn't a heading.
	level int
	// content is a heading's text, as written.
	content string
}

func scanLines(text string) []line {
	var lines []line
	var fenceChar byte
	var fenceLen int
	for start := 0; start < len(text); {
		end := strings.IndexByte(text[start:], '\n')
		next := start + end + 1
		if end < 0 {
			end, next = len(text), len(text)
		} else {
			end += start
		}
		s := text[start:end]
		l := line{start: start, end: end, blank: strings.TrimSpace(s) == ""}
		char, n, rest := fence(s)
		switch {
		case fenceChar != 0:
			l.code, l.insideFence = true, true
			if char == fenceChar && n >= fenceLen && strings.TrimSpace(rest) == "" {
				fenceChar = 0
			}
		case char != 0 && (char == '~' || !strings.Contains(rest, "`")):
			l.code = true
			fenceChar, fenceLen = char, n
		default:
			l.level, l.content = atxHeading(s)
		}
		lines = append(lines, l)
		start = next
	}
	return lines
}

// fence returns a code fence's character and length, and what follows them,
// if the line opens or closes a fence. A fence may be indented, as it is in a
// list item.
func fence(s string) (char byte, n int, rest string) {
	s = strings.TrimLeft(s, " \t")
	if len(s) < 3 || (s[0] != '`' && s[0] != '~') {
		return 0, 0, ""
	}
	for n < len(s) && s[n] == s[0] {
		n++
	}
	if n < 3 {
		return 0, 0, ""
	}
	return s[0], n, s[n:]
}

// atxHeading returns a line's heading level and text, or 0 if it isn't a heading.
func atxHeading(s string) (int, string) {
	indent := len(s) - len(strings.TrimLeft(s, " "))
	if indent > 3 {
		return 0, ""
	}
	s = s[indent:]
	level := 0
	for level < len(s) && s[level] == '#' {
		level++
	}
	if level == 0 || level > 6 || (level < len(s) && s[level] != ' ' && s[level] != '\t') {
		return 0, ""
	}
	content := strings.TrimSpace(s[level:])
	// An optional closing sequence of #s, after a space.
	if trimmed := strings.TrimRight(content, "#"); trimmed != content {
		if trimmed == "" {
			content = ""
		} else if last := trimmed[len(trimmed)-1]; last == ' ' || last == '\t' {
			content = strings.TrimSpace(trimmed)
		}
	}
	return level, content
}

// slugger makes heading anchors as github-slugger does, which the docs'
// websites use: a heading's slug, with "-1", "-2" and so on added to repeats.
type slugger map[string]int

func (s slugger) slug(text string) string {
	result := slug(text)
	original := result
	for {
		if _, taken := s[result]; !taken {
			break
		}
		s[original]++
		result = original + "-" + strconv.Itoa(s[original])
	}
	s[result] = 0
	return result
}

// slug lowercases the text, removes everything but letters, marks, digits,
// "_", "-" and spaces, and turns each space into "-".
func slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r == ' ':
			b.WriteByte('-')
		case r == '-' || unicode.In(r, unicode.L, unicode.M, unicode.Nd, unicode.Nl, unicode.Pc):
			b.WriteRune(r)
		}
	}
	return b.String()
}

// inlineText returns the text of a heading's inline markdown, as
// mdast-util-to-string gives it: code spans' content, links' and images' text,
// emphasis without its delimiters, and escapes and entities decoded.
func inlineText(s string) string {
	toks := inlineTokens(s)
	matchEmphasis(toks)
	var b strings.Builder
	for _, t := range toks {
		switch {
		case t.delim != 0:
			b.WriteString(strings.Repeat(string(t.delim), t.n))
		case t.decoded:
			b.WriteString(t.text)
		default:
			b.WriteString(html.UnescapeString(t.text))
		}
	}
	return b.String()
}

// inlineToken is text, or a run of "*" or "_" that may delimit emphasis.
type inlineToken struct {
	text string
	// decoded is true for text whose escapes and entities are already decoded,
	// or that has none, such as a code span's.
	decoded bool

	delim             byte
	n                 int
	canOpen, canClose bool
}

func inlineTokens(s string) []inlineToken {
	var toks []inlineToken
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			toks = append(toks, inlineToken{text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\\' && i+1 < len(s) && strings.IndexByte("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", s[i+1]) >= 0:
			flush()
			toks = append(toks, inlineToken{text: s[i+1 : i+2], decoded: true})
			i += 2
		case c == '`':
			n := runLength(s, i)
			closing := closingBackticks(s, i+n, n)
			if closing < 0 {
				text.WriteString(s[i : i+n])
				i += n
				continue
			}
			flush()
			toks = append(toks, inlineToken{text: codeSpanContent(s[i+n : closing]), decoded: true})
			i = closing + n
		case c == '[' || (c == '!' && i+1 < len(s) && s[i+1] == '['):
			open := i
			if c == '!' {
				open++
			}
			label, end := linkText(s, open)
			if end < 0 {
				text.WriteByte(c)
				i++
				continue
			}
			flush()
			toks = append(toks, inlineToken{text: inlineText(label), decoded: true})
			i = end
		case c == '*' || c == '_':
			flush()
			n := runLength(s, i)
			before, _ := utf8.DecodeLastRuneInString(s[:i])
			after, _ := utf8.DecodeRuneInString(s[i+n:])
			left := !isSpace(after) && (!isPunct(after) || isSpace(before) || isPunct(before))
			right := !isSpace(before) && (!isPunct(before) || isSpace(after) || isPunct(after))
			t := inlineToken{delim: c, n: n, canOpen: left, canClose: right}
			if c == '_' {
				t.canOpen = left && (!right || isPunct(before))
				t.canClose = right && (!left || isPunct(after))
			}
			toks = append(toks, t)
			i += n
		default:
			text.WriteByte(c)
			i++
		}
	}
	flush()
	return toks
}

// matchEmphasis pairs emphasis delimiters, and removes the paired ones.
func matchEmphasis(toks []inlineToken) {
	for i := range toks {
		closer := &toks[i]
		if closer.delim == 0 || !closer.canClose {
			continue
		}
		for j := i - 1; j >= 0 && closer.n > 0; j-- {
			opener := &toks[j]
			if opener.delim != closer.delim || !opener.canOpen || opener.n == 0 {
				continue
			}
			used := min(2, opener.n, closer.n)
			opener.n -= used
			closer.n -= used
			j++ // the opener may pair again
		}
	}
}

// isSpace treats the start and end of the text as whitespace, as CommonMark does.
func isSpace(r rune) bool { return r == utf8.RuneError || unicode.IsSpace(r) }

func isPunct(r rune) bool { return unicode.IsPunct(r) || unicode.IsSymbol(r) }

func runLength(s string, i int) int {
	n := 0
	for i+n < len(s) && s[i+n] == s[i] {
		n++
	}
	return n
}

// closingBackticks returns where a run of exactly n backticks starts, from i, or -1.
func closingBackticks(s string, i, n int) int {
	for i < len(s) {
		j := strings.IndexByte(s[i:], '`')
		if j < 0 {
			return -1
		}
		j += i
		if m := runLength(s, j); m == n {
			return j
		} else {
			i = j + m
		}
	}
	return -1
}

func codeSpanContent(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) >= 2 && s[0] == ' ' && s[len(s)-1] == ' ' && strings.Trim(s, " ") != "" {
		s = s[1 : len(s)-1]
	}
	return s
}

// linkText returns the text of a link that starts at s[open] == '[', and where
// the link ends, or -1 if no link starts there. It knows inline links,
// "[text](url)", and reference links, "[text][ref]".
func linkText(s string, open int) (string, int) {
	depth := 0
	for i := open; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '[':
			depth++
		case ']':
			depth--
			if depth > 0 {
				continue
			}
			if i+1 >= len(s) || (s[i+1] != '(' && s[i+1] != '[') {
				return "", -1
			}
			closer := byte(')')
			if s[i+1] == '[' {
				closer = ']'
			}
			end := strings.IndexByte(s[i+2:], closer)
			if end < 0 {
				return "", -1
			}
			return s[open+1 : i], i + 2 + end + 1
		}
	}
	return "", -1
}
