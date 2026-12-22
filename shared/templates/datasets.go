package templates

import (
	"bytes"
	"fmt"
	"maps"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// datasetsMeta is an app's <meta name="anfra-datasets">: its tag's span in
// the app's HTML, and the line it starts on.
type datasetsMeta struct {
	start, end, line int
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
			out = append(out, datasetsMeta{start: start, end: offset, line: lineAt(string(app), start)})
		}
	}
}

func metaNamed(t html.Token, name string) bool {
	i := slices.IndexFunc(t.Attr, func(a html.Attribute) bool { return a.Key == "name" })
	return i >= 0 && strings.EqualFold(strings.TrimSpace(t.Attr[i].Val), name)
}

// listDatasets is app listing datasets: its first anfra-datasets meta
// rewritten to them, and any other removed, or, with none, one put first in
// its <head>. Everything else keeps its bytes.
func listDatasets(app []byte, datasets []string) []byte {
	meta := []byte(`<meta name="anfra-datasets" content="` + html.EscapeString(strings.Join(datasets, " ")) + `">`)
	metas := datasetsMetas(app)
	if len(metas) == 0 {
		return insertInHead(app, meta)
	}
	var out []byte
	at := 0
	for i, m := range metas {
		out = append(out, app[at:m.start]...)
		if i == 0 {
			out = append(out, meta...)
		}
		at = m.end
	}
	return append(out, app[at:]...)
}

// handleDatasets are the datasets an app's handles name, sorted, each once.
func handleDatasets(ex anfranode.AppExtractResult) []string {
	var names []string
	for _, d := range ex.Datasets {
		names = append(names, d.Value)
	}
	slices.Sort(names)
	return slices.Compact(names)
}

// datasetsFindings are where the app at p breaks the rule for its
// anfra-datasets meta. With modeling, it lists exactly the datasets its
// handles name: the server refuses one it leaves out, and add maps each it
// lists. Without, it lists none, since the template can't know the user's.
func datasetsFindings(p, src string, ex anfranode.AppExtractResult, modeling bool) []Finding {
	listed, found := repoformat.AppDatasetList([]byte(src))
	metas := datasetsMetas([]byte(src))
	line := 1
	if len(metas) > 0 {
		line = metas[0].line
	} else if at, ok := headContent([]byte(src)); ok {
		line = lineAt(src, at)
	}
	if !modeling {
		switch {
		case !found:
			return []Finding{{File: p, Line: line, Message: `the app has no <meta name="anfra-datasets" content="">. Add it to the app's <head>. ` +
				"The template ships no modeling, so it can't know the user's datasets: add asks which of theirs the app may use, and lists them there"}}
		case len(listed) > 0:
			return []Finding{{File: p, Line: line, Message: fmt.Sprintf(`the app's <meta name="anfra-datasets"> lists %s, but the template ships no modeling, so it can't know the user's datasets. `+
				`Leave the list empty, as content="", and add asks which of theirs the app may use, and lists them there`, strings.Join(listed, " "))}}
		}
		return nil
	}
	handles := handleDatasets(ex)
	if !found {
		return []Finding{{File: p, Line: line, Message: fmt.Sprintf(`the app has no <meta name="anfra-datasets">, so once installed it could query no dataset. `+
			`Add <meta name="anfra-datasets" content="%s"> to its <head>, listing the datasets its Anfra.dataset calls name`, strings.Join(handles, " "))}}
	}
	var out []Finding
	seen := map[string]bool{}
	for _, d := range ex.Datasets {
		if slices.Contains(listed, d.Value) || seen[d.Value] {
			continue
		}
		seen[d.Value] = true
		out = append(out, Finding{File: p, Line: d.Line, Message: fmt.Sprintf(
			`the app's <meta name="anfra-datasets"> doesn't list %s, which Anfra.dataset('%s') names, so the server would refuse its queries. Add %s to the meta's content`, d.Value, d.Value, d.Value)})
	}
	for _, name := range listed {
		if !slices.Contains(handles, name) {
			out = append(out, Finding{File: p, Line: line, Message: fmt.Sprintf(
				`the app's <meta name="anfra-datasets"> lists %s, which none of its Anfra.dataset calls names. Remove %s from the meta's content, because add maps each dataset listed there onto one of the user's`, name, name)})
		}
	}
	return out
}

// Unlisted are hints at the repo's datasets an installed app of a template
// without modeling doesn't list, so can't use, in order of install and path.
// The user picked the app's datasets at install, from those the repo had
// then, and map --datasets changes them.
func (l Located) Unlisted(repo Repo) []Notice {
	all := slices.Compact(repo.Datasets())
	var out []Notice
	for _, name := range slices.Sorted(maps.Keys(l.Record.Installs)) {
		in := l.Record.Installs[name]
		if !in.picksDatasets() {
			continue
		}
		for _, p := range slices.Sorted(maps.Keys(in.Files)) {
			if in.Files[p].App == "" || l.Copied(name, p) || repo.Files[p] == nil {
				continue
			}
			listed := repoformat.AppDatasets(repo.Files[p])
			missing := slices.DeleteFunc(slices.Clone(all), func(d string) bool { return slices.Contains(listed, d) })
			if len(missing) == 0 {
				continue
			}
			out = append(out, Notice{Path: p, Message: fmt.Sprintf("%s doesn't list %d of the repo's datasets, %s, so it can't use them. `anfra template map %s --datasets all` lists every dataset.",
				p, len(missing), joinAnd(missing), name)})
		}
	}
	return out
}

// picksDatasets reports whether in's apps list the datasets the user picked:
// apps installed alone that map no template dataset, from a template without
// modeling.
func (in Install) picksDatasets() bool {
	return len(in.Parts.Apps) > 0 && !in.Parts.Modeling && len(in.Mapping.Datasets) == 0
}

// joinAnd is names as a list in a sentence: "A", "A and B", "A, B, and C".
func joinAnd(names []string) string {
	switch len(names) {
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
}
