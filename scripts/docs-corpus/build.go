package main

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/docs"
)

// problemList is every problem found in the bundles. Any one fails the build.
type problemList []string

func (p problemList) Error() string { return strings.Join(p, "\n") }

// report is docs-report.json: what the corpus holds, and what it leaves out.
type report struct {
	Bundles []reportBundle `json:"bundles"`
	// Pages is every page of every bundle, those the export left out too.
	Pages []reportPage `json:"pages"`
	// Warnings are the corpus build's own warnings.
	Warnings []string `json:"warnings"`
}

type reportBundle struct {
	Bundle   string `json:"bundle"`
	Source   string `json:"source"`
	Tag      string `json:"tag,omitempty"`
	Commit   string `json:"commit"`
	Included int    `json:"included"`
	Excluded int    `json:"excluded"`
	// Warnings are the export's warnings, as it wrote them.
	Warnings []string `json:"warnings"`
}

type reportPage struct {
	ID     string `json:"id"`
	Bundle string `json:"bundle"`
	// File is the page's file in the bundle, or, for a page the export left
	// out, its file in the docs repo.
	File     string `json:"file"`
	Included bool   `json:"included"`
	Chunks   int    `json:"chunks,omitempty"`
	// Reason is why the export left the page out.
	Reason string `json:"reason,omitempty"`
}

// sourcePage is a page of a bundle, with the bundle it's in.
type sourcePage struct {
	bundle string
	bundlePage
}

func (p sourcePage) String() string { return p.bundle + ": " + p.file }

