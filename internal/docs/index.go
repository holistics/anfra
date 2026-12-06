package docs

import (
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
)

// The fields of a chunk that search indexes. A match in a field counts as
// much as the field's weight.
const (
	fieldTitle    = iota // the page's title
	fieldHeadings        // the chunk's heading path
	fieldAbout           // the page's description and keywords
	fieldPath            // the page's path
	fieldBody            // the chunk's text, code included
	fieldCount
)

var fieldWeights = [fieldCount]float64{4, 3, 3, 1.5, 1}

// BM25's parameters, as FTS5's bm25() fixes them.
const (
	bm25K1 = 1.2
	bm25B  = 0.75
)

// chunkFields returns the text of each field of a page's chunk. Every chunk
// of a page carries the page's title, description, keywords and path, so that
// it doesn't lose its page's context.
func chunkFields(p Page, c Chunk) [fieldCount]string {
	_, path, _ := strings.Cut(p.ID, ":")
	return [fieldCount]string{
		fieldTitle:    p.Title,
		fieldHeadings: strings.Join(c.Headings, "\n"),
		fieldAbout:    strings.Join(append([]string{p.Description}, p.Keywords...), "\n"),
		fieldPath:     path,
		fieldBody:     p.Text[c.Start:c.End],
	}
}

// storedIndex is the search index as the asset stores it. It holds lists, not
// maps, so that the same corpus always gives the same bytes. Each posting
// list stores its chunks and positions as differences from the one before,
// which gzip compresses better.
type storedIndex struct {
	// Stems are every stem in the docs, sorted, and Postings each one's postings.
	Stems    []string
	Postings []storedPostings
	// Lengths are each chunk's number of words in each field: fieldCount
	// numbers per chunk, in the corpus's order of chunks.
	Lengths []int32
	// Words are every word in the docs, before stemming, sorted, and
	// WordCounts how often each appears. Typo correction reads them.
	Words      []string
	WordCounts []int32
}

// storedPostings are a stem's postings: one entry per chunk and field that
// holds the stem, in order.
type storedPostings struct {
	// Chunks are each entry's chunk, as the difference from the entry before.
	Chunks []int32
	Fields []byte
	// Counts are how many positions each entry has, and Positions the
	// positions, each as the difference from the one before in its entry.
	Counts    []int32
	Positions []int32
}

// newStoredIndex indexes every chunk of the corpus.
func newStoredIndex(c Corpus) storedIndex {
	var s storedIndex
	postings := map[string][]posting{}
	words := map[string]int32{}
	chunk := int32(0)
	for _, p := range c.Pages {
		for _, ch := range p.Chunks {
			for field, text := range chunkFields(p, ch) {
				toks := tokens(text)
				s.Lengths = append(s.Lengths, int32(len(toks)))
				for pos, t := range toks {
					words[t.word]++
					st := stem(t.word)
					list := postings[st]
					if n := len(list); n == 0 || list[n-1].chunk != chunk || list[n-1].field != uint8(field) {
						list = append(list, posting{chunk: chunk, field: uint8(field)})
					}
					last := &list[len(list)-1]
					last.positions = append(last.positions, int32(pos))
					postings[st] = list
				}
			}
			chunk++
		}
	}

	s.Stems = slices.Sorted(maps.Keys(postings))
	for _, st := range s.Stems {
		var sp storedPostings
		prevChunk := int32(0)
		for _, e := range postings[st] {
			sp.Chunks = append(sp.Chunks, e.chunk-prevChunk)
			sp.Fields = append(sp.Fields, e.field)
			sp.Counts = append(sp.Counts, int32(len(e.positions)))
			prev := int32(0)
			for _, pos := range e.positions {
				sp.Positions = append(sp.Positions, pos-prev)
				prev = pos
			}
			prevChunk = e.chunk
		}
		s.Postings = append(s.Postings, sp)
	}
	s.Words = slices.Sorted(maps.Keys(words))
	for _, w := range s.Words {
		s.WordCounts = append(s.WordCounts, words[w])
	}
	return s
}

