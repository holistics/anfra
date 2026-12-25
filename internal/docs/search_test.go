package docs

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// newTestLibrary is the library of a corpus, indexed.
func newTestLibrary(t *testing.T, c Corpus) *Library {
	t.Helper()
	data, err := buildIndex(c)
	if err != nil {
		t.Fatal(err)
	}
	l, err := newLibrary(asset{Corpus: c, Index: data})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.index.db.Close() })
	return l
}

func testLibrary(t *testing.T) *Library {
	t.Helper()
	page := func(id, title, text string) Page {
		return Page{ID: id, Title: title, Description: "About " + title + ".", Text: text, Chunks: Chunks(text)}
	}
	c := Corpus{
		Folders: []Folder{{ID: "amql:/cookbook/"}, {ID: "amql:/reference/functions/"}},
		Pages: []Page{
			page("amql:/cookbook/ranking", "Ranking",
				"Rank products by revenue with rank and dense_rank.\n\n## Top products\n\nRank products, then keep the top 10 ranks.\n\n## Ranks and ties\n\nRanks with ties, ranked by rank.\n"),
			page("amql:/reference/functions/aggregates", "Aggregate functions",
				"Aggregate a metric.\n\n## Functions\n\n### sum\n\nAdds the values.\n\n### avg\n\nAverages the values.\n"),
			page("amql:/reference/functions/dense_rank", "dense_rank",
				"Rank rows without gaps. dense_rank gives the same rank to ties, and the next rank follows.\n\n## Syntax\n\ndense_rank(order: revenue)\n"),
			page("amql:/reference/functions/rank", "rank",
				"Rank rows by a metric.\n\n## Syntax\n\nrank(order: revenue)\n\n## Ties\n\nThe same value gets the same rank.\n"),
			page("amql:/reference/functions/window_sum", "window_sum",
				"window_sum is the sum over a window: a sum of sums, the running sum of a sum.\n"),
			page("anfra:/interactions", "Add interactions",
				"Make charts interact.\n\n## Add a cross-filter\n\nA click filters the other chart. Rank the bars first.\n"),
		},
	}
	return newTestLibrary(t, c)
}

// hitIDs are the ids of the hits, by source, as "source: id, id".
func hitIDs(results []SourceHits) []string {
	var out []string
	for _, s := range results {
		var ids []string
		for _, h := range s.Hits {
			ids = append(ids, h.ID)
		}
		out = append(out, s.Source+": "+strings.Join(ids, ", "))
	}
	return out
}

func search(t *testing.T, l *Library, p SearchParams) []string {
	t.Helper()
	results, err := l.Search(p)
	if err != nil {
		t.Fatal(err)
	}
	return hitIDs(results)
}