// build reads the bundles, checks them, and cuts their pages into chunks. It
// returns a problemList with every problem it finds.
func build(dirs []bundleDir) (docs.Corpus, report, error) {
	var problems problemList
	unusable := false
	bundles := make([]bundle, len(dirs))
	for i, d := range dirs {
		b, ps, usable := readBundle(d)
		bundles[i] = b
		problems = append(problems, ps...)
		if !usable {
			unusable = true
		}
	}
	if unusable {
		return docs.Corpus{}, report{}, problems
	}
	problem := func(format string, args ...any) { problems = append(problems, fmt.Sprintf(format, args...)) }

	for i := range dirs {
		for j := i + 1; j < len(dirs); j++ {
			if dirs[i].source != dirs[j].source {
				continue
			}
			for _, a := range bundles[i].meta.Mounts {
				for _, b := range bundles[j].meta.Mounts {
					if mountsOverlap(a, b) {
						problem("%s and %s both claim the pages under %s:%s, because their mounts %s and %s overlap.", dirs[i].name, dirs[j].name, dirs[i].source, longer(a, b), a, b)
					}
				}
			}
		}
	}

	var corpus docs.Corpus
	var rep report
	pages := map[string]sourcePage{}
	folders := map[string]string{}
	for i, b := range bundles {
		d := dirs[i]
		corpus.Versions = append(corpus.Versions, docs.Version{Bundle: d.name, Source: d.source, Tag: b.meta.Tag, Commit: b.meta.Commit})
		rep.Bundles = append(rep.Bundles, reportBundle{
			Bundle: d.name, Source: d.source, Tag: b.meta.Tag, Commit: b.meta.Commit,
			Included: len(b.pages), Excluded: len(b.report.Excluded), Warnings: b.report.Warnings,
		})
		for _, f := range b.folders {
			id := folderID(d.source, f.Path)
			if other, ok := folders[id]; ok {
				problem("%s and %s both have the folder %s in folders.json.", other, d.name, id)
				continue
			}
			folders[id] = d.name
			corpus.Folders = append(corpus.Folders, docs.Folder{ID: id, Title: f.Title, Description: f.Description})
		}
		for _, p := range b.pages {
			id := d.source + ":" + p.path
			page := sourcePage{bundle: d.name, bundlePage: p}
			if other, ok := pages[id]; ok {
				problem("%s and %s are both the page %s.", other, page, id)
				continue
			}
			pages[id] = page
		}
	}
	for i, b := range bundles {
		for _, e := range b.report.Excluded {
			if p, ok := pages[e.ID]; ok {
				problem("%s: docs-report.json lists %s as left out, but %s holds it.", dirs[i].name, e.ID, p.file)
			}
			rep.Pages = append(rep.Pages, reportPage{ID: e.ID, Bundle: dirs[i].name, File: e.File, Reason: e.Reason})
		}
	}

	aliases := map[string]string{}
	for _, id := range slices.Sorted(maps.Keys(pages)) {
		p := pages[id]
		source, _, _ := strings.Cut(id, ":")
		for _, alias := range p.frontmatter.Aliases {
			aliasID := source + ":" + alias
			if _, ok := pages[aliasID]; ok {
				problem("%s: the alias %s is the id of a page too. Remove the alias, or the redirect it comes from.", p, alias)
			} else if other, ok := aliases[aliasID]; ok {
				problem("%s: the alias %s is an alias of %s too, so it can't name one page.", p, alias, other)
			} else {
				aliases[aliasID] = id
			}
		}
	}

	anchors := map[string]map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(pages)) {
		p := pages[id]
		anchors[id] = map[string]bool{"top": true}
		for _, h := range docs.Headings(p.text) {
			if anchors[id][h.Anchor] {
				problem("%s:%d: another heading has the anchor %q too. Give one of them an explicit anchor, as in \"## Syntax [#syntax]\".", p, p.line(h.Start), h.Anchor)
			}
			anchors[id][h.Anchor] = true
		}
	}

	for _, id := range slices.Sorted(maps.Keys(pages)) {
		p := pages[id]
		for _, link := range docs.Links(p.text) {
			target, anchor, _ := strings.Cut(link.Target, "#")
			switch {
			case anchors[target] != nil:
				if anchor != "" && !anchors[target][anchor] {
					rep.Warnings = append(rep.Warnings, fmt.Sprintf("%s:%d: links to %s, but %s has no heading with the anchor %q.", p, p.line(link.Start), link.Target, target, anchor))
				}
			case aliases[target] != "":
				problem("%s:%d: links to %s, which is now %s. Link to %s instead.", p, p.line(link.Start), target, aliases[target], aliases[target])
			default:
				problem("%s:%d: links to %s, which isn't a page in the docs.", p, p.line(link.Start), target)
			}
		}
	}
	if len(problems) > 0 {
		return docs.Corpus{}, report{}, problems
	}

	var namesWarning string
	if corpus.Names, namesWarning = names(pages, anchors); namesWarning != "" {
		rep.Warnings = append(rep.Warnings, namesWarning)
	}

	for _, id := range slices.Sorted(maps.Keys(pages)) {
		p := pages[id]
		f := p.frontmatter
		chunks := docs.Chunks(p.text)
		corpus.Pages = append(corpus.Pages, docs.Page{
			ID:          id,
			Title:       f.Title,
			Description: f.Description,
			Keywords:    f.Keywords,
			Aliases:     aliasIDs(id, f.Aliases),
			URL:         f.WebURL,
			WebAnchors:  f.WebAnchors,
			Text:        p.text,
			Chunks:      chunks,
		})
		rep.Pages = append(rep.Pages, reportPage{ID: id, Bundle: p.bundle, File: p.file, Included: true, Chunks: len(chunks)})
	}
	slices.SortFunc(corpus.Folders, func(a, b docs.Folder) int { return cmp.Compare(a.ID, b.ID) })
	slices.SortFunc(rep.Pages, func(a, b reportPage) int { return cmp.Compare(a.ID, b.ID) })
	return corpus, rep, nil
}

// line is the line of the page's file that an offset in its text is on.
func (p bundlePage) line(offset int) int {
	return p.textLine + strings.Count(p.text[:offset], "\n")
}

// folderID is a folder's id, which ends with "/": amql:/aql/cookbook/.
func folderID(source, path string) string {
	return source + ":" + strings.TrimSuffix(path, "/") + "/"
}

func aliasIDs(pageID string, aliases []string) []string {
	source, _, _ := strings.Cut(pageID, ":")
	var ids []string
	for _, a := range aliases {
		ids = append(ids, source+":"+a)
	}
	return ids
}

func longer(a, b string) string {
	if len(a) >= len(b) {
		return a
	}
	return b
}
