package docs

import (
	"bytes"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
	_ "modernc.org/sqlite" // the "sqlite" driver, with FTS5
	"modernc.org/sqlite/vfs"
)

// index is the search index that buildIndex built, open to read. Any number of
// goroutines may use it.
type index struct{ db *sql.DB }

// openIndex opens the database that buildIndex returned. SQLite reads it from
// memory, as a read-only file, so that every connection opens the same one.
func openIndex(data []byte) (index, error) {
	vfsName, _, err := vfs.New(indexFile(data))
	if err != nil {
		return index{}, err
	}
	db, err := sql.Open("sqlite", "file:docs.db?mode=ro&immutable=1&vfs="+vfsName)
	if err != nil {
		return index{}, err
	}
	// Each connection has a page cache of its own, so there are as many as can
	// run at once, and they are kept, for the next search to find it warm.
	db.SetMaxOpenConns(runtime.GOMAXPROCS(0))
	db.SetMaxIdleConns(runtime.GOMAXPROCS(0))
	return index{db}, nil
}

// indexFile is a file system with one file, the index, whatever name it's opened by.
type indexFile []byte

func (f indexFile) Open(string) (fs.File, error) { return openIndexFile{bytes.NewReader(f)}, nil }

type openIndexFile struct{ *bytes.Reader }

func (f openIndexFile) Stat() (fs.FileInfo, error) { return f, nil }
func (openIndexFile) Close() error                 { return nil }
func (openIndexFile) Name() string                 { return "docs.db" }
func (openIndexFile) Mode() fs.FileMode            { return 0o444 }
func (openIndexFile) ModTime() time.Time           { return time.Time{} }
func (openIndexFile) IsDir() bool                  { return false }
func (openIndexFile) Sys() any                     { return nil }

// words splits a text into its words, in lower case and without diacritics,
// as the index's tokenizer does. Anything but a letter or a digit separates
// words, so running_total is the two words "running" and "total".
func words(text string) []string {
	folded := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(text))
	return strings.FieldsFunc(folded, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

// anyOf is the FTS5 query for the sections that hold any of the phrases, and
// allOf for those that hold all of them. A phrase is words joined with
// spaces, so it has no quote to escape, and quoted, none of it is FTS5's
// query syntax.
func anyOf(phrases []string) string { return `"` + strings.Join(phrases, `" OR "`) + `"` }
func allOf(phrases []string) string { return `"` + strings.Join(phrases, `" AND "`) + `"` }

// The weights are how much a match counts in the title, the headings, about
// (the description and keywords), the path, the prose and the code.
const (
	scoreSections         = `SELECT rowid - 1, -bm25(sections, 4, 3, 3, 1.5, 1, 1) FROM sections WHERE sections MATCH ?`
	scoreSectionsThatHold = scoreSections + ` AND rowid IN (SELECT rowid FROM sections WHERE sections MATCH ?)`
)

// scores returns the BM25 score of each chunk that the query matches: a chunk
// that holds every required phrase and none excluded, and, if the query has
// no required phrase, any of its optional ones.
func (ix index) scores(q query) (map[int32]float64, error) {
	match := anyOf(uniquePhrases(slices.Concat(q.required, q.optional)))
	if len(q.excluded) > 0 {
		match = "(" + match + ") NOT (" + anyOf(q.excluded) + ")"
	}
	stmt, args := scoreSections, []any{match}
	if len(q.required) > 0 {
		stmt, args = scoreSectionsThatHold, append(args, allOf(q.required))
	}
	rows, err := ix.db.Query(stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("search the docs: %w", err)
	}
	defer rows.Close()
	scores := map[int32]float64{}
	for rows.Next() {
		var ch int32
		var score float64
		if err := rows.Scan(&ch, &score); err != nil {
			return nil, fmt.Errorf("search the docs: %w", err)
		}
		scores[ch] = score
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("search the docs: %w", err)
	}
	return scores, nil
}

// matchMark starts each match in the snippets that SQLite returns, to tell
// whether a snippet holds one.
const matchMark = "\x01"

const selectSnippets = `SELECT snippet(sections, 4, char(1), '', ' … ', 34), snippet(sections, 5, char(1), '', ' … ', 34)
	FROM sections WHERE sections MATCH ? AND rowid = ? + 1`

// snippet returns about 200 characters of a chunk around the phrases: from
// its prose, or from its code when only the code holds one. It returns "" for
// a chunk that holds none of the phrases.
func (ix index) snippet(ch int32, phrases []string) (string, error) {
	var prose, code string
	err := ix.db.QueryRow(selectSnippets, anyOf(phrases), ch).Scan(&prose, &code)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read a snippet of the docs: %w", err)
	}
	s := prose
	if s == "" || !strings.Contains(prose, matchMark) && strings.Contains(code, matchMark) {
		s = code
	}
	return strings.Join(strings.Fields(strings.ReplaceAll(s, matchMark, "")), " "), nil
}

// text returns a chunk's prose and its code, as plainText gives them.
func (ix index) text(ch int32) (prose, code string, err error) {
	err = ix.db.QueryRow(`SELECT prose, code FROM sections WHERE rowid = ? + 1`, ch).Scan(&prose, &code)
	if err != nil {
		return "", "", fmt.Errorf("read a section of the docs: %w", err)
	}
	return prose, code, nil
}

// hasWord reports whether the docs have a word, as it's written.
func (ix index) hasWord(word string) (bool, error) {
	var has bool
	if err := ix.db.QueryRow(`SELECT EXISTS (SELECT 1 FROM words WHERE word = ?)`, word).Scan(&has); err != nil {
		return false, fmt.Errorf("look up a word of the docs: %w", err)
	}
	return has, nil
}

// wordCounts returns how often each of the docs' words of shortest to longest
// letters appears.
func (ix index) wordCounts(shortest, longest int) (map[string]int32, error) {
	rows, err := ix.db.Query(`SELECT word, count FROM words WHERE length(word) BETWEEN ? AND ?`, shortest, longest)
	if err != nil {
		return nil, fmt.Errorf("read the words of the docs: %w", err)
	}
	defer rows.Close()
	counts := map[string]int32{}
	for rows.Next() {
		var word string
		var count int32
		if err := rows.Scan(&word, &count); err != nil {
			return nil, fmt.Errorf("read the words of the docs: %w", err)
		}
		counts[word] = count
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the words of the docs: %w", err)
	}
	return counts, nil
}
