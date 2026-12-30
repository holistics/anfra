// Package docs is the commands that look up the anfra, AML and AQL docs built
// into this anfra: outline lists what they contain, search finds sections,
// and read returns their text. They read the docs that internal/docs loads,
// and start no sidecar.
package docs

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
)

// sources are the sources of the docs, which search's sources arg takes.
var sources = []string{"amql", "anfra"}

// Outline lists the folders, the pages in a folder, or the sections of a page.
var Outline = command.Define(command.Def[DocsOutlineInput, DocsOutlineResult]{
	Name:  "docs.outline",
	Short: "List the folders, pages and sections of the anfra, AML and AQL docs built into this anfra",
	Long: "List the folders, pages and sections of the anfra, AML and AQL docs built into this anfra, with their ids. " +
		"It returns no text. Read the text with `anfra docs read <id>`.\n\n" +
		"With no id, it lists every folder and the names of its pages. A page's id is its folder's id and its name. " +
		"With a folder's id, it lists the folders under it. With a page's id, a section's id, or a name such as `running_total`, " +
		"it lists the sections of the page.",
	ReadOnly:   true,
	Idempotent: true,
	Errors:     []apperr.AnyCode{errcode.DocsUnavailable},
	Check:      DocsOutlineInput.check,
	Run: func(_ context.Context, _ command.CommandContext, in DocsOutlineInput) (DocsOutlineResult, error) {
		l, err := load()
		if err != nil {
			return DocsOutlineResult{}, err
		}
		return outline(l, in.IDs), nil
	},
	Valid: func(r DocsOutlineResult) bool { return !slices.ContainsFunc(r.Unresolved, notFound) },
})

// Search finds the sections that best match the queries.
var Search = command.Define(command.Def[DocsSearchInput, DocsSearchResult]{
	Name:  "docs.search",
	Short: "Search the anfra, AML and AQL docs built into this anfra, and return the sections that best match",
	Long: "Search the anfra, AML and AQL docs built into this anfra, and return the sections that best match, with their ids. " +
		"Read a section's text with `anfra docs read <id>`.\n\n" +
		"Pass several queries in one call, each in quotes and the closest first: the name you expect, a paraphrase, and a related term, " +
		"such as `anfra docs search \"running total\" \"cumulative sum\" \"window function\"`. " +
		"A section that one query misses is often found by another.\n\n" +
		"To look up the name of an AQL function, an error code or an AML type, such as `running_total` or `ERR-104`, " +
		"skip the search and run `anfra docs read <name>`.",
	ReadOnly:   true,
	Idempotent: true,
	Errors:     []apperr.AnyCode{errcode.DocsUnavailable},
	Check:      DocsSearchInput.check,
	Run: func(_ context.Context, _ command.CommandContext, in DocsSearchInput) (DocsSearchResult, error) {
		l, err := load()
		if err != nil {
			return DocsSearchResult{}, err
		}
		return search(l, in)
	},
})

// Read returns pages or sections, by id or by name.
var Read = command.Define(command.Def[DocsReadInput, DocsReadResult]{
	Name:  "docs.read",
	Short: "Return docs pages or sections by id, or by a name such as running_total, ERR-104 or Dataset.models, as markdown",
	Long: "Return docs pages or sections by id, or by a name such as `running_total`, `ERR-104` or `Dataset.models`, as markdown. " +
		"A name is the name of an AQL function, an error code, an AML type, or an AML type's field. " +
		"A field's name works without its type too, such as `models`.\n\n" +
		"A name that several things share returns a list of them, with what each one is, to read by id. " +
		"An id that names nothing returns the pages it may mean, and never a guess. " +
		"The result is invalid when an id names nothing and resembles nothing, but it still returns every id that was found.",
	ReadOnly:   true,
	Idempotent: true,
	Errors:     []apperr.AnyCode{errcode.DocsUnavailable},
	Check:      DocsReadInput.check,
	Run: func(_ context.Context, _ command.CommandContext, in DocsReadInput) (DocsReadResult, error) {
		l, err := load()
		if err != nil {
			return DocsReadResult{}, err
		}
		return read(l, in.IDs), nil
	},
	Valid: func(r DocsReadResult) bool { return !slices.ContainsFunc(r.Docs, notFound) },
})

// sourceTitles say what each source's docs are about, for MCPInstructions.
var sourceTitles = map[string]string{"amql": "the AML and AQL docs", "anfra": "the anfra docs"}

