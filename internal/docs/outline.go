package docs

import (
	"slices"
	"strings"
)

// FolderPages is a folder, and the pages directly in it.
type FolderPages struct {
	ID    string
	Pages []PageName
}

// PageName is a page in a folder: its name, which is the last part of its
// id, and its title. The folder's id and the name make the page's id.
type PageName struct {
	Name, Title string
}

// Folders lists the folders under prefix, each with its pages, by id: every
// folder if prefix is "", or else the folder prefix and the folders under
// it. A folder that holds no page isn't listed, but the folders under it are.
func (l *Library) Folders(prefix string) []FolderPages {
	var out []FolderPages
	for _, p := range l.corpus.Pages {
		folder := folderOf(p.ID)
		if folder == "" || !strings.HasPrefix(folder, prefix) {
			continue
		}
		i := slices.IndexFunc(out, func(f FolderPages) bool { return f.ID == folder })
		if i < 0 {
			out = append(out, FolderPages{ID: folder})
			i = len(out) - 1
		}
		out[i].Pages = append(out[i].Pages, PageName{Name: p.ID[len(folder):], Title: p.Title})
	}
	slices.SortFunc(out, func(a, b FolderPages) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// PageOutline is a page's sections, without their text.
type PageOutline struct {
	ID, Title string
	Sections  []Section
}

// Section is a chunk of a page, as an outline lists it.
type Section struct {
	// Anchor is the chunk's anchor. With the page's id, it makes the
	// section's id.
	Anchor string
	// Headings is the section's heading path below the page's title, empty
	// for "top".
	Headings []string
	// H3s are the headings of the h3s inside the section. They have no ids
	// of their own, so reading the section reads them.
	H3s []string
}

// Outline returns the sections of the page that a Found page or section is
// in. It returns false for a folder, or a Resolution that isn't Found.
func (l *Library) Outline(r Resolution) (PageOutline, bool) {
	if r.Status != Found || r.page < 0 {
		return PageOutline{}, false
	}
	page := l.corpus.Pages[r.page]
	o := PageOutline{ID: page.ID, Title: page.Title}
	for _, c := range page.Chunks {
		s := Section{Anchor: c.Anchor, Headings: c.Headings}
		for _, h := range c.Subheadings {
			if h.Level == 3 {
				s.H3s = append(s.H3s, h.Text)
			}
		}
		o.Sections = append(o.Sections, s)
	}
	return o, true
}
