package docs

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

const (
	// DefaultHitsPerSource is the most hits per source when SearchParams.Limit is 0.
	DefaultHitsPerSource = 3
	// maxHitsPerPage keeps one long page from filling the results.
	maxHitsPerPage = 2
	// rankedPerQuery is how many chunks each query ranks before the
	// queries' rankings are merged.
	rankedPerQuery = 50
	// rrfK is reciprocal rank fusion's constant.
	rrfK = 60
	// exactMatchBoost multiplies the score of a chunk whose page's title, or
	// one of whose h3s, equals the whole query.
	exactMatchBoost = 2
)

// SearchParams are what Search takes.
type SearchParams struct {
	// Queries are ranked each on its own, and their rankings merged. The
	// first counts double.
	Queries []string
	// Sources, if any, are the only sources to search, such as "amql".
	Sources []string
	// Prefix, if any, keeps only the sections whose id starts with it. A
	// folder's id may leave out its final "/".
	Prefix string
	// Limit is the most hits per source, DefaultHitsPerSource if 0.
	Limit int
}

// SourceHits are the hits of one source, best first.
type SourceHits struct {
	Source string
	Hits   []Hit
}

// Hit is a section that matched a search.
type Hit struct {
	// ID is the section's id, such as amql:/reference/aql/functions/time/running_total#syntax.
	ID string
	// Title is its page's title.
	Title string
	// Headings is its heading path below the title, empty for "top".
	Headings []string
	// Snippet is about 200 characters of the section around the phrases that
	// matched, without markup, or a function's syntax when a query is exactly
	// its name.
	Snippet string
}

// ErrNoWords is Search's error for a query with nothing to search for: one
// that's empty, or only excludes words.
var ErrNoWords = errors.New("the query has no words to search for")

// Search finds the sections that best match the queries, grouped by source.
// The source with the best hit comes first.
func (l *Library) Search(p SearchParams) ([]SourceHits, error) {
	queries, merged, err := l.ranked(p)
	if err != nil {
		return nil, err
	}
	limit := cmp.Or(p.Limit, DefaultHitsPerSource)
	phrases := queryPhrases(queries)
	// functions are the functions that a query names exactly, by the chunk that defines each.
	functions := map[int32]string{}
	for _, text := range p.Queries {
		for _, ch := range l.nameChunks(text, nil) {
			functions[ch] = strings.TrimSpace(text)
		}
	}
	var results []SourceHits
	perPage := map[int]int{}
	for _, ch := range merged {
		lc := l.chunks[ch]
		page := l.corpus.Pages[lc.page]
		if perPage[lc.page] >= maxHitsPerPage {
			continue
		}
		source, _, _ := strings.Cut(page.ID, ":")
		i := slices.IndexFunc(results, func(s SourceHits) bool { return s.Source == source })
		if i < 0 {
			results = append(results, SourceHits{Source: source})
			i = len(results) - 1
		}
		if len(results[i].Hits) >= limit {
			continue
		}
		perPage[lc.page]++
		chunk := page.Chunks[lc.chunk]
		snippet, err := l.snippet(ch, functions[ch], phrases)
		if err != nil {
			return nil, err
		}
		results[i].Hits = append(results[i].Hits, Hit{
			ID:       lc.id,
			Title:    page.Title,
			Headings: chunk.Headings,
			Snippet:  snippet,
		})
	}
	return results, nil
}

// ranked parses the queries, and returns them with every chunk they match,
// best first, before the chunks are grouped by source and page. When a query is
// exactly a name, the chunks that define it come first, whatever their scores
// and the other queries: someone who gives a name wants what it names.
func (l *Library) ranked(p SearchParams) ([]query, []int32, error) {
	queries := make([]query, len(p.Queries))
	for i, text := range p.Queries {
		var err error
		if queries[i], err = l.index.parseQuery(text); err != nil {
			return nil, nil, err
		}
		if len(queries[i].optional) == 0 && len(queries[i].required) == 0 {
			return nil, nil, fmt.Errorf("%w: %q. Give it a word that isn't excluded with -", ErrNoWords, text)
		}
	}
	allowed := l.allowedChunks(p.Sources, p.Prefix)
	var rankings [][]int32
	var named []int32
	for i, q := range queries {
		ranking, err := l.rank(q, allowed)
		if err != nil {
			return nil, nil, err
		}
		rankings = append(rankings, ranking)
		named = append(named, l.nameChunks(p.Queries[i], allowed)...)
	}
	var ranked []int32
	for _, ch := range append(named, l.merge(rankings)...) {
		if !slices.Contains(ranked, ch) {
			ranked = append(ranked, ch)
		}
	}
	return queries, ranked, nil
}