// MCPInstructions are the MCP server's instructions to an agent: which tools
// look up the docs, and which docs this anfra holds, at which versions. They
// are empty when this anfra was built without its docs.
func MCPInstructions() string {
	l, err := docs.Load()
	if err != nil {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "The anfra, AML and AQL docs for this anfra's version are built into this server. "+
		"Look things up in them instead of answering from memory or reading the websites, which describe the latest version:\n\n"+
		"- %s finds sections. Pass several phrasings in one call: a name, a paraphrase and a related term.\n"+
		"- %s returns pages or sections as markdown, by id, or by the name of an AQL function, an error code or an AML type, such as running_total, ERR-104 or Dataset.models.\n"+
		"- %s lists the folders, pages and sections. Browse with it when a search finds nothing that fits.\n",
		command.OpName(Search.Name()), command.OpName(Read.Name()), command.OpName(Outline.Name()))
	for i, v := range l.Versions() {
		if i == 0 {
			b.WriteString("\nThe docs' sources:\n\n")
		}
		version := v.Tag
		if version == "" {
			version = v.Commit[:min(len(v.Commit), 7)]
		}
		fmt.Fprintf(&b, "- %s: %s (%s at %s)\n", v.Source, cmp.Or(sourceTitles[v.Source], "docs"), v.Bundle, version)
	}
	return b.String()
}

// load loads the docs, once per process.
func load() (*docs.Library, error) {
	l, err := docs.Load()
	if err != nil {
		return nil, apperr.Encapsulate(err, errcode.DocsUnavailable, err.Error())
	}
	return l, nil
}

// DocsOutlineInput is outline's input: what to list.
type DocsOutlineInput struct {
	IDs []string `json:"ids,omitempty" cli:"positional" maxItems:"10" doc:"folder ids, page ids, section ids, or names such as \"running_total\". A folder's id lists the folders and pages under it. Any other id or name lists the sections of the page that holds it. With none, every folder and its pages."`
}

func (DocsOutlineInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[DocsOutlineInput](s)
}

func (in DocsOutlineInput) check() error { return checkIDs(in.IDs, false) }

// DocsSearchInput is search's input: the queries, and where to search.
type DocsSearchInput struct {
	Queries []string `json:"queries,omitempty" cli:"positional" maxItems:"5" doc:"the queries, 1 to 5. Any word of a query may match. A name with \"_\", \"-\", \".\" or \"/\", such as running_total, matches as a phrase. A phrase in quotes must appear, and a word after \"-\" must not. The results of the queries are merged, and the first query counts double."`
	Sources []string `json:"sources,omitempty" alias:"source" doc:"only search these sources, every source by default. Possible values: \"amql\" (AML and AQL), \"anfra\" (anfra and its Data Apps)."`
	Prefix  string   `json:"prefix,omitempty" doc:"only return sections whose id starts with this, such as a folder's id"`
	Limit   int      `json:"limit,omitempty" minimum:"1" maximum:"20" doc:"the most hits per source, 3 by default"`
}

func (DocsSearchInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	s = command.ArgsSchema[DocsSearchInput](s)
	if p := s.Properties["sources"]; p != nil && p.Items != nil {
		for _, source := range sources {
			p.Items.Enum = append(p.Items.Enum, source)
		}
	}
	return s
}

func (in DocsSearchInput) check() error {
	if len(in.Queries) == 0 {
		return command.InvalidArg("queries", "required", `Give at least one query, such as "running total by month".`)
	}
	for _, q := range in.Queries {
		if !docs.HasWords(q) {
			return command.InvalidArg("queries", "invalid", fmt.Sprintf("The query %q has no words to search for. Give it a word that isn't excluded with -.", q))
		}
	}
	return nil
}

// DocsReadInput is read's input: what to read.
type DocsReadInput struct {
	IDs []string `json:"ids,omitempty" cli:"positional" maxItems:"10" doc:"1 to 10 page ids, section ids with #<anchor>, or names such as \"running_total\", \"ERR-104\" or \"Dataset.models\""`
}

func (DocsReadInput) TransformSchema(_ huma.Registry, s *huma.Schema) *huma.Schema {
	return command.ArgsSchema[DocsReadInput](s)
}

func (in DocsReadInput) check() error { return checkIDs(in.IDs, true) }

