package docs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/filelock"
	"github.com/holistics/anfra/internal/robustio"
)

// ExtractedFile is the file in an extracted version's folder that tells an
// agent which anfra the docs are from, and how to use them. Some agents read a
// folder's AGENTS.md by themselves. Its anfra_version also marks the folder as
// anfra's own, to replace or remove.
const ExtractedFile = "AGENTS.md"

// What Extract keeps in the folder besides the docs: its lock, and the folder
// it works in, which is gone when it ends.
const (
	extractLock = ".anfra-extract.lock"
	extractWork = ".anfra-extract"
)

var (
	// ErrNotExtracted is Extract's error when the version's folder holds files
	// that it didn't write, and so doesn't replace.
	ErrNotExtracted = errors.New("the version's folder holds files that anfra didn't extract")
	// ErrVersionFolder is Extract's error when it's given a version's own
	// folder instead of the one above it.
	ErrVersionFolder = errors.New("the folder is one version's docs")
	// ErrWorkingDir is Extract's error when the process runs in a folder that it
	// would replace or remove, which would leave the caller's shell in a deleted
	// folder.
	ErrWorkingDir = errors.New("the working directory is in the extracted docs")
)

// Extracted is what Extract did.
type Extracted struct {
	// Folder is the folder of this version's docs, under the one it was given.
	Folder string
	Pages  int
	// Removed are the other anfra versions whose docs it removed.
	Removed []string
}

// extractedPage is a page's frontmatter in its file.
type extractedPage struct {
	ID          string `yaml:"id"`
	Title       string `yaml:"title,omitempty"`
	Description string `yaml:"description,omitempty"`
	URL         string `yaml:"url,omitempty"`
}

// extractedMark is ExtractedFile's frontmatter.
type extractedMark struct {
	AnfraVersion string `yaml:"anfra_version"`
}

// Extract writes every page to dir/<version> as a markdown file, for tools that
// search files, and removes the other versions' docs that it wrote to dir.
//
// The version is in the path so that every line a search finds shows it, and so
// that a path from an older version fails instead of opening another version's
// page. The older versions go so that a search of dir finds one version's docs.
//
// It replaces the version's folder even when it's already there, so nobody has
// to check first whether it's whole, or edited. It never replaces or removes a
// folder that it didn't write.
func (l *Library) Extract(ctx context.Context, dir, version string) (Extracted, error) {
	if extractedVersion(dir) != "" {
		return Extracted{}, ErrVersionFolder
	}
	if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: an ordinary folder, of public docs
		return Extracted{}, err
	}
	// One at a time, for agents that share a repo.
	lock, err := os.OpenFile(filepath.Join(dir, extractLock), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the folder the user named
	if err != nil {
		return Extracted{}, err
	}
	defer lock.Close()
	// A file system without locks isn't a reason to refuse: two at once are rare,
	// and running it again repairs what they leave.
	if filelock.Lock(ctx, lock) == nil {
		defer filelock.Unlock(lock)
	} else if ctx.Err() != nil {
		return Extracted{}, ctx.Err()
	}

	done := Extracted{Folder: filepath.Join(dir, version), Pages: len(l.corpus.Pages)}
	var replaced []string // the versions' folders that make way for the new one
	switch entries, err := os.ReadDir(done.Folder); {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return Extracted{}, err
	case len(entries) > 0 && extractedVersion(done.Folder) == "":
		return Extracted{}, ErrNotExtracted
	default:
		replaced = append(replaced, version)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return Extracted{}, err
	}
	for _, e := range entries {
		// A folder under another name is a copy that someone keeps.
		if e.IsDir() && e.Name() != version && extractedVersion(filepath.Join(dir, e.Name())) == e.Name() {
			done.Removed = append(done.Removed, e.Name())
		}
	}
	replaced = append(replaced, done.Removed...)
	for _, name := range replaced {
		if holdsWorkingDir(filepath.Join(dir, name)) {
			return Extracted{}, ErrWorkingDir
		}
	}

	// Folders are renamed into and out of place whole, so none is ever there
	// half written, or half removed and without its mark.
	work := filepath.Join(dir, extractWork)
	if err := os.RemoveAll(work); err != nil { // of a run that was killed
		return Extracted{}, err
	}
	defer os.RemoveAll(work)
	next := filepath.Join(work, "new")
	if err := l.writePages(next, version); err != nil {
		return Extracted{}, err
	}
	old := filepath.Join(work, "old")
	if err := os.Mkdir(old, 0o755); err != nil { //nolint:gosec // G301: an ordinary folder, of public docs
		return Extracted{}, err
	}
	for _, name := range replaced {
		if err := robustio.Rename(filepath.Join(dir, name), filepath.Join(old, name)); err != nil {
			return Extracted{}, err
		}
	}
	return done, robustio.Rename(next, done.Folder)
}