func TestSearch(t *testing.T) {
	l := testLibrary(t)
	tests := []struct {
		name   string
		params SearchParams
		want   []string
	}{
		{
			name:   "a query that equals a page's title finds that page first, and a page gives at most 2 hits",
			params: SearchParams{Queries: []string{"rank"}},
			want: []string{
				"amql: amql:/reference/functions/rank#syntax, amql:/reference/functions/rank#ties, amql:/cookbook/ranking#ranks-and-ties",
				"anfra: anfra:/interactions#add-a-cross-filter",
			},
		},
		{
			name:   "a query that equals an h3 finds the chunk that holds it first",
			params: SearchParams{Queries: []string{"sum"}, Limit: 1},
			want:   []string{"amql: amql:/reference/functions/aggregates#functions"},
		},
		{
			name:   "sources",
			params: SearchParams{Queries: []string{"rank"}, Sources: []string{"anfra"}},
			want:   []string{"anfra: anfra:/interactions#add-a-cross-filter"},
		},
		{
			name:   "a prefix, which may be a folder's id without its final /",
			params: SearchParams{Queries: []string{"rank"}, Prefix: "amql:/cookbook"},
			want:   []string{"amql: amql:/cookbook/ranking#ranks-and-ties, amql:/cookbook/ranking#top-products"},
		},
		{
			// The cookbook's introduction, which names dense_rank, joined top-products.
			name:   "an excluded word leaves out the sections that hold it",
			params: SearchParams{Queries: []string{"rank -dense"}, Sources: []string{"amql"}, Limit: 5},
			want:   []string{"amql: amql:/cookbook/ranking#ranks-and-ties, amql:/reference/functions/rank#syntax, amql:/reference/functions/rank#ties"},
		},
		{
			name:   "a quoted phrase must appear",
			params: SearchParams{Queries: []string{`rank "same rank"`}},
			want:   []string{"amql: amql:/reference/functions/rank#ties, amql:/reference/functions/dense_rank#syntax"},
		},
		{
			name:   "a later query adds what the first doesn't find",
			params: SearchParams{Queries: []string{"averages", "cross filter"}},
			want: []string{
				"amql: amql:/reference/functions/aggregates#functions",
				"anfra: anfra:/interactions#add-a-cross-filter",
			},
		},
		{
			name:   "nothing matches",
			params: SearchParams{Queries: []string{"warehouse"}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := search(t, l, tt.params); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
		})
	}

	if _, err := l.Search(SearchParams{Queries: []string{"rank", "-rank"}}); !errors.Is(err, ErrNoWords) {
		t.Errorf("a query that only excludes words gave %v, want ErrNoWords", err)
	}
}

func TestMerge(t *testing.T) {
	l := &Library{chunks: []libraryChunk{{id: "a"}, {id: "b"}, {id: "c"}, {id: "d"}}}
	// b is second in both queries, which beats a, first in only the first
	// query. The first query counts double, so a beats c.
	got := l.merge([][]int32{{0, 1}, {2, 1, 3}})
	if want := []int32{1, 0, 2, 3}; !slices.Equal(got, want) {
		t.Errorf("merge = %v, want %v", got, want)
	}
}

func TestSnippet(t *testing.T) {
	filler := strings.Repeat("Some words that don't match. ", 20)
	tests := []struct {
		name, text string
		headings   []string
		phrases    []string // {"rank"} by default
		want       string
	}{
		{
			name:     "without markup or the section's own heading",
			text:     "## Syntax [#syntax]\n\n- Use **[rank](amql:/reference/rank)** to `rank` rows.\n\n### Ties\n\n| a | b |\n|---|---|\n| x | y |\n",
			headings: []string{"Syntax"},
			want:     "Use rank to rank rows. Ties a b x y",
		},
		{
			name: "from the start of the sentence that matched",
			text: filler + "Here, in some cases, such as this one or another one, the rank matches. " + filler,
			want: "… Here, in some cases, such as this one or another one, the rank matches. Some words that don't match. Some words that don't match. Some words that don't match. Some words …",
		},
		{
			name:    "around a whole name, not its words apart",
			text:    "Running a query gives a total, and running it again gives another total.\n\n" + filler + "\n\nThen running_total adds up.\n",
			phrases: []string{"running total"},
			want:    "… Then running_total adds up.",
		},
		{
			name: "from the prose, though the code matched too",
			text: "Rank rows.\n\n```aql\nrank(order: revenue)\n```\n",
			want: "Rank rows.",
		},
		{
			name: "from the code, when only the code matched",
			text: "Order rows.\n\n```aql\nrank(order: revenue)\n```\n",
			want: "rank(order: revenue)",
		},
		{
			name: "from the start, when nothing matched, as for a section found by its name",
			text: strings.Repeat("Order rows. ", 20),
			want: strings.Repeat("Order rows. ", 16) + "Order …",
		},
	}
	for _, tt := range tests {
		phrases := tt.phrases
		if phrases == nil {
			phrases = []string{"rank"}
		}
		l := &Library{index: textIndex(t, tt.text, tt.headings...)}
		got, err := l.snippet(0, "", phrases)
		if err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}
