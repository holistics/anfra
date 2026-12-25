package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/goccy/go-yaml"

	"github.com/holistics/anfra/shared/jsonkit"
)

// bundleFormats are the bundle formats this build reads.
var bundleFormats = []int{1}

// bundleDir is the folder that holds a bundle, and what the bundle should be.
type bundleDir struct {
	name, source, dir string
}

// bundle is a docs bundle, as a docs repo's `pnpm export-docs` writes it.
type bundle struct {
	meta    bundleMeta
	folders []bundleFolder
	pages   []bundlePage
	report  producerReport
}

// bundleMeta is bundle.json.
type bundleMeta struct {
	Format   int      `json:"format"`
	Source   string   `json:"source"`
	Bundle   string   `json:"bundle"`
	Audience string   `json:"audience"`
	Mounts   []string `json:"mounts"`
	Tag      string   `json:"tag"`
	Commit   string   `json:"commit"`
}

// bundleFolder is an entry of folders.json.
type bundleFolder struct {
	Path        string `json:"path"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// producerReport is the docs-report.json that the export writes: the pages it
// left out, and its warnings.
type producerReport struct {
	Included int `json:"included"`
	Excluded []struct {
		ID     string `json:"id"`
		File   string `json:"file"`
		Reason string `json:"reason"`
	} `json:"excluded"`
	Warnings []string `json:"warnings"`
}

// bundlePage is a page of a bundle: a file in its pages/ folder.
type bundlePage struct {
	// file is the page's file in the bundle, such as pages/aql/cookbook/rank.md.
	file string
	// path is the page's path on its site, such as /aql/cookbook/rank.
	path        string
	frontmatter frontmatter
	// text is the page's markdown, without its frontmatter, and textLine is
	// the line of the file that it starts at.
	text     string
	textLine int
}

type frontmatter struct {
	Title       string   `yaml:"title"`
	Description string   `yaml:"description"`
	Keywords    []string `yaml:"keywords"`
	Aliases     []string `yaml:"aliases"`
	WebURL      string   `yaml:"web_url"`
	WebAnchors  []string `yaml:"web_anchors"`
	// The export leaves out pages that set these, so a page that has them is
	// a broken bundle.
	Visibility string `yaml:"visibility"`
	Draft      bool   `yaml:"draft"`
	// This build doesn't apply versions yet, so it refuses a page that needs them.
	Requires        any `yaml:"requires"`
	SectionRequires any `yaml:"section_requires"`
}

// readBundle reads and checks a bundle. Each problem names the bundle and,
// where there's one, the file. usable is false when the folder holds no
// bundle, or not the bundle it should, so that checking it against the other
// bundles would only give more problems that mislead.
func readBundle(d bundleDir) (b bundle, problems []string, usable bool) {
	problem := func(file, format string, args ...any) {
		problems = append(problems, fmt.Sprintf("%s: %s: %s", d.name, file, fmt.Sprintf(format, args...)))
	}

	metaFile := filepath.Join(d.dir, "bundle.json")
	if _, err := os.Stat(metaFile); errors.Is(err, fs.ErrNotExist) {
		problem("bundle.json", "%s holds no bundle.json. Point %s at the folder that `pnpm export-docs --out <folder>` wrote.", d.dir, bundleDirEnv(d.name))
		return b, problems, false
	}
	if err := readJSON(metaFile, &b.meta); err != nil {
		problem("bundle.json", "%v", err)
		return b, problems, false
	}
	m := b.meta
	if !slices.Contains(bundleFormats, m.Format) {
		problem("bundle.json", "format %d isn't one this build reads (%v). Update anfra, or export the bundle with an older format.", m.Format, bundleFormats)
		return b, problems, false
	}
	switch {
	case m.Bundle != d.name:
		problem("bundle.json", "this is the bundle %q, but %s names the folder of %q.", m.Bundle, bundleDirEnv(d.name), d.name)
		return b, problems, false
	case m.Source != d.source:
		problem("bundle.json", "source is %q, but the pages of %s belong to %q.", m.Source, d.name, d.source)
		return b, problems, false
	case m.Audience != "agent":
		problem("bundle.json", "audience is %q, but anfra reads only bundles for agents (\"agent\").", m.Audience)
		return b, problems, false
	}
	if len(m.Mounts) == 0 {
		problem("bundle.json", "mounts is empty, so the bundle owns no pages.")
	}
	for _, mount := range m.Mounts {
		if !strings.HasPrefix(mount, "/") {
			problem("bundle.json", "the mount %q doesn't start with \"/\".", mount)
		}
	}

	if err := readJSON(filepath.Join(d.dir, "folders.json"), &b.folders); err != nil {
		problem("folders.json", "%v", err)
	}
	if err := readJSON(filepath.Join(d.dir, "docs-report.json"), &b.report); err != nil {
		problem("docs-report.json", "%v", err)
	}

	root, err := os.OpenRoot(d.dir)
	if err != nil {
		problem("pages/", "%v", err)
		return b, problems, true
	}
	defer root.Close()
	fsys := root.FS()
	err = fs.WalkDir(fsys, "pages", func(file string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		if !strings.HasSuffix(file, ".md") {
			problem(file, "pages/ should hold only .md files.")
			return nil
		}
		data, err := fs.ReadFile(fsys, file)
		if err != nil {
			return err
		}
		p, err := parsePage(file, string(data))
		if err != nil {
			problem(file, "%v", err)
			return nil
		}
		for _, msg := range checkPage(p, m.Mounts) {
			problem(file, "%s", msg)
		}
		b.pages = append(b.pages, p)
		return nil
	})
	if err != nil {
		problem("pages/", "%v", err)
	}
	if n := len(b.pages); n != b.report.Included {
		problem("docs-report.json", "it counts %d pages included, but pages/ holds %d. Export the bundle again.", b.report.Included, n)
	}
	return b, problems, true
}

// parsePage reads a page's file: its frontmatter, then its markdown.
func parsePage(file, data string) (bundlePage, error) {
	p := bundlePage{file: file, path: pagePath(file)}
	rest, ok := strings.CutPrefix(data, "---\n")
	if !ok {
		return p, fmt.Errorf("the page has no frontmatter, which should start its first line with ---")
	}
	front, text, ok := strings.Cut(rest, "\n---\n")
	if !ok {
		return p, fmt.Errorf("the page's frontmatter has no closing --- line")
	}
	if err := yaml.Unmarshal([]byte(front), &p.frontmatter); err != nil {
		return p, fmt.Errorf("read the frontmatter: %w", err)
	}
	// The text starts after the opening ---, the frontmatter's lines and the closing ---.
	p.textLine = strings.Count(front, "\n") + 4
	for strings.HasPrefix(text, "\n") {
		text = text[1:]
		p.textLine++
	}
	p.text = trimTrailingSpace(text)
	return p, nil
}

// pagePath is a page's path on its site, from its file: pages/aql/rank.md is
// /aql/rank, and an index.md is its folder's path.
func pagePath(file string) string {
	p := "/" + strings.TrimSuffix(strings.TrimPrefix(file, "pages/"), ".md")
	if p == "/index" {
		return "/"
	}
	return strings.TrimSuffix(p, "/index")
}

func checkPage(p bundlePage, mounts []string) []string {
	var msgs []string
	f := p.frontmatter
	if f.Title == "" {
		msgs = append(msgs, "the frontmatter has no title.")
	}
	if f.Description == "" {
		msgs = append(msgs, "the frontmatter has no description.")
	}
	if f.WebURL == "" {
		msgs = append(msgs, "the frontmatter has no web_url.")
	}
	if f.Draft {
		msgs = append(msgs, "the page is a draft, which the export should have left out.")
	}
	if f.Visibility != "" {
		msgs = append(msgs, fmt.Sprintf("the page has visibility: %s, which the export should have left out.", f.Visibility))
	}
	if f.Requires != nil || f.SectionRequires != nil {
		msgs = append(msgs, "the page sets requires or section_requires, which this build doesn't apply yet.")
	}
	if p.path != strings.ToLower(p.path) {
		msgs = append(msgs, fmt.Sprintf("the page's path %s has capital letters, but ids are lowercase.", p.path))
	}
	if !slices.ContainsFunc(mounts, func(m string) bool { return mountClaims(m, p.path) }) {
		msgs = append(msgs, fmt.Sprintf("the page's path %s isn't under the bundle's mounts (%s).", p.path, strings.Join(mounts, ", ")))
	}
	for _, alias := range f.Aliases {
		if !strings.HasPrefix(alias, "/") {
			msgs = append(msgs, fmt.Sprintf("the alias %q doesn't start with \"/\".", alias))
		}
	}
	return msgs
}

// mountClaims reports whether a bundle's mount claims a path: the mount's own
// path, and every path under it.
func mountClaims(mount, p string) bool {
	m := strings.TrimSuffix(mount, "/")
	return m == "" || p == m || strings.HasPrefix(p, m+"/")
}

// mountsOverlap reports whether two mounts claim a path in common.
func mountsOverlap(a, b string) bool {
	return mountClaims(a, b) || mountClaims(b, a)
}

func trimTrailingSpace(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.Join(lines, "\n")
}

func readJSON(file string, v any) error {
	data, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	if err := jsonkit.Unmarshal(data, v); err != nil {
		return fmt.Errorf("read %s: %w", filepath.Base(file), err)
	}
	return nil
}
