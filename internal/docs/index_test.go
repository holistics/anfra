package docs

import (
	"database/sql"
	"errors"
	"math"
	"strings"
	"testing"

	_ "modernc.org/sqlite" // the "sqlite" driver, with FTS5
)

// fts5 is an FTS5 table that indexes a corpus's chunks as the Go index does:
// the same fields, the porter unicode61 tokenizer, and the fields' weights in
// bm25(). Row i+1 is chunk i.
type fts5 struct {
	db *sql.DB
}

func newFTS5(t *testing.T, c Corpus) fts5 {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // an in-memory database lives in its one connection
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE VIRTUAL TABLE chunks USING fts5(title, headings, about, path, body, tokenize = 'porter unicode61');
		CREATE VIRTUAL TABLE words USING fts5vocab(chunks, 'instance');`); err != nil {
		t.Fatal(err)
	}
	row := 0
	for _, p := range c.Pages {
		for _, ch := range p.Chunks {
			row++
			f := chunkFields(p, ch)
			if _, err := db.Exec(`INSERT INTO chunks(rowid, title, headings, about, path, body) VALUES (?, ?, ?, ?, ?, ?)`,
				row, f[0], f[1], f[2], f[3], f[4]); err != nil {
				t.Fatal(err)
			}
		}
	}
	return fts5{db}
}

// scores returns FTS5's bm25() for each chunk that holds any of the phrases,
// as a positive score, as the Go index gives it.
func (f fts5) scores(t *testing.T, phrases []string) map[int32]float64 {
	t.Helper()
	match := `"` + strings.Join(phrases, `" OR "`) + `"`
	rows, err := f.db.Query(`SELECT rowid, bm25(chunks, 4, 3, 3, 1.5, 1) FROM chunks WHERE chunks MATCH ?`, match)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	scores := map[int32]float64{}
	for rows.Next() {
		var row int32
		var score float64
		if err := rows.Scan(&row, &score); err != nil {
			t.Fatal(err)
		}
		scores[row-1] = -score
	}
	return scores
}

// goScores returns the Go index's BM25 scores for the phrases, before boosts.
func goScores(ix index, phrases []string) map[int32]float64 {
	var q query
	for _, text := range phrases {
		var p phrase
		for _, tok := range tokens(text) {
			p = append(p, stem(tok.word))
		}
		q.optional = append(q.optional, p)
	}
	return (&Library{index: ix}).scores(q, nil)
}

func checkScoresMatchFTS5(t *testing.T, ix index, f fts5, queries [][]string) {
	t.Helper()
	for _, phrases := range queries {
		want := f.scores(t, phrases)
		got := goScores(ix, phrases)
		if len(got) != len(want) {
			t.Errorf("%q: the Go index matched %d chunks, FTS5 %d", phrases, len(got), len(want))
		}
		for ch, w := range want {
			if g := got[ch]; math.Abs(g-w) > 1e-9*math.Abs(w) {
				t.Errorf("%q: chunk %d scores %v, FTS5 %v", phrases, ch, g, w)
			}
		}
	}
}

// The Go index ranks as FTS5's bm25() does, which every measurement of search
// used: the same matches, and the same scores.
func TestIndexScoresMatchFTS5(t *testing.T) {
	text := func(s string) Page {
		return Page{Text: s, Chunks: Chunks(s)}
	}
	pages := []Page{
		text("Use running_total to calculate a running total.\n\n## Syntax\n\nrunning_total(metric, dimension)\n\n## Examples\n\nTotals of revenue by month, and totals by year.\n"),
		text("Rank rows by a metric.\n\n## Syntax\n\nrank(order: revenue)\n\n## Ties\n\nThe same value gets the same rank.\n"),
		text("A window function computes over rows. Running sums, ranks and moving averages are window functions.\n"),
		text("## Café naïve Ünïcode\n\nRésumé of the month: 42 orders, 3.5% totals, ERR-104 and orders.amount.\n"),
	}
	pages[0].ID, pages[0].Title, pages[0].Description, pages[0].Keywords = "amql:/functions/running_total", "running_total", "Calculate a running total.", []string{"cumulative sum"}
	pages[1].ID, pages[1].Title, pages[1].Description = "amql:/functions/rank", "rank", "Rank rows."
	pages[2].ID, pages[2].Title, pages[2].Description = "amql:/concepts/window", "Window functions", "What a window function is."
	pages[3].ID, pages[3].Title, pages[3].Description = "anfra:/notes", "Notes", "Notes on months."
	c := Corpus{Pages: pages}

	checkScoresMatchFTS5(t, newStoredIndex(c).load(), newFTS5(t, c), [][]string{
		{"running"},
		{"running total"},
		{"totals"},
		{"rank", "window"},
		{"running total", "month", "cumulative sum"},
		{"resume"},
		{"err 104"},
		{"orders amount"},
		{"the"},
	})
}

// The same on the docs that scripts/docs-corpus built, when they're there:
// the words at every position, and the scores of a few queries.
func TestIndexMatchesFTS5OnTheDocs(t *testing.T) {
	l, err := Load()
	if errors.Is(err, ErrUnavailable) {
		t.Skip("no docs: build .docs/docs.gob.gz with scripts/docs-corpus to run this test")
	}
	if err != nil {
		t.Fatal(err)
	}
	f := newFTS5(t, l.corpus)

	rows, err := f.db.Query(`SELECT term, doc, col, offset FROM words ORDER BY doc, col, offset`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	fields := map[string]int{"title": fieldTitle, "headings": fieldHeadings, "about": fieldAbout, "path": fieldPath, "body": fieldBody}
	want := map[[2]int][]string{}
	for rows.Next() {
		var term, col string
		var doc, offset int
		if err := rows.Scan(&term, &doc, &col, &offset); err != nil {
			t.Fatal(err)
		}
		want[[2]int{doc - 1, fields[col]}] = append(want[[2]int{doc - 1, fields[col]}], term)
	}
	positions, differ := 0, 0
	for ch, lc := range l.chunks {
		p := l.corpus.Pages[lc.page]
		for field, text := range chunkFields(p, p.Chunks[lc.chunk]) {
			w := want[[2]int{ch, field}]
			toks := tokens(text)
			if len(toks) != len(w) {
				t.Errorf("%s, field %d: %d words, FTS5 %d", lc.id, field, len(toks), len(w))
				continue
			}
			for i, tok := range toks {
				positions++
				if stem(tok.word) != w[i] {
					differ++
					t.Errorf("%s, field %d, position %d: %q stems to %q, FTS5 %q", lc.id, field, i, tok.word, stem(tok.word), w[i])
				}
			}
		}
	}
	t.Logf("%d positions, %d differ from FTS5", positions, differ)

	checkScoresMatchFTS5(t, l.index, f, [][]string{
		{"running total", "month"},
		{"rank"},
		{"err 104"},
		{"cross filter", "interactions"},
		{"percent of total", "share"},
	})
}
