package docs

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Status is how an id or a name resolved.
type Status string

const (
	// Found: the page, section or folder that the id or name names.
	Found Status = "found"
	// Ambiguous: the id or name names nothing as it's written, or several
	// things, and these candidates may be what was meant.
	Ambiguous Status = "ambiguous"
	// NotFound: the id or name names nothing, and resembles nothing.
	NotFound Status = "not_found"
)

const (
	// maxCandidates is the most candidates an ambiguous id lists.
	maxCandidates = 5
	// A page is a candidate for an id whose last part is within this many
	// edits of the page's, if that part has candidateMinLetters or more.
	candidateMaxEdits   = 2
	candidateMinLetters = 4
)

// Resolution is what an id or a name resolves to.
type Resolution struct {
	Status Status
	// ID is the id of the page, section or folder found, whatever was asked:
	// a name, an old id, or a heading inside a chunk.
	ID string
	// Folder is true when ID is a folder's, which has no text of its own.
	Folder bool
	// Title is the title of the page found, URL the page or the section on
	// its website, if it has one there, and Text the markdown of the page or
	// the section.
	Title, URL, Text string
	// Reason says, for Ambiguous, why nothing is found: what's wrong with the
	// id or name, or how many things share the name. For example, "rank names
	// 2 things."
	Reason string
	// Candidates are, for Ambiguous, what the id or name may mean, best first.
	Candidates []Candidate

	page  int   // in corpus.Pages, or -1
	chunk int32 // in Library.chunks, or -1 for a whole page
}

// Candidate is a page or a section that an ambiguous id or name may mean.
type Candidate struct {
	ID    string
	Title string
	// Kind is the kind of the name it was found by, such as NameFunction, or
	// "" when it was found by its id or its title.
	Kind string
	// About tells it from the other candidates: a field's or a page's
	// description, or else a section's page and headings, such as
	// "AML Dataset › Parameters".
	About string
}

// Resolve resolves an id or a name, in this order, and never guesses:
//
//  1. The exact id of a page, a section or a folder. A folder's id may leave
//     out its final "/", if no page has the id without it. An anchor that
//     isn't a chunk's own, such as a heading inside a chunk, resolves to the
//     chunk that holds it.
//  2. A name, for an argument without a source: a whole name, such as
//     running_total, or else the last part of one, such as models for
//     Dataset.models. A name that several pages or sections share is
//     Ambiguous, and all of them are candidates.
//  3. An alias: a page's old id.
//  4. Candidates: pages whose last part or title is the id's last part, or
//     whose last part is within 2 edits of it, and, for a name, names
//     within 2 edits of it. They're Ambiguous, even if there's only one,
//     because the id named nothing as it was written.
//  5. Otherwise NotFound.
func (l *Library) Resolve(arg string) Resolution {
	arg = strings.TrimSpace(arg)
	if arg == "" {
		return Resolution{Status: NotFound, page: -1, chunk: -1}
	}
	if !strings.Contains(arg, ":") {
		return l.resolveName(arg)
	}
	target, anchor, hasAnchor := strings.Cut(arg, "#")
	target = strings.ToLower(target)
	if !hasAnchor && strings.HasSuffix(target, "/") && l.folders[target] {
		return l.folder(target)
	}
	if p, ok := l.pages[target]; ok {
		return l.resolveIn(p, anchor)
	}
	if !hasAnchor && l.folders[target+"/"] {
		return l.folder(target + "/")
	}
	if p, ok := l.aliases[target]; ok {
		return l.resolveIn(p, anchor)
	}
	source, path, _ := strings.Cut(target, ":")
	candidates := l.pageCandidates(source, path)
	if len(candidates) == 0 {
		return Resolution{Status: NotFound, ID: arg, page: -1, chunk: -1}
	}
	return Resolution{Status: Ambiguous, ID: arg, Reason: fmt.Sprintf("%s isn't a page. %s", target, mayMean), Candidates: candidates, page: -1, chunk: -1}
}

// FolderPage returns the page at a folder's own path, if there is one, such
// as amql:/aql for amql:/aql/: the page a folder's link opens on its website.
func (l *Library) FolderPage(folderID string) (Resolution, bool) {
	p, ok := l.pages[folderID]
	if !ok {
		p, ok = l.pages[strings.TrimSuffix(folderID, "/")]
	}
	if !ok {
		return Resolution{}, false
	}
	return l.found(p, -1), true
}

