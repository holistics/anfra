package docs

import (
	"strings"
	"unicode"

	"github.com/holistics/anfra/shared/apikit"
)

// The docs commands print markdown by default, because what they return is
// mostly the docs' own markdown. Over MCP, it's the tool result's text.

// Markdown is the outline: a line per folder, then a block per page.
func (r DocsOutlineResult) Markdown(s apikit.Surface) string {
	var blocks []string
	if len(r.Folders) > 0 {
		lines := make([]string, len(r.Folders))
		for i, f := range r.Folders {
			names := make([]string, len(f.Pages))
			for j, p := range f.Pages {
				names[j] = p.Name
				if !sameWords(p.Name, p.Title) {
					names[j] += " (" + p.Title + ")"
				}
			}
			lines[i] = f.ID + ": " + strings.Join(names, ", ")
		}
		blocks = append(blocks, strings.Join(lines, "\n"))
	}
	for _, p := range r.Pages {
		var b strings.Builder
		b.WriteString("# " + p.Title + " (" + p.ID + ")")
		for _, sec := range p.Sections {
			b.WriteString("\n- #" + sec.Anchor)
			if sec.Heading != "" {
				b.WriteString(": " + sec.Heading)
			}
			if len(sec.H3) > 0 {
				b.WriteString("\n    h3: " + strings.Join(sec.H3, ", "))
			}
		}
		blocks = append(blocks, b.String())
	}
	for _, d := range r.Unresolved {
		blocks = append(blocks, d.markdown())
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// Markdown is the hits, under a heading per source, and how to read them.
func (r DocsSearchResult) Markdown(s apikit.Surface) string {
	if len(r.Results) == 0 {
		return strings.Join(noMatchHints(s), "\n") + "\n"
	}
	var b strings.Builder
	for _, source := range r.Results {
		b.WriteString("## " + source.Source + "\n")
		for _, h := range source.Hits {
			b.WriteString("- " + h.ID + ": " + h.Section + "\n")
			if h.Snippet != "" {
				b.WriteString("  " + h.Snippet + "\n")
			}
		}
		b.WriteString("\n")
	}
	if s == apikit.SurfaceMCP {
		b.WriteString("Read any hit with the core.docs.read tool.\n")
	} else {
		b.WriteString("Read any hit with: anfra docs read <id>...\n")
	}
	return b.String()
}

// noMatchHints say what to try when nothing matched.
func noMatchHints(s apikit.Surface) []string {
	outline := "`anfra docs outline`"
	if s == apikit.SurfaceMCP {
		outline = "the core.docs.outline tool"
	}
	return []string{
		"No docs matched. Try other words, a function's name, or fewer words.",
		"Or list the docs' folders and their pages with " + outline + ".",
	}
}

// Markdown is each doc in turn: a page or a section inside <doc> and
// </doc>, or why an id wasn't found.
func (r DocsReadResult) Markdown(apikit.Surface) string {
	blocks := make([]string, len(r.Docs))
	for i, d := range r.Docs {
		blocks[i] = d.markdown()
	}
	return strings.Join(blocks, "\n\n") + "\n"
}

// attribute escapes a <doc> tag's attribute, as HTML does.
var attribute = strings.NewReplacer("&", "&amp;", `"`, "&quot;")

func (d Doc) markdown() string {
	switch d.Status {
	case statusFound:
		tag := `<doc id="` + attribute.Replace(d.ID) + `" title="` + attribute.Replace(d.Title) + `"`
		if d.URL != "" {
			tag += ` url="` + attribute.Replace(d.URL) + `"`
		}
		return tag + ">\n" + d.Text + "\n</doc>"
	case statusAmbiguous:
		lines := []string{d.Hint}
		for _, c := range d.Candidates {
			line := "- " + c.ID + ": " + c.Title
			if c.Kind != "" {
				line += " (" + c.Kind + ")"
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}
	return d.Hint
}

// sameWords reports whether a page's name and its title have the same
// words, whatever their case and punctuation, so the title adds nothing.
func sameWords(name, title string) bool {
	words := func(s string) string {
		return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	}
	return words(name) == words(title)
}