func checkIDs(ids []string, required bool) error {
	if required && len(ids) == 0 {
		return command.InvalidArg("ids", "required", "Give at least one id or name to read, such as running_total.")
	}
	if slices.ContainsFunc(ids, func(id string) bool { return strings.TrimSpace(id) == "" }) {
		return command.InvalidArg("ids", "invalid", "An id is blank. Give each id or name as it's written, such as running_total.")
	}
	return nil
}

// DocsOutlineResult is outline's result. Each list is absent when it's empty.
type DocsOutlineResult struct {
	Folders    []DocsFolder `json:"folders,omitempty" doc:"the folders listed, each with its pages"`
	Pages      []DocsPage   `json:"pages,omitempty" doc:"the pages listed, each with its sections"`
	Unresolved []Doc        `json:"unresolved,omitempty" doc:"the ids and names that weren't found, as read returns them"`
}

// DocsFolder is a folder, and the pages directly in it.
type DocsFolder struct {
	ID    string           `json:"id" doc:"the folder's id, which ends with \"/\""`
	Pages []DocsFolderPage `json:"pages"`
}

// DocsFolderPage is a page in a folder.
type DocsFolderPage struct {
	Name  string `json:"name" doc:"the page's name. The folder's id and the name make the page's id."`
	Title string `json:"title"`
}

// DocsPage is a page, and its sections.
type DocsPage struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	Sections []DocsSection `json:"sections"`
}

// DocsSection is a section of a page, without its text.
type DocsSection struct {
	Anchor  string   `json:"anchor" doc:"the section's anchor. The page's id, \"#\" and the anchor make the section's id."`
	Heading string   `json:"heading,omitempty" doc:"the section's heading, after its parent headings below the page's title, joined with \" › \". Absent for \"top\", the text before the first heading."`
	H3      []string `json:"h3,omitempty" doc:"the headings of the h3s inside the section, which reading the section returns"`
}

// DocsSearchResult is search's result.
type DocsSearchResult struct {
	Results []DocsSourceHits `json:"results" doc:"the hits of each source, the source with the best hit first"`
	Hints   []string         `json:"hints,omitempty" doc:"what to try next, when nothing matched"`
}

// DocsSourceHits are the hits of one source, best first.
type DocsSourceHits struct {
	Source string    `json:"source"`
	Hits   []DocsHit `json:"hits"`
}

// DocsHit is a section that matched.
type DocsHit struct {
	ID      string `json:"id" doc:"the section's id, which read takes"`
	Section string `json:"section" doc:"the page's title and the section's heading, joined with \" › \""`
	Snippet string `json:"snippet" doc:"about 200 characters of the section around the words that matched, or the function's syntax when a query is exactly its name"`
}

// DocsReadResult is read's result: an answer for each id asked, in order.
type DocsReadResult struct {
	Docs []Doc `json:"docs"`
}

// The statuses of a Doc.
const (
	statusFound     = string(docs.Found)
	statusAmbiguous = string(docs.Ambiguous)
	statusNotFound  = string(docs.NotFound)
)

// Doc is a page or a section, or an id that wasn't found.
type Doc struct {
	ID     string `json:"id" doc:"the id of the page or section found, whatever was asked. For an id that wasn't found, the id or name as asked."`
	Status string `json:"status" enum:"found,ambiguous,not_found" doc:"\"found\": the page or section is in text. \"ambiguous\": the id names nothing as it's written, or several things, and candidates lists what it may mean. \"not_found\": the id names nothing, and resembles nothing."`
	Title  string `json:"title,omitempty" doc:"the page's title"`
	URL    string `json:"url,omitempty" doc:"the page or section on its website, if it's there"`
	Text   string `json:"text,omitempty" doc:"the page or section, as markdown. Its links to other docs are ids, which read takes."`
	// Candidates are, for an ambiguous id, what it may mean, best first.
	Candidates []DocsCandidate `json:"candidates,omitempty" doc:"what an ambiguous id or name may mean, best first. Read one by its id."`
	Hint       string          `json:"hint,omitempty" doc:"why an id wasn't found, and what to do next"`
}

// DocsCandidate is a page or a section that an ambiguous id or name may mean.
type DocsCandidate struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Kind  string `json:"kind,omitempty" enum:"function,error,type,field" doc:"the kind of the name it was found by, absent when it was found by its id or title"`
	About string `json:"about,omitempty" doc:"what tells it from the others: a field's or a page's description, or else a section's page and headings"`
}

func notFound(d Doc) bool { return d.Status == statusNotFound }