func (l *Library) folder(id string) Resolution {
	return Resolution{Status: Found, ID: id, Folder: true, page: -1, chunk: -1}
}

// resolveIn resolves an anchor in a page, or the whole page if the anchor is "".
func (l *Library) resolveIn(p int, anchor string) Resolution {
	if anchor == "" {
		return l.found(p, -1)
	}
	page := l.corpus.Pages[p]
	if ch, ok := l.anchors[page.ID+"#"+anchor]; ok {
		return l.found(p, ch)
	}
	// Anchors such as ERR-104 keep their case, which an id typed from memory
	// may not.
	first := l.firstChunks[p]
	chunks := l.chunks[first : int(first)+len(page.Chunks)]
	for i, c := range page.Chunks {
		for _, a := range c.anchors() {
			if strings.EqualFold(a, anchor) {
				return l.found(p, first+int32(i))
			}
		}
	}
	candidates := []Candidate{{ID: page.ID, Title: page.Title, About: l.about(p, -1)}}
	for i, c := range page.Chunks {
		if closeTo(strings.ToLower(anchor), strings.ToLower(c.Anchor)) >= 0 && len(candidates) < maxCandidates {
			candidates = append(candidates, Candidate{ID: chunks[i].id, Title: sectionTitle(page, c), About: l.about(p, first+int32(i))})
		}
	}
	return Resolution{
		Status: Ambiguous, ID: page.ID + "#" + anchor, Reason: fmt.Sprintf("%s has no section #%s. %s", page.ID, anchor, mayMean),
		Candidates: candidates, page: -1, chunk: -1,
	}
}

// anchors are the anchors that resolve to the chunk: its own, the anchors of
// the headings inside it, and those of the chunks joined into it.
func (c Chunk) anchors() []string {
	anchors := []string{c.Anchor}
	for _, h := range c.Subheadings {
		anchors = append(anchors, h.Anchor)
	}
	return append(anchors, c.Joined...)
}

// found is a page, or a chunk of it, found.
func (l *Library) found(p int, ch int32) Resolution {
	page := l.corpus.Pages[p]
	r := Resolution{Status: Found, ID: page.ID, Title: page.Title, URL: page.URL, Text: page.Text, page: p, chunk: ch}
	if ch >= 0 {
		lc := l.chunks[ch]
		c := page.Chunks[lc.chunk]
		r.ID, r.Text, r.URL = lc.id, page.Text[c.Start:c.End], sectionURL(page, c.Anchor)
	}
	r.Text = strings.TrimRight(r.Text, "\n")
	return r
}

// sectionURL is a section on its page's website: the page's URL with the
// section's anchor, if the website has a heading with that anchor, or else
// the page's URL alone. A section in a block only agents read has none.
func sectionURL(page Page, anchor string) string {
	if page.URL == "" {
		return ""
	}
	base, _, _ := strings.Cut(page.URL, "#")
	anchor, _, _ = strings.Cut(anchor, "~")
	if anchor == "top" || !slices.Contains(page.WebAnchors, anchor) {
		return base
	}
	return base + "#" + anchor
}

// mayMean ends the Reason of an id or a name that names nothing.
const mayMean = "It may mean one of these candidates."

// about describes a page, or a chunk of it, for a Candidate's About.
func (l *Library) about(p int, ch int32) string {
	page := l.corpus.Pages[p]
	if ch >= 0 {
		return sectionTitle(page, page.Chunks[l.chunks[ch].chunk])
	}
	return cmp.Or(page.Description, page.Title)
}

// sectionTitle is a section's page and headings: "AML Dataset › Parameters".
func sectionTitle(page Page, c Chunk) string {
	return strings.Join(append([]string{page.Title}, c.Headings...), " › ")
}

// namedCandidate is the page or section that a name defines, as a candidate.
func (l *Library) namedCandidate(n Name) Candidate {
	c := Candidate{ID: n.ID, Title: n.Name, Kind: n.Kind}
	if r := l.Resolve(n.ID); r.Status == Found && r.page >= 0 {
		c.ID, c.About = r.ID, cmp.Or(n.About, l.about(r.page, r.chunk))
	}
	return c
}

