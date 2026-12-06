package docs

import (
	"strings"
	"testing"
)

// namedLibrary is a library with names, aliases and website anchors.
func namedLibrary() *Library {
	page := func(id, title, text string, webAnchors ...string) Page {
		return Page{ID: id, Title: title, Description: "About " + title + ".", URL: "https://example.com/" + id[strings.IndexByte(id, ':')+2:],
			WebAnchors: webAnchors, Text: text, Chunks: Chunks(text)}
	}
	running := page("amql:/reference/functions/running_total", "running_total",
		"Sums a metric over time.\n\n## Syntax\n\nrunning_total(metric)\n\n## Examples\n\n### By month\n\nrunning_total(revenue) by month.\n", "syntax", "examples", "by-month")
	running.Aliases = []string{"amql:/reference/functions/cumulative"}
	c := Corpus{
		Folders: []Folder{{ID: "amql:/cookbook/"}, {ID: "amql:/reference/"}},
		Pages: []Page{
			page("amql:/cookbook/rank", "Rank", "Rank products by revenue.\n"),
			page("amql:/reference/aml/dataset", "Dataset",
				"A dataset groups models.\n\n## Parameters\n\n| Parameter name | Description |\n|---|---|\n| models | The models it includes |\n\n## Example\n\nA dataset with models and relationships, and models again.\n"),
			page("amql:/reference/errors", "Errors", "Every error.\n\n## ERR-104: Fanout [#ERR-104]\n\nAn aggregate across a fanout.\n", "ERR-104"),
			page("amql:/reference/functions/rank", "rank", "Rank rows.\n\n## Syntax\n\nrank(order: revenue)\n"),
			running,
		},
		Names: []Name{
			{Name: "Dataset", Kind: NameType, ID: "amql:/reference/aml/dataset"},
			{Name: "Dataset.models", Kind: NameField, ID: "amql:/reference/aml/dataset#parameters"},
			{Name: "ERR-104", Kind: NameError, ID: "amql:/reference/errors#ERR-104"},
			{Name: "rank", Kind: NameFunction, ID: "amql:/reference/functions/rank"},
			{Name: "Rank", Kind: NameType, ID: "amql:/cookbook/rank"},
			{Name: "running_total", Kind: NameFunction, ID: "amql:/reference/functions/running_total"},
		},
	}
	return newLibrary(asset{Corpus: c, Index: newStoredIndex(c)})
}

func TestResolve(t *testing.T) {
	l := namedLibrary()
	tests := []struct {
		name, arg string
		// want is the status and the id, then each candidate's id and kind.
		want string
	}{
		{"a page", "amql:/reference/functions/rank", "found amql:/reference/functions/rank"},
		{"a section", "amql:/reference/functions/running_total#syntax", "found amql:/reference/functions/running_total#syntax"},
		{"an h3 inside a short section, which the section holds", "amql:/reference/functions/running_total#by-month", "found amql:/reference/functions/running_total#examples"},
		{"a short top, which joined the chunk after it", "amql:/reference/functions/running_total#top", "found amql:/reference/functions/running_total#syntax"},
		{"an anchor in another case", "amql:/reference/errors#err-104", "found amql:/reference/errors#ERR-104"},
		{"a folder", "amql:/cookbook/", "found amql:/cookbook/ (folder)"},
		{"a folder without its final /", "amql:/cookbook", "found amql:/cookbook/ (folder)"},
		{"a name, in another case", "dataset.MODELS", "found amql:/reference/aml/dataset#parameters"},
		{"a name of a page", "running_total", "found amql:/reference/functions/running_total"},
		{"a name with two entries", "RANK", "ambiguous RANK: amql:/reference/functions/rank function, amql:/cookbook/rank type"},
		{"an old id", "amql:/reference/functions/cumulative#syntax", "found amql:/reference/functions/running_total#syntax"},
		{"an id from memory", "amql:/functions/rank", "ambiguous amql:/functions/rank: amql:/reference/functions/rank, amql:/cookbook/rank"},
		{"a misspelt id", "amql:/reference/functions/rnning_total", "ambiguous amql:/reference/functions/rnning_total: amql:/reference/functions/running_total"},
		{"a misspelt name", "rnning_totl", "ambiguous rnning_totl: amql:/reference/functions/running_total function"},
		{"an anchor the page doesn't have", "amql:/reference/functions/running_total#syntx", "ambiguous amql:/reference/functions/running_total#syntx: amql:/reference/functions/running_total, amql:/reference/functions/running_total#syntax"},
		{"nothing like it", "amql:/reference/functions/moving_median", "not_found amql:/reference/functions/moving_median"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := l.Resolve(tt.arg)
			got := string(r.Status) + " " + r.ID
			if r.Folder {
				got += " (folder)"
			}
			var candidates []string
			for _, c := range r.Candidates {
				candidates = append(candidates, strings.TrimSpace(c.ID+" "+c.Kind))
			}
			if len(candidates) > 0 {
				got += ": " + strings.Join(candidates, ", ")
			}
			if got != tt.want {
				t.Errorf("Resolve(%q)\n got %s\nwant %s", tt.arg, got, tt.want)
			}
		})
	}
}

func TestResolveText(t *testing.T) {
	l := namedLibrary()
	r := l.Resolve("amql:/reference/functions/running_total#syntax")
	if want := "Sums a metric over time.\n\n## Syntax\n\nrunning_total(metric)"; r.Text != want {
		t.Errorf("text = %q, want %q", r.Text, want)
	}
	if want := "https://example.com/reference/functions/running_total#syntax"; r.URL != want {
		t.Errorf("url = %q, want %q", r.URL, want)
	}
	// The website has no heading for the Parameters section.
	if r := l.Resolve("Dataset.models"); r.URL != "https://example.com/reference/aml/dataset" {
		t.Errorf("url = %q, want the page's, without an anchor", r.URL)
	}
}

func TestSearchName(t *testing.T) {
	l := namedLibrary()
	// Dataset.models is the phrase "dataset models", which the Example
	// section has and the Parameters section doesn't.
	got := search(t, l, SearchParams{Queries: []string{"Dataset.models"}, Limit: 1})
	if want := []string{"amql: amql:/reference/aml/dataset#parameters"}; strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got %q, want %q", got, want)
	}
}