// index is the search index, loaded: maps rebuilt, and differences added up.
type index struct {
	// postings are each stem's entries, ordered by chunk, then field.
	postings map[string][]posting
	// lengths are each chunk's number of words, all fields together.
	lengths   []int32
	avgLength float64
	// words are how often each word appears, before stemming.
	words map[string]int32
}

// posting is where a stem appears in one field of one chunk.
type posting struct {
	chunk     int32
	field     uint8
	positions []int32
}

func (s storedIndex) load() index {
	ix := index{
		postings: make(map[string][]posting, len(s.Stems)),
		words:    make(map[string]int32, len(s.Words)),
	}
	for i, st := range s.Stems {
		sp := s.Postings[i]
		list := make([]posting, len(sp.Chunks))
		chunk, at := int32(0), 0
		for j := range sp.Chunks {
			chunk += sp.Chunks[j]
			positions := make([]int32, sp.Counts[j])
			pos := int32(0)
			for k := range positions {
				pos += sp.Positions[at]
				positions[k] = pos
				at++
			}
			list[j] = posting{chunk: chunk, field: sp.Fields[j], positions: positions}
		}
		ix.postings[st] = list
	}
	total := int64(0)
	for i := 0; i < len(s.Lengths); i += fieldCount {
		n := int32(0)
		for _, l := range s.Lengths[i : i+fieldCount] {
			n += l
		}
		ix.lengths = append(ix.lengths, n)
		total += int64(n)
	}
	if len(ix.lengths) > 0 {
		ix.avgLength = float64(total) / float64(len(ix.lengths))
	}
	for i, w := range s.Words {
		ix.words[w] = s.WordCounts[i]
	}
	return ix
}

// phrase is a word, or words that must be next to each other, as stems.
type phrase []string

func (p phrase) key() string { return strings.Join(p, " ") }

// frequencies returns how often the phrase appears in each chunk that holds
// it, each appearance weighted by its field's weight.
func (ix index) frequencies(p phrase) map[int32]float64 {
	freq := map[int32]float64{}
	if len(p) == 0 {
		return freq
	}
	rest := make([][]posting, len(p)-1)
	for i, st := range p[1:] {
		rest[i] = ix.postings[st]
		if rest[i] == nil {
			return freq
		}
	}
	for _, e := range ix.postings[p[0]] {
		n := 0
		for _, pos := range e.positions {
			if followedBy(rest, e.chunk, e.field, pos) {
				n++
			}
		}
		if n > 0 {
			freq[e.chunk] += float64(n) * fieldWeights[e.field]
		}
	}
	return freq
}

// followedBy reports whether each of the lists holds a stem at the position
// after the one before, in the same chunk and field.
func followedBy(lists [][]posting, chunk int32, field uint8, pos int32) bool {
	for i, list := range lists {
		j := sort.Search(len(list), func(j int) bool {
			return list[j].chunk > chunk || list[j].chunk == chunk && list[j].field >= field
		})
		if j == len(list) || list[j].chunk != chunk || list[j].field != field {
			return false
		}
		if _, found := slices.BinarySearch(list[j].positions, pos+int32(i)+1); !found {
			return false
		}
	}
	return true
}

// idf is a phrase's inverse document frequency, as FTS5's bm25() computes it:
// a phrase in more than half of the chunks adds almost nothing.
func (ix index) idf(holding int) float64 {
	n := float64(len(ix.lengths))
	idf := math.Log((n - float64(holding) + 0.5) / (float64(holding) + 0.5))
	if idf <= 0 {
		return 1e-6
	}
	return idf
}

// bm25 is a phrase's part of a chunk's score: FTS5's bm25(), which normalizes
// by the chunk's length in all fields together.
func (ix index) bm25(idf, freq float64, chunk int32) float64 {
	norm := 1 - bm25B + bm25B*float64(ix.lengths[chunk])/ix.avgLength
	return idf * freq * (bm25K1 + 1) / (freq + bm25K1*norm)
}