// resolveName resolves a whole name, or else the last part of one. One page
// or section is found, and several are ambiguous. An argument that is neither
// gets the pages and names that resemble it.
func (l *Library) resolveName(arg string) Resolution {
	entries := l.names[strings.ToLower(arg)]
	if len(entries) == 0 {
		entries = l.lastParts[strings.ToLower(arg)]
	}
	var named []Candidate
	for _, i := range entries {
		c := l.namedCandidate(l.corpus.Names[i])
		if !slices.ContainsFunc(named, func(have Candidate) bool { return have.ID == c.ID }) {
			named = append(named, c)
		}
	}
	switch {
	case len(named) == 1:
		return l.Resolve(named[0].ID)
	case len(named) > 1:
		return Resolution{Status: Ambiguous, ID: arg, Reason: fmt.Sprintf("%s names %d things.", arg, len(named)), Candidates: named, page: -1, chunk: -1}
	}

	var scored []scoredCandidate
	for _, n := range l.corpus.Names {
		if d := closeTo(strings.ToLower(arg), strings.ToLower(n.Name)); d >= 0 {
			scored = append(scored, scoredCandidate{Candidate: l.namedCandidate(n), edits: d})
		}
	}
	scored = append(scored, l.scorePages("", "/"+arg)...)
	candidates := best(scored)
	if len(candidates) == 0 {
		return Resolution{Status: NotFound, ID: arg, page: -1, chunk: -1}
	}
	return Resolution{
		Status: Ambiguous, ID: arg, Reason: fmt.Sprintf("%s isn't the name of a function, an error code, an AML type or a field. %s", arg, mayMean),
		Candidates: candidates, page: -1, chunk: -1,
	}
}

// scoredCandidate is a candidate, and how well it matches what was asked.
type scoredCandidate struct {
	Candidate
	edits      int  // 0 for the same last part or title
	sameSource bool // in the source that was asked
	shared     int  // the parts of the path asked that its path has too
}

// pageCandidates are the pages that an id that isn't found may mean.
func (l *Library) pageCandidates(source, path string) []Candidate {
	return best(l.scorePages(source, path))
}

// scorePages scores the pages whose last part or title is the path's last
// part, or whose last part is close to it.
func (l *Library) scorePages(source, path string) []scoredCandidate {
	path = strings.TrimSuffix(path, "/")
	last := strings.ToLower(path[strings.LastIndexByte(path, '/')+1:])
	var scored []scoredCandidate
	for i, p := range l.corpus.Pages {
		pageSource, pagePath, _ := strings.Cut(p.ID, ":")
		edits := closeTo(last, pagePath[strings.LastIndexByte(pagePath, '/')+1:])
		if foldedWords(p.Title) == foldedWords(last) {
			edits = 0
		}
		if edits < 0 {
			continue
		}
		pageParts := strings.Split(pagePath, "/")
		shared := 0
		for _, part := range strings.Split(path, "/") {
			if part != "" && slices.Contains(pageParts, part) {
				shared++
			}
		}
		scored = append(scored, scoredCandidate{
			Candidate: Candidate{ID: p.ID, Title: p.Title, About: l.about(i, -1)}, edits: edits, sameSource: pageSource == source, shared: shared,
		})
	}
	return scored
}

// best returns the best candidates, at most maxCandidates of them: the
// fewest edits first, then those in the source asked, then those sharing
// more parts of the path asked. A page found by a name too is the name's
// candidate.
func best(scored []scoredCandidate) []Candidate {
	slices.SortStableFunc(scored, func(a, b scoredCandidate) int {
		return cmp.Or(
			cmp.Compare(a.edits, b.edits),
			-compareBool(a.sameSource, b.sameSource),
			cmp.Compare(b.shared, a.shared),
			cmp.Compare(a.ID, b.ID),
		)
	})
	var out []Candidate
	for _, s := range scored {
		i := slices.IndexFunc(out, func(c Candidate) bool { return c.ID == s.ID })
		switch {
		case i >= 0 && out[i].Kind == "":
			out[i] = s.Candidate
		case i < 0 && len(out) < maxCandidates:
			out = append(out, s.Candidate)
		}
	}
	return out
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// closeTo returns the edits between what was asked and a word, if they're
// the same or within candidateMaxEdits of each other, or -1. Words shorter
// than candidateMinLetters must be the same.
func closeTo(asked, word string) int {
	if asked == word {
		return 0
	}
	n := utf8.RuneCountInString(asked)
	if n < candidateMinLetters {
		return -1
	}
	if d := utf8.RuneCountInString(word) - n; d > candidateMaxEdits || d < -candidateMaxEdits {
		return -1
	}
	if d := editDistance([]rune(asked), []rune(word)); d <= candidateMaxEdits {
		return d
	}
	return -1
}
