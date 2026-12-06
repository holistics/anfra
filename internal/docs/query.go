package docs

import (
	"cmp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// query is a search query, parsed into phrases.
type query struct {
	// optional are the phrases of which any may match. A name with
	// separators, such as running_total, is one phrase.
	optional []phrase
	// required are the quoted phrases, which must all appear.
	required []phrase
	// excluded are the phrases after "-", which must not appear.
	excluded []phrase
	// words are the query's words, as typed and folded, for the title and h3
	// boosts.
	words string
}

// stopWords are left out of a query, unless the query has no other words.
// where, in, is, and, or and not are AQL functions, so a query of them alone
// keeps them.
var stopWords = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`a an and are as at be by can do does for from how i if in into is it its
		not of on or so that the their then there these this to was what when where which with you your`) {
		stopWords[w] = true
	}
}

// Typo correction replaces a word of this many letters or more that isn't in
// the docs. A word of maxOneEditLetters or fewer may differ by 1 edit from
// its replacements, and a longer one by 2.
const (
	typoMinLetters      = 4
	maxOneEditLetters   = 7
	maxTypoReplacements = 3
)

// parseQuery parses a query: words, "…" for a phrase that must appear, and
// -word for a word that mustn't. A word that isn't in the docs, outside
// quotes, is replaced by the docs' words nearest to it.
func (ix index) parseQuery(text string) query {
	q := query{words: foldedWords(text)}
	var stops []phrase
	for _, item := range queryItems(text) {
		toks := tokens(item.text)
		if len(toks) == 0 {
			continue
		}
		words := make([][]string, len(toks))
		for i, t := range toks {
			words[i] = []string{t.word}
			if !item.quoted && !item.excluded {
				if alts := ix.corrections(t.word); alts != nil {
					words[i] = alts
				}
			}
		}
		phrases := stemmedPhrases(words)
		switch {
		case item.excluded:
			q.excluded = append(q.excluded, phrases...)
		case item.quoted:
			q.required = append(q.required, phrases...)
		case len(toks) == 1 && stopWords[toks[0].word]:
			stops = append(stops, phrases...)
		default:
			q.optional = append(q.optional, phrases...)
		}
	}
	if len(q.optional) == 0 && len(q.required) == 0 {
		q.optional = stops
	}
	q.optional = uniquePhrases(q.optional)
	return q
}

// HasWords reports whether a query has a word to search for: one that isn't
// excluded with "-". Search refuses a query that has none with ErrNoWords.
func HasWords(text string) bool {
	for _, item := range queryItems(text) {
		if !item.excluded && len(tokens(item.text)) > 0 {
			return true
		}
	}
	return false
}

// queryItem is a whitespace-separated item of a query, or a quoted phrase.
type queryItem struct {
	text     string
	quoted   bool
	excluded bool
}

func queryItems(text string) []queryItem {
	var items []queryItem
	for text != "" {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		if text == "" {
			break
		}
		if rest, ok := strings.CutPrefix(text, `"`); ok {
			phrase, after, _ := strings.Cut(rest, `"`)
			items = append(items, queryItem{text: phrase, quoted: true})
			text = after
			continue
		}
		end := strings.IndexFunc(text, unicode.IsSpace)
		if end < 0 {
			end = len(text)
		}
		word, excluded := text[:end], false
		if len(word) > 1 && word[0] == '-' {
			word, excluded = word[1:], true
		}
		items = append(items, queryItem{text: word, excluded: excluded})
		text = text[end:]
	}
	return items
}

// stemmedPhrases returns the phrases a query item stands for: its words, or,
// where a word was corrected, each of its replacements in turn, up to
// maxTypoReplacements phrases.
func stemmedPhrases(words [][]string) []phrase {
	phrases := []phrase{{}}
	for _, alts := range words {
		var next []phrase
		for _, p := range phrases {
			for _, w := range alts {
				if len(next) < maxTypoReplacements || len(alts) == 1 {
					next = append(next, append(slices.Clone(p), stem(w)))
				}
			}
		}
		phrases = next
	}
	return phrases
}

func uniquePhrases(phrases []phrase) []phrase {
	seen := map[string]bool{}
	var out []phrase
	for _, p := range phrases {
		if !seen[p.key()] {
			seen[p.key()] = true
			out = append(out, p)
		}
	}
	return out
}

// corrections returns the words that replace a word that isn't in the docs:
// up to 3 words within 1 edit, or 2 for a word of 8 letters or more, the most
// frequent first. It returns nil for a word that needs none, or has none.
func (ix index) corrections(word string) []string {
	letters := utf8.RuneCountInString(word)
	if letters < typoMinLetters || ix.words[word] > 0 || !strings.ContainsFunc(word, unicode.IsLetter) {
		return nil
	}
	maxEdits := 1
	if letters > maxOneEditLetters {
		maxEdits = 2
	}
	type candidate struct {
		word  string
		count int32
	}
	var found []candidate
	w := []rune(word)
	for other, count := range ix.words {
		if d := utf8.RuneCountInString(other) - letters; d > maxEdits || d < -maxEdits {
			continue
		}
		if editDistance(w, []rune(other)) <= maxEdits {
			found = append(found, candidate{other, count})
		}
	}
	slices.SortFunc(found, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(b.count, a.count), cmp.Compare(a.word, b.word))
	})
	var out []string
	for _, c := range found[:min(len(found), maxTypoReplacements)] {
		out = append(out, c.word)
	}
	return out
}

// editDistance is the optimal string alignment distance: the letters added,
// removed or changed, or pairs of letters swapped, to turn a into b. Counting
// a swap as one edit lets rnak find rank.
func editDistance(a, b []rune) int {
	prev2 := make([]int, len(b)+1)
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				cur[j] = min(cur[j], prev2[j-2]+1)
			}
		}
		prev2, prev, cur = prev, cur, prev2
	}
	return prev[len(b)]
}

// foldedWords is a text's words, folded and joined with spaces, to compare a
// query with a title or a heading whatever their case and punctuation.
func foldedWords(text string) string {
	toks := tokens(text)
	words := make([]string, len(toks))
	for i, t := range toks {
		words[i] = t.word
	}
	return strings.Join(words, " ")
}