// writePages writes the folder that Extract puts in place.
func (l *Library) writePages(dir, version string) error {
	about, err := withFrontmatter(extractedMark{version}, fmt.Sprintf(extractedAbout, version))
	if err != nil {
		return err
	}
	// No .gitignore of "*" here, as .anfra/publish/ has: search tools follow it
	// too, such as ripgrep and Claude Code's grep, and would find nothing. They
	// do search the folder when the repo's .gitignore names it, which anfra init
	// sees to.
	files := map[string][]byte{ExtractedFile: about}
	for _, p := range l.corpus.Pages {
		name := pageFile(p.ID)
		if _, taken := files[name]; taken {
			return fmt.Errorf("two docs pages have the file %s", name)
		}
		if files[name], err = withFrontmatter(extractedPage{ID: p.ID, Title: p.Title, Description: p.Description, URL: p.URL}, p.Text); err != nil {
			return err
		}
	}
	for name, data := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil { //nolint:gosec // G301: an ordinary folder, of public docs
			return err
		}
		if err := os.WriteFile(path, data, 0o644); err != nil { //nolint:gosec // G306: public docs
			return err
		}
	}
	return nil
}

// extractedAbout is ExtractedFile's text, given the version.
const extractedAbout = `# The anfra, AML and AQL docs of anfra %[1]s

These files are the docs built into anfra %[1]s, one file per page. They may be wrong for any other version.

- **Extract the docs again before you search them in a new session, and after anfra is updated.** Run
  ` + "`anfra docs extract`" + ` on the folder above this one, such as ` + "`anfra docs extract .anfra/docs`" + `. It writes the docs of
  the anfra you run now, and removes this folder if that's another version.
- **Keep your own files somewhere else.** Extracting again replaces this whole folder.
- **A page's file is its id as a path.** ` + "`amql:/aql/cookbook/rank`" + ` is ` + "`amql/aql/cookbook/rank.md`" + `, and ` + "`amql:/`" + ` is
  ` + "`amql/index.md`" + `. Links between pages are ids too, and what follows a ` + "`#`" + ` in one is a heading in the page.
`

// pageFile is a page's file in an extracted folder, slash-separated: its id as
// a path, or index.md for a source's root page.
func pageFile(id string) string {
	source, path, _ := strings.Cut(id, ":")
	path = strings.Trim(path, "/")
	if path == "" {
		path = "index"
	}
	return source + "/" + path + ".md"
}

func withFrontmatter(fm any, text string) ([]byte, error) {
	head, err := yaml.Marshal(fm)
	if err != nil {
		return nil, err
	}
	return fmt.Appendf(nil, "---\n%s---\n\n%s\n", head, strings.TrimRight(text, "\n")), nil
}

// extractedVersion is the anfra version whose docs Extract wrote to dir, or ""
// for a folder that it didn't write.
func extractedVersion(dir string) string {
	about, err := os.ReadFile(filepath.Join(dir, ExtractedFile)) //nolint:gosec // G304: the folder the user named
	if err != nil {
		return ""
	}
	head, _, ok := bytes.Cut(bytes.TrimPrefix(about, []byte("---\n")), []byte("\n---\n"))
	var mark extractedMark
	if !ok || yaml.Unmarshal(head, &mark) != nil {
		return ""
	}
	return mark.AnfraVersion
}

// holdsWorkingDir reports whether the process runs in dir, or in a folder
// under it.
func holdsWorkingDir(dir string) bool {
	wd, err := os.Getwd()
	if err != nil {
		return false
	}
	folder, err := os.Stat(dir)
	if err != nil {
		return false
	}
	for {
		if fi, err := os.Stat(wd); err == nil && os.SameFile(fi, folder) {
			return true
		}
		parent := filepath.Dir(wd)
		if parent == wd {
			return false
		}
		wd = parent
	}
}
