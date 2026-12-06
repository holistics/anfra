package docs

import (
	"unicode"
	"unicode/utf8"

	porterstemmer "github.com/reiver/go-porterstemmer"
	"golang.org/x/text/unicode/norm"
)

// token is a word of a text, as search indexes it: folded to lower case
// without diacritics, at its byte offsets in the text.
type token struct {
	word       string
	start, end int
}

// tokens splits a text into words as SQLite FTS5's unicode61 tokenizer does,
// so that search ranks as it was measured with FTS5:
//
//   - A word is a run of letters, digits and private-use characters. Anything
//     else separates words, "_", "-", "." and "/" included, so running_total
//     is the two words "running" and "total".
//   - A diacritic mark continues a word, but doesn't start one.
//   - Each word is folded to lower case, without its diacritics.
func tokens(text string) []token {
	var out []token
	var word []byte
	start := -1
	for i, r := range text {
		switch {
		case isWordRune(r):
			if start < 0 {
				start = i
			}
			word = utf8.AppendRune(word, fold(r))
		case start >= 0 && isDiacritic(r):
			// Dropped from the word.
		case start >= 0:
			out = append(out, token{word: string(word), start: start, end: i})
			word, start = word[:0], -1
		}
	}
	if start >= 0 {
		out = append(out, token{word: string(word), start: start, end: len(text)})
	}
	return out
}

func isWordRune(r rune) bool {
	if r < utf8.RuneSelf {
		return 'a' <= r && r <= 'z' || 'A' <= r && r <= 'Z' || '0' <= r && r <= '9'
	}
	// SQLite's Unicode table predates the currency signs U+20BA–U+20C0, so
	// FTS5 keeps them in words.
	return unicode.IsLetter(r) || unicode.IsNumber(r) || unicode.Is(unicode.Co, r) || (0x20BA <= r && r <= 0x20C0)
}

func isDiacritic(r rune) bool { return 0x300 <= r && r <= 0x36F }

// fold lowercases a letter and removes its diacritics: É is e.
func fold(r rune) rune {
	r = unicode.ToLower(r)
	if r < utf8.RuneSelf {
		return r
	}
	decomposed := []rune(norm.NFD.String(string(r)))
	for _, m := range decomposed[1:] {
		if !isDiacritic(m) {
			return r
		}
	}
	return decomposed[0]
}

// stem is a word's Porter stem, as FTS5's porter tokenizer gives it: "totals"
// and "total" are both "total". Words under 3 or over 64 bytes are kept whole.
func stem(word string) string {
	if len(word) < 3 || len(word) > 64 {
		return word
	}
	return porterstemmer.StemString(word)
}
