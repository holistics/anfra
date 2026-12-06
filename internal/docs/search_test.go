package docs

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func testLibrary() *Library {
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
	return newLibrary(asset{Corpus: c, Index: newStoredIndex(c)})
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
	l := testLibrary()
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
	stems := map[string]bool{"rank": true}
	tests := []struct {
		name, text, want string
	}{
		{
			name: "without markup",
			text: "## Syntax [#syntax]\n\n- Use **[rank](amql:/reference/rank)** to `rank` rows.\n\n| a | b |\n|---|---|\n| x | y |\n",
			want: "Syntax Use rank to rank rows. a b x y",
		},
		{
			name: "around the words that matched",
			text: strings.Repeat("Some words that don't match. ", 20) + "Here the rank matches. " + strings.Repeat("More words after it. ", 20),
			want: "… match. Some words that don't match. Here the rank matches. More words after it. More words after it. More words after it. More words after it. More words after it. More words after it. More words …",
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
	}
	for _, tt := range tests {
		if got := snippet(tt.text, stems); got != tt.want {
			t.Errorf("%s:\n got %q\nwant %q", tt.name, got, tt.want)
		}
	}
}
