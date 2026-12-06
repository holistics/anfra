package docs

import (
	"bytes"
	"compress/gzip"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
)

// asset is what docs.gob.gz holds: the corpus, and its search index.
type asset struct {
	Corpus Corpus
	Index  storedIndex
}

// WriteAsset indexes the corpus, and writes it with its index as the asset
// that anfra reads: their gob encoding, gzipped. The same corpus always gives
// the same bytes.
func WriteAsset(w io.Writer, c Corpus) error {
	zw, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return err
	}
	if err := gob.NewEncoder(zw).Encode(asset{Corpus: c, Index: newStoredIndex(c)}); err != nil {
		return fmt.Errorf("encode the docs: %w", err)
	}
	return zw.Close()
}

// ReadAsset reads an asset that WriteAsset wrote.
func ReadAsset(r io.Reader) (*Library, error) {
	zr, err := gzip.NewReader(r)
	if err != nil {
		return nil, fmt.Errorf("decompress the docs: %w", err)
	}
	var a asset
	if err := gob.NewDecoder(zr).Decode(&a); err != nil {
		return nil, fmt.Errorf("decode the docs: %w", err)
	}
	return newLibrary(a), nil
}

// ErrUnavailable is Load's error when this anfra was built without its docs.
var ErrUnavailable = errors.New("this anfra was built without its docs")

// Load returns the docs that this anfra serves. It reads them once, and every
// later call returns the same Library, which any number of goroutines may
// search at once.
func Load() (*Library, error) { return loadOnce() }

var loadOnce = sync.OnceValues(func() (*Library, error) {
	data, err := assetBytes()
	if err != nil {
		return nil, err
	}
	return ReadAsset(bytes.NewReader(data))
})

// Library is the docs that anfra serves, loaded to search and read. It's
// never changed once loaded.
type Library struct {
	corpus Corpus
	index  index
	// chunks are every chunk of the corpus, in the order the index numbers them.
	chunks []libraryChunk
	// titles are each page's title, as foldedWords gives it, for the title boost.
	titles []string

	// pages are each page's index in corpus.Pages, by id.
	pages map[string]int
	// aliases are the page each old id names, by the old id.
	aliases map[string]int
	// folders are every folder's id: those in the corpus, and the folder of
	// every page.
	folders map[string]bool
	// firstChunks are each page's first chunk, by the page's index.
	firstChunks []int32
	// anchors are the chunk that each anchor of a page resolves to, by
	// "<page id>#<anchor>": the chunks' own anchors, the anchors of the
	// headings inside them, and the anchors of chunks joined into them.
	anchors map[string]int32
	// names are the entries of corpus.Names, by their name in lowercase.
	names map[string][]int
}

// libraryChunk is a chunk, with what search needs to know about it.
type libraryChunk struct {
	page  int // in corpus.Pages
	chunk int // in its page's Chunks
	id    string
	// h3s are the chunk's own heading, if it's an h3, and the h3s inside it,
	// as foldedWords gives them, for the h3 boost.
	h3s []string
}

func newLibrary(a asset) *Library {
	l := &Library{
		corpus: a.Corpus, index: a.Index.load(),
		pages: map[string]int{}, aliases: map[string]int{}, folders: map[string]bool{},
		anchors: map[string]int32{}, names: map[string][]int{},
	}
	for i, p := range l.corpus.Pages {
		l.titles = append(l.titles, foldedWords(p.Title))
		l.pages[p.ID] = i
		for _, alias := range p.Aliases {
			l.aliases[alias] = i
		}
		l.folders[folderOf(p.ID)] = true
		l.firstChunks = append(l.firstChunks, int32(len(l.chunks)))
		for j, c := range p.Chunks {
			lc := libraryChunk{page: i, chunk: j, id: p.ID + "#" + c.Anchor}
			if c.Level == 3 {
				lc.h3s = append(lc.h3s, foldedWords(c.Headings[len(c.Headings)-1]))
			}
			for _, h := range c.Subheadings {
				if h.Level == 3 {
					lc.h3s = append(lc.h3s, foldedWords(h.Text))
				}
			}
			l.chunks = append(l.chunks, lc)
		}
	}
	delete(l.folders, "") // the folder of a site's root page
	for _, f := range l.corpus.Folders {
		l.folders[f.ID] = true
	}
	// A chunk's own anchor wins over a heading inside another chunk with the
	// same anchor, which the corpus build refuses anyway.
	for ch, lc := range l.chunks {
		l.anchors[lc.id] = int32(ch)
	}
	for ch, lc := range l.chunks {
		page := l.corpus.Pages[lc.page]
		for _, anchor := range page.Chunks[lc.chunk].anchors()[1:] {
			if _, ok := l.anchors[page.ID+"#"+anchor]; !ok {
				l.anchors[page.ID+"#"+anchor] = int32(ch)
			}
		}
	}
	for i, n := range l.corpus.Names {
		key := strings.ToLower(n.Name)
		l.names[key] = append(l.names[key], i)
	}
	return l
}

// Versions are the releases of the bundles that the docs were built from.
func (l *Library) Versions() []Version { return slices.Clone(l.corpus.Versions) }

// folderOf is the id of the folder that holds a page: amql:/aql/cookbook/
// for amql:/aql/cookbook/rank. A site's root page, such as amql:/, has none.
func folderOf(pageID string) string {
	source, path, _ := strings.Cut(pageID, ":")
	i := strings.LastIndexByte(path, '/')
	if path == "/" || i < 0 {
		return ""
	}
	return source + ":" + path[:i+1]
}
