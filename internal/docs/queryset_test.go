package docs

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// querySetFloors are the lowest hit@3 that each tag of the query set may
// score. Each is a little below the score, so that a docs release that moves
// a query or two passes, and one that breaks search doesn't. Raise a floor
// when search improves.
var querySetFloors = map[string]float64{
	"error":      0.8,
	"paraphrase": 0.5,
	"vague":      0.5,
	"anfra":      0.65,
}

// querySetHits is how many distinct pages a query's expected page must be in.
const querySetHits = 3

// queryCase is an entry of testdata/queries.yml.
type queryCase struct {
	Tag     string   `yaml:"tag"`
	Queries []string `yaml:"queries"`
	// Expect are the ids of pages. The query is found when one of them is in
	// its first querySetHits distinct pages.
	Expect []string `yaml:"expect"`
}

// TestQuerySet searches the docs that this anfra reads, .docs/docs.gob.gz in
// a dev build, with the query set, testdata/queries.yml. It reports hit@3 per
// tag, and fails when a tag falls below its floor. Run it with -v to see the
// scores and the misses.
func TestQuerySet(t *testing.T) {
	l := loadOrSkip(t)
	cases := querySet(t, l)

	found, total := map[string]int{}, map[string]int{}
	for _, c := range cases {
		pages, err := l.firstPages(c.Queries, querySetHits)
		if err != nil {
			t.Errorf("%q: %v", c.Queries, err)
			continue
		}
		total[c.Tag]++
		if slices.ContainsFunc(c.Expect, func(id string) bool { return slices.Contains(pages, id) }) {
			found[c.Tag]++
			continue
		}
		t.Logf("miss %s %q: want one of %v, got %v", c.Tag, c.Queries, c.Expect, pages)
	}

	tags := make([]string, 0, len(total))
	for tag := range total {
		tags = append(tags, tag)
	}
	slices.Sort(tags)
	for _, tag := range tags {
		score := float64(found[tag]) / float64(total[tag])
		floor, ok := querySetFloors[tag]
		if !ok {
			t.Errorf("tag %s has no floor in querySetFloors", tag)
		}
		t.Logf("%-10s hit@%d %.2f (%d of %d), floor %.2f", tag, querySetHits, score, found[tag], total[tag], floor)
		if score < floor {
			t.Errorf("%s queries score hit@%d %.2f, below their floor %.2f", tag, querySetHits, score, floor)
		}
	}
}

// TestNames checks every name in the corpus: a search for exactly the name
// ranks its section first, and `read` finds the section by the name.
func TestNames(t *testing.T) {
	l := loadOrSkip(t)
	for _, n := range l.corpus.Names {
		want := l.Resolve(n.ID)
		if want.Status != Found {
			t.Errorf("%s %s names %s, which isn't a page or a section", n.Kind, n.Name, n.ID)
			continue
		}
		// A name that several things share ranks each of their sections
		// first, in some order.
		shared := len(l.names[strings.ToLower(n.Name)])
		_, ranked, err := l.ranked(SearchParams{Queries: []string{n.Name}})
		if err != nil {
			t.Errorf("search %q: %v", n.Name, err)
			continue
		}
		var first []string
		for _, ch := range ranked[:min(shared, len(ranked))] {
			first = append(first, l.chunks[ch].id)
		}
		if !slices.Contains(first, l.chunks[l.chunkOf(want)].id) {
			t.Errorf("search %q ranks %v first, want %s", n.Name, first, want.ID)
		}

		got := l.Resolve(n.Name)
		switch {
		case shared == 1 && (got.Status != Found || got.ID != want.ID):
			t.Errorf("read %s gives %s %s, want found %s", n.Name, got.Status, got.ID, want.ID)
		case shared > 1 && (got.Status != Ambiguous || !slices.ContainsFunc(got.Candidates, func(c Candidate) bool { return c.ID == n.ID })):
			t.Errorf("read %s gives %s %v, want ambiguous with %s", n.Name, got.Status, got.Candidates, n.ID)
		}
	}
}

// loadOrSkip loads the docs that this anfra reads, and skips the test if
// there are none: build them with `make docs`.
func loadOrSkip(t *testing.T) *Library {
	t.Helper()
	l, err := Load()
	if errors.Is(err, ErrUnavailable) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// querySet reads testdata/queries.yml. It fails on an expected id that isn't
// a page, because the file is then out of date.
func querySet(t *testing.T, l *Library) []queryCase {
	t.Helper()
	data, err := os.ReadFile("testdata/queries.yml")
	if err != nil {
		t.Fatal(err)
	}
	var cases []queryCase
	if err := yaml.Unmarshal(data, &cases); err != nil {
		t.Fatalf("testdata/queries.yml: %v", err)
	}
	for _, c := range cases {
		for _, id := range c.Expect {
			if _, ok := l.pages[id]; !ok {
				t.Errorf("testdata/queries.yml expects %s, which isn't a page. If the docs renamed it, use its new id", id)
			}
		}
	}
	return cases
}

// firstPages returns the ids of the first n distinct pages that a search for
// the queries ranks, across every source.
func (l *Library) firstPages(queries []string, n int) ([]string, error) {
	_, ranked, err := l.ranked(SearchParams{Queries: queries})
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	var pages []string
	for _, ch := range ranked {
		id := l.corpus.Pages[l.chunks[ch].page].ID
		if !slices.Contains(pages, id) {
			pages = append(pages, id)
		}
		if len(pages) == n {
			break
		}
	}
	return pages, nil
}
