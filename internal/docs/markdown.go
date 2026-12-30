//go:build !embed_docs

package docs

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	extast "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"github.com/yuin/goldmark/util"
)

// markdown is a page's markdown, parsed. Only the corpus build parses pages:
// anfra reads what the build made of them.
type markdown struct {
	source []byte
	root   ast.Node
}

func parseMarkdown(source string) markdown {
	m := markdown{source: []byte(source)}
	m.root = goldmark.New(goldmark.WithExtensions(extension.GFM)).Parser().Parse(text.NewReader(m.source))
	return m
}

// each calls visit for each node, in the order of the text. A node's children
// are skipped when visit returns false.
func (m markdown) each(visit func(n ast.Node) bool) {
	// The visitor returns no error, so neither does Walk.
	_ = ast.Walk(m.root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if entering && !visit(n) {
			return ast.WalkSkipChildren, nil
		}
		return ast.WalkContinue, nil
	})
}

// Headings returns the headings in a page's markdown, in order.
func Headings(source string) []Heading { return parseMarkdown(source).headings() }

func (m markdown) headings() []Heading {
	var headings []Heading
	slugs := slugger{}
	m.each(func(n ast.Node) bool {
		if heading, ok := n.(*ast.Heading); ok {
			h := Heading{Level: heading.Level, Start: m.lineStart(n.Pos())}
			h.Text, h.Anchor = m.headingText(heading)
			if h.Anchor == "" {
				h.Anchor = slugs.slug(h.Text)
			}
			headings = append(headings, h)
		}
		return true
	})
	return headings
}

// explicitAnchor is Fumadocs' explicit heading anchor: "## Syntax [#syntax]".
var explicitAnchor = regexp.MustCompile(`^(.*?)\s*\[#(.+?)\]$`)

// headingText returns a heading's text, and its explicit anchor if it has one.
func (m markdown) headingText(n *ast.Heading) (text, anchor string) {
	text = strings.TrimSpace(m.inlineText(n))
	if match := explicitAnchor.FindStringSubmatch(text); match != nil {
		return match[1], match[2]
	}
	return text, ""
}

// lineStart returns where the line that holds the offset starts.
func (m markdown) lineStart(at int) int {
	return strings.LastIndexByte(string(m.source[:at]), '\n') + 1
}

// inlineText returns the text of a block's inline markdown, as
// mdast-util-to-string gives it: code spans' content, links' and images' text,
// emphasis without its delimiters, and escapes and entities decoded.
func (m markdown) inlineText(block ast.Node) string {
	var b strings.Builder
	markdown{m.source, block}.each(func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.CodeSpan:
			for c := n.FirstChild(); c != nil; c = c.NextSibling() {
				if t, ok := c.(*ast.Text); ok {
					b.Write(t.Value(m.source))
				}
			}
			return false
		case *ast.Text:
			b.Write(util.ResolveEntityNames(util.ResolveNumericReferences(util.UnescapePunctuations(n.Value(m.source)))))
			if n.SoftLineBreak() || n.HardLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(n.Value)
		case *ast.AutoLink:
			b.Write(n.Label(m.source))
		case *ast.RawHTML:
			b.Write(n.Segments.Value(m.source))
		}
		return true
	})
	return b.String()
}

// plainText returns a section's prose and its code, without markdown's markup
// or the given headings. Each paragraph, list item, table row, heading and
// line of code is a line.
func plainText(source string, headings []string) (prose, code string) {
	m := parseMarkdown(source)
	var p, c []string
	m.each(func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.Heading:
			if h, _ := m.headingText(n); !slices.Contains(headings, h) {
				p = appendLine(p, h)
			}
		case *ast.Paragraph, *ast.TextBlock:
			p = appendLine(p, m.inlineText(n))
		case *extast.TableHeader, *extast.TableRow:
			var cells []string
			for cell := n.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cells = append(cells, m.inlineText(cell))
			}
			p = appendLine(p, strings.Join(cells, " "))
		case *ast.HTMLBlock:
			p = appendLine(p, string(n.Lines().Value(m.source)))
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			for _, l := range n.Lines().Sliced(0, n.Lines().Len()) {
				c = appendLine(c, string(l.Value(m.source)))
			}
		default:
			return true
		}
		return false
	})
	return strings.Join(p, "\n"), strings.Join(c, "\n")
}

// Summary returns the beginning of a piece of markdown's prose, as one line
// of plain text of about 200 characters.
func Summary(source string) string {
	prose, _ := plainText(source, nil)
	return beginning(prose)
}

// appendLine appends s to lines, with each run of spaces as one, unless it's blank.
func appendLine(lines []string, s string) []string {
	if s = strings.Join(strings.Fields(s), " "); s == "" {
		return lines
	}
	return append(lines, s)
}

// Link is a link in a page's markdown to a docs id, such as
// amql:/reference/aql/functions/time/running_total#syntax.
type Link struct {
	// Target is the id the link points to, with its anchor if it has one.
	Target string
	// Start is the link's offset in the page's text.
	Start int
}

// docsID matches the start of a docs id.
var docsID = regexp.MustCompile(`^(?:amql|anfra|cli|sdk):`)

// Links returns the links to docs ids in a page's markdown, in order.
func Links(source string) []Link {
	m := parseMarkdown(source)
	var links []Link
	m.each(func(n ast.Node) bool {
		var target []byte
		switch n := n.(type) {
		case *ast.Link:
			target = n.Destination
		case *ast.AutoLink:
			target = n.URL(m.source)
		}
		if docsID.Match(target) {
			links = append(links, Link{Target: string(target), Start: n.Pos()})
		}
		return true
	})
	return links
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