func outline(l *docs.Library, ids []string) DocsOutlineResult {
	var r DocsOutlineResult
	if len(ids) == 0 {
		r.Folders = folders(l.Folders(""))
		return r
	}
	for _, id := range ids {
		res := l.Resolve(id)
		switch {
		case res.Status != docs.Found:
			r.Unresolved = append(r.Unresolved, unresolved(id, res))
		case res.Folder:
			for _, f := range folders(l.Folders(res.ID)) {
				if !slices.ContainsFunc(r.Folders, func(have DocsFolder) bool { return have.ID == f.ID }) {
					r.Folders = append(r.Folders, f)
				}
			}
		default:
			o, _ := l.Outline(res)
			if !slices.ContainsFunc(r.Pages, func(have DocsPage) bool { return have.ID == o.ID }) {
				r.Pages = append(r.Pages, page(o))
			}
		}
	}
	return r
}

func folders(fs []docs.FolderPages) []DocsFolder {
	out := make([]DocsFolder, len(fs))
	for i, f := range fs {
		out[i] = DocsFolder{ID: f.ID}
		for _, p := range f.Pages {
			out[i].Pages = append(out[i].Pages, DocsFolderPage{Name: p.Name, Title: p.Title})
		}
	}
	return out
}

func page(o docs.PageOutline) DocsPage {
	p := DocsPage{ID: o.ID, Title: o.Title}
	for _, s := range o.Sections {
		p.Sections = append(p.Sections, DocsSection{Anchor: s.Anchor, Heading: strings.Join(s.Headings, " › "), H3: s.H3s})
	}
	return p
}

func search(l *docs.Library, in DocsSearchInput) (DocsSearchResult, error) {
	results, err := l.Search(docs.SearchParams{Queries: in.Queries, Sources: in.Sources, Prefix: in.Prefix, Limit: in.Limit})
	if errors.Is(err, docs.ErrNoWords) {
		return DocsSearchResult{}, command.InvalidArg("queries", "invalid", err.Error())
	}
	if err != nil {
		return DocsSearchResult{}, err
	}
	r := DocsSearchResult{Results: []DocsSourceHits{}}
	for _, s := range results {
		sh := DocsSourceHits{Source: s.Source}
		for _, h := range s.Hits {
			sh.Hits = append(sh.Hits, DocsHit{ID: h.ID, Section: strings.Join(append([]string{h.Title}, h.Headings...), " › "), Snippet: h.Snippet})
		}
		r.Results = append(r.Results, sh)
	}
	if len(r.Results) == 0 {
		r.Hints = noMatchHints(apikit.SurfaceCLI)
	}
	return r, nil
}

func read(l *docs.Library, ids []string) DocsReadResult {
	r := DocsReadResult{Docs: []Doc{}}
	for _, id := range ids {
		res := l.Resolve(id)
		if res.Folder {
			if p, ok := l.FolderPage(res.ID); ok {
				res = p
			} else {
				r.Docs = append(r.Docs, Doc{ID: res.ID, Status: statusNotFound,
					Hint: fmt.Sprintf("%s is a folder, which has no text of its own. List its pages with `anfra docs outline %s`.", res.ID, res.ID)})
				continue
			}
		}
		if res.Status != docs.Found {
			r.Docs = append(r.Docs, unresolved(id, res))
			continue
		}
		r.Docs = append(r.Docs, Doc{ID: res.ID, Status: statusFound, Title: res.Title, URL: res.URL, Text: res.Text})
	}
	return r
}

// unresolved is an id or a name that wasn't found.
func unresolved(asked string, res docs.Resolution) Doc {
	d := Doc{ID: strings.TrimSpace(asked), Status: string(res.Status)}
	switch {
	case res.Status == docs.Ambiguous:
		d.Hint = res.Reason
		for _, c := range res.Candidates {
			d.Candidates = append(d.Candidates, DocsCandidate{ID: c.ID, Title: c.Title, Kind: c.Kind, About: c.About})
		}
	case !strings.Contains(asked, ":"):
		d.Hint = fmt.Sprintf("%s isn't the name of a function, an error code, an AML type or a field, and no page resembles it. Search for it with `anfra docs search <words>`.", d.ID)
	default:
		d.Hint = fmt.Sprintf("%s wasn't found. This anfra's docs have no such page. If a skill linked it, the skill may be newer than this anfra, so ask the user to run `anfra update`.", d.ID)
	}
	return d
}
