//go:build !embed_docs

package docs

import (
	"compress/gzip"
	"context"
	"database/sql"
	"encoding/gob"
	"fmt"
	"io"
	"strings"
)

// This file, chunk.go and markdown.go are for scripts/docs-corpus, which
// builds the asset. Release builds leave them out, and goldmark with them:
// they only read the asset.

// WriteAsset indexes the corpus, and writes it with its index as the asset
// that anfra reads: their gob encoding, gzipped. The same corpus always gives
// the same bytes.
func WriteAsset(w io.Writer, c Corpus) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	index, err := buildIndex(c)
	if err != nil {
		return fmt.Errorf("index the docs: %w", err)
	}
	if err := gob.NewEncoder(zw).Encode(asset{Corpus: c, Index: index}); err != nil {
		return fmt.Errorf("encode the docs: %w", err)
	}
	return zw.Close()
}

// The search index is a SQLite database. sections is an FTS5 table with a row
// per chunk of the corpus, in the corpus's order, from rowid 1. words are the
// docs' words before stemming, and how often each appears, which typo
// correction reads.
const (
	createIndex = `
CREATE VIRTUAL TABLE sections USING fts5(title, headings, about, path, prose, code, tokenize = 'porter unicode61 remove_diacritics 2');
CREATE VIRTUAL TABLE unstemmed USING fts5(text, content = '', tokenize = 'unicode61 remove_diacritics 2');
CREATE VIRTUAL TABLE unstemmed_words USING fts5vocab(unstemmed, 'row');
BEGIN;`
	insertSection   = `INSERT INTO sections(rowid, title, headings, about, path, prose, code) VALUES (?, ?, ?, ?, ?, ?, ?)`
	insertUnstemmed = `INSERT INTO unstemmed(rowid, text) VALUES (?, ?)`
	finishIndex     = `
CREATE TABLE words(word TEXT PRIMARY KEY, count INTEGER NOT NULL) WITHOUT ROWID;
INSERT INTO words SELECT term, cnt FROM unstemmed_words;
DROP TABLE unstemmed_words;
DROP TABLE unstemmed;
INSERT INTO sections(sections) VALUES ('optimize');
COMMIT;
VACUUM;`
)

// buildIndex indexes every chunk of the corpus, and returns the index's
// database. Every chunk of a page carries the page's title, description,
// keywords and path, so that it doesn't lose its page's context.
func buildIndex(c Corpus) ([]byte, error) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	defer db.Close()
	conn, err := db.Conn(ctx) // an in-memory database lives in its one connection
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	if _, err := conn.ExecContext(ctx, createIndex); err != nil {
		return nil, err
	}
	row := 0
	for _, p := range c.Pages {
		_, path, _ := strings.Cut(p.ID, ":")
		about := strings.Join(append([]string{p.Description}, p.Keywords...), "\n")
		for _, ch := range p.Chunks {
			row++
			headings := strings.Join(ch.Headings, "\n")
			prose, code := plainText(p.Text[ch.Start:ch.End], ch.Headings)
			if _, err := conn.ExecContext(ctx, insertSection, row, p.Title, headings, about, path, prose, code); err != nil {
				return nil, err
			}
			all := strings.Join([]string{p.Title, headings, about, path, prose, code}, "\n")
			if _, err := conn.ExecContext(ctx, insertUnstemmed, row, all); err != nil {
				return nil, err
			}
		}
	}
	if _, err := conn.ExecContext(ctx, finishIndex); err != nil {
		return nil, err
	}

	var data []byte
	err = conn.Raw(func(driverConn any) error {
		var err error
		data, err = driverConn.(interface{ Serialize() ([]byte, error) }).Serialize()
		return err
	})
	return data, err
}
