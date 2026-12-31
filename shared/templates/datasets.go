package templates

import (
	"bytes"
	"slices"
	"strings"

	"golang.org/x/net/html"
)

// datasetsMeta is the span of an app's <meta name="anfra-datasets"> tag.
type datasetsMeta struct {
	start, end int
}

// datasetsMetas are app's anfra-datasets metas, in document order. One in a
// comment or a script doesn't count.
func datasetsMetas(app []byte) []datasetsMeta {
	var out []datasetsMeta
	z := html.NewTokenizer(bytes.NewReader(app))
	offset := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out
		}
		start := offset
		offset += len(z.Raw())
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		if t := z.Token(); t.Data == "meta" && metaNamed(t, "anfra-datasets") {
			out = append(out, datasetsMeta{start: start, end: offset})
		}
	}
}

func metaNamed(t html.Token, name string) bool {
	i := slices.IndexFunc(t.Attr, func(a html.Attribute) bool { return a.Key == "name" })
	return i >= 0 && strings.EqualFold(strings.TrimSpace(t.Attr[i].Val), name)
}

// listDatasets is app listing datasets: its first anfra-datasets meta
// rewritten to them, and any other removed, or, with none, one put at the top
// of its <head>. Everything else keeps its bytes.
func listDatasets(app []byte, datasets []string) []byte {
	return splice(app, listingEdits(app, datasets))
}

// listingEdits are the edits listDatasets makes.
func listingEdits(app []byte, datasets []string) []edit {
	meta := []byte(`<meta name="anfra-datasets" content="` + html.EscapeString(strings.Join(datasets, " ")) + `">`)
	metas := datasetsMetas(app)
	if len(metas) == 0 {
		at := headStart(app)
		return []edit{{at, at, meta}}
	}
	edits := []edit{{metas[0].start, metas[0].end, meta}}
	for _, m := range metas[1:] {
		edits = append(edits, edit{m.start, m.end, nil})
	}
	return edits
}
