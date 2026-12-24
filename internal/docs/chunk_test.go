package docs

import (
	"reflect"
	"strings"
	"testing"
)

// The expected texts and anchors are what mdast-util-to-string and
// github-slugger give for the same headings, as the docs' websites make them.
func TestHeadings(t *testing.T) {
	text := strings.Join([]string{
		"## Option 1: `trailing_period()`",
		"## **Explore 1**: the basics",
		"## Café & naïve — Ünïcode",
		"## Option 1: `trailing_period()`",
		"### snake_case and *emphasis* and [a link](amql:/x)",
		`### Escaped \_under\_ and ` + "`<=`",
		"## Syntax [#syntax]",
		"```aql",
		"## not a heading, in a fence",
		"```",
		"#### Closed ####",
	}, "\n")
	var got [][2]string
	for _, h := range Headings(text) {
		got = append(got, [2]string{h.Text, h.Anchor})
	}
	want := [][2]string{
		{"Option 1: trailing_period()", "option-1-trailing_period"},
		{"Explore 1: the basics", "explore-1-the-basics"},
		{"Café & naïve — Ünïcode", "café--naïve--ünïcode"},
		{"Option 1: trailing_period()", "option-1-trailing_period-1"},
		{"snake_case and emphasis and a link", "snake_case-and-emphasis-and-a-link"},
		{"Escaped _under_ and <=", "escaped-_under_-and-"},
		{"Syntax", "syntax"},
		{"Closed", "closed"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Headings:\n got %q\nwant %q", got, want)
	}
}

// chunkSummary is a chunk's anchor, heading path and size in tokens.
type chunkSummary struct {
	anchor   string
	headings string
	tokens   int
}

func summarize(chunks []Chunk) []chunkSummary {
	out := make([]chunkSummary, len(chunks))
	for i, c := range chunks {
		out[i] = chunkSummary{c.Anchor, strings.Join(c.Headings, " › "), c.Tokens}
	}
	return out
}

// prose returns about n tokens of text, as lines of 40 bytes.
func prose(n int) string {
	return strings.Repeat(strings.Repeat("word ", 7)+"done\n", n*bytesPerToken/40)
}

func TestChunks(t *testing.T) {
	t.Run("a short introduction joins the first section, and short sections stay whole", func(t *testing.T) {
		text := "Intro.\n\n## Syntax\n\n" + prose(100) + "## Notes\n\nShort.\n"
		chunks := Chunks(text)
		want := []chunkSummary{{"syntax", "Syntax", 104}, {"notes", "Notes", 4}}
		if got := summarize(chunks); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if chunks[0].Start != 0 || !reflect.DeepEqual(chunks[0].Joined, []string{"top"}) {
			t.Errorf("the introduction should join the first chunk, so that top resolves to it: start %d, joined %v", chunks[0].Start, chunks[0].Joined)
		}
	})

	t.Run("a long section is cut at its h3s", func(t *testing.T) {
		text := prose(100) + "## Functions\n\n" + prose(100) +
			"### sum\n\n" + prose(300) + "### avg\n\n" + prose(300) + "#### Example\n\nx\n"
		want := []chunkSummary{
			{"top", "", 100},
			{"functions", "Functions", 103},
			{"sum", "Functions › sum", 302},
			{"avg", "Functions › avg", 306},
		}
		chunks := Chunks(text)
		if got := summarize(chunks); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if sub := chunks[3].Subheadings; len(sub) != 1 || sub[0].Anchor != "example" {
			t.Errorf("avg's subheadings = %v, want its h4 Example", sub)
		}
	})

	t.Run("a page that starts with an h3 is cut at that h3 too", func(t *testing.T) {
		// As the inline function pages do: each function is an h3, with no h2.
		text := "### abs\n\n" + prose(300) + "### sqrt\n\n" + prose(300)
		want := []chunkSummary{{"abs", "abs", 302}, {"sqrt", "sqrt", 302}}
		chunks := Chunks(text)
		if got := summarize(chunks); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if !reflect.DeepEqual(chunks[0].Joined, []string{"top"}) {
			t.Errorf("the empty top should join abs, so that top resolves to it: joined %v", chunks[0].Joined)
		}
	})

	t.Run("a heading with no text before its first h3 joins that h3", func(t *testing.T) {
		text := prose(100) + "## Example\n\n### Flow\n\n" + prose(400) + "### Code\n\n" + prose(300)
		want := []chunkSummary{{"top", "", 100}, {"flow", "Example › Flow", 405}, {"code", "Example › Code", 302}}
		chunks := Chunks(text)
		if got := summarize(chunks); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		if !reflect.DeepEqual(chunks[1].Joined, []string{"example"}) || len(chunks[1].Subheadings) > 0 {
			t.Errorf("example should resolve to flow, and not be a heading inside it: joined %v, subheadings %v", chunks[1].Joined, chunks[1].Subheadings)
		}
	})

	t.Run("a section with h3s under the size to cut stays whole", func(t *testing.T) {
		text := prose(100) + "## Syntax\n\n" + prose(100) + "### Inputs\n\n" + prose(100)
		want := []chunkSummary{{"top", "", 100}, {"syntax", "Syntax", 205}}
		if got := summarize(Chunks(text)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("a chunk over the maximum splits at its best cut point, a blank line", func(t *testing.T) {
		text := prose(100) + "## Examples\n\n" + prose(500) + "\n" + prose(800)
		want := []chunkSummary{
			{"top", "", 100},
			{"examples", "Examples", 503},
			{"examples~2", "Examples", 800},
		}
		if got := summarize(Chunks(text)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("a chunk over the maximum never splits inside a code fence", func(t *testing.T) {
		// The maximum size falls inside the fence, so the cut comes before it.
		text := prose(100) + "## Examples\n\n" + prose(1000) + "```aql\n" + prose(400) + "```\n" + prose(100)
		want := []chunkSummary{
			{"top", "", 100},
			{"examples", "Examples", 1003},
			{"examples~2", "Examples", 502},
		}
		if got := summarize(Chunks(text)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})

	t.Run("a heading in a code fence doesn't start a section", func(t *testing.T) {
		text := prose(100) + "## Setup\n\n```bash\n## not a heading\n```\n"
		want := []chunkSummary{{"top", "", 100}, {"setup", "Setup", 9}}
		if got := summarize(Chunks(text)); !reflect.DeepEqual(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}