// allowedChunks returns which chunks the sources and the prefix allow, or nil
// if they allow every chunk.
func (l *Library) allowedChunks(sources []string, prefix string) []bool {
	if len(sources) == 0 && prefix == "" {
		return nil
	}
	if prefix != "" && !strings.HasSuffix(prefix, "/") && !strings.Contains(prefix, "#") &&
		slices.ContainsFunc(l.corpus.Folders, func(f Folder) bool { return f.ID == prefix+"/" }) {
		prefix += "/"
	}
	allowed := make([]bool, len(l.chunks))
	for i, lc := range l.chunks {
		source, _, _ := strings.Cut(lc.id, ":")
		allowed[i] = (len(sources) == 0 || slices.Contains(sources, source)) && strings.HasPrefix(lc.id, prefix)
	}
	return allowed
}

// nameChunks returns the chunks that define a query that is exactly a name,
// ignoring case, such as Dataset.models or ERR-104, if the sources and the
// prefix allow them. A name of a page is the page's first chunk.
func (l *Library) nameChunks(text string, allowed []bool) []int32 {
	var out []int32
	for _, i := range l.names[strings.ToLower(strings.TrimSpace(text))] {
		r := l.Resolve(l.corpus.Names[i].ID)
		if r.Status != Found || r.page < 0 {
			continue
		}
		ch := l.chunkOf(r)
		if (allowed == nil || allowed[ch]) && !slices.Contains(out, ch) {
			out = append(out, ch)
		}
	}
	return out
}

// chunkOf is the chunk that a page or a section found is ranked as: the
// section's chunk, or the page's first chunk.
func (l *Library) chunkOf(r Resolution) int32 {
	if r.chunk >= 0 {
		return r.chunk
	}
	return l.firstChunks[r.page]
}

// rank returns the best chunks for one query, best first: at most
// rankedPerQuery of them.
func (l *Library) rank(q query, allowed []bool) ([]int32, error) {
	scores, err := l.index.scores(q)
	if err != nil {
		return nil, err
	}
	for ch := range scores {
		if allowed != nil && !allowed[ch] {
			delete(scores, ch)
			continue
		}
		lc := l.chunks[ch]
		if l.titles[lc.page] == q.words {
			scores[ch] *= exactMatchBoost
		}
		if slices.Contains(lc.h3s, q.words) {
			scores[ch] *= exactMatchBoost
		}
	}
	ranked := make([]int32, 0, len(scores))
	for ch := range scores {
		ranked = append(ranked, ch)
	}
	slices.SortFunc(ranked, func(a, b int32) int {
		return cmp.Or(cmp.Compare(scores[b], scores[a]), cmp.Compare(l.chunks[a].id, l.chunks[b].id))
	})
	return ranked[:min(len(ranked), rankedPerQuery)], nil
}

// merge merges the queries' rankings by reciprocal rank: a chunk scores
// 1/(rrfK + rank) for each query that ranked it, doubled for the first query.
// A chunk that several queries found rises above one that only one found.
func (l *Library) merge(rankings [][]int32) []int32 {
	scores := map[int32]float64{}
	for i, ranking := range rankings {
		weight := 1.0
		if i == 0 {
			weight = 2
		}
		for rank, ch := range ranking {
			scores[ch] += weight / float64(rrfK+rank+1)
		}
	}
	merged := make([]int32, 0, len(scores))
	for ch := range scores {
		merged = append(merged, ch)
	}
	slices.SortFunc(merged, func(a, b int32) int {
		return cmp.Or(cmp.Compare(scores[b], scores[a]), cmp.Compare(l.chunks[a].id, l.chunks[b].id))
	})
	return merged
}

// queryPhrases are the phrases that any of the queries searches for, to find
// what matched in a snippet.
func queryPhrases(queries []query) []string {
	var phrases []string
	for _, q := range queries {
		phrases = append(append(phrases, q.required...), q.optional...)
	}
	return uniquePhrases(phrases)
}
