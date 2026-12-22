package templates

import (
	"bytes"
	"fmt"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/shared/repoformat"
)

// Located is a record set against the repo as it is now.
type Located struct {
	// Record is the record with each file at the path it was found at, and
	// without the apps Deleted lists.
	Record Record
	// Moved are the files found at another path, in order of install and path.
	Moved []Moved
	// Deleted are the apps found nowhere: deleted on purpose, so dropped from
	// the record, its files and its parts.
	Deleted []Missing
	// Gone are the modeling and data files whose models, datasets or data
	// source are gone: renamed or deleted, or a data source pointing out of
	// the repo. Record keeps them, and a map of their install drops them.
	Gone []Missing
	// Absent are the data files whose data source the repo doesn't list, as
	// in a teammate's clone: a pull brings neither the data nor its data
	// source. Record keeps them at their path, and commands leave them alone.
	Absent []Missing
	// Copies are the apps found in more than one file. Record keeps them at
	// their path, and commands use none of the files until the copies'
	// markers tell them apart.
	Copies []Copies
}

// Moved is an install's file found at another path.
type Moved struct {
	Install, From, To string
}

// Missing is an install's file, by its path in the record, found nowhere.
type Missing struct {
	Install, Path string
}

// Copies is an install's app, by its path in the record, found in each of
// Paths, in order.
type Copies struct {
	Install, Path string
	Paths         []string
}

// Locate finds each file of the record in repo, whose Files are its apps'
// HTML and its AML files, and whose DataSources is its data_sources.yml. An
// app is found by its anfra-template meta, or at its path once the meta is
// removed; a modeling file by the models and datasets it declares; a data
// file by its data source's connection.path. Anything else is at its path.
func Locate(r Record, repo Repo) Located {
	marked := map[string][]string{}
	declaredIn := map[string][]string{}
	for _, p := range slices.Sorted(maps.Keys(repo.Files)) {
		switch {
		case strings.HasSuffix(p, ".html"):
			for _, mark := range repoformat.AppTemplate(repo.Files[p]) {
				marked[mark] = append(marked[mark], p)
			}
		case strings.HasSuffix(p, ".aml"):
			for _, name := range declared(repo.Files[p]) {
				declaredIn[name] = append(declaredIn[name], p)
			}
		}
	}
	sources, _ := ParseDataSources(repo.DataSources)

	loc := Located{Record: Record{Installs: map[string]Install{}}}
	for _, name := range slices.Sorted(maps.Keys(r.Installs)) {
		in := r.Installs[name]
		in.Files = map[string]InstalledFile{}
		in.Parts.Apps = slices.Clone(in.Parts.Apps)
		for _, p := range slices.Sorted(maps.Keys(r.Installs[name].Files)) {
			f := r.Installs[name].Files[p]
			at := p
			switch {
			case f.App != "":
				found := marked[Marker(name, f.App)]
				switch {
				case len(found) > 1:
					loc.Copies = append(loc.Copies, Copies{Install: name, Path: p, Paths: found})
				case len(found) == 1:
					at = found[0]
				case repo.Files[p] == nil || len(repoformat.AppTemplate(repo.Files[p])) > 0:
					loc.Deleted = append(loc.Deleted, Missing{Install: name, Path: p})
					in.Parts.Apps = slices.DeleteFunc(in.Parts.Apps, func(a string) bool { return appsDir+a == f.App })
					continue
				}
			case len(f.Objects) > 0:
				if q, ok := declaringAll(declaredIn, f.Objects); ok {
					at = q
				} else {
					loc.Gone = append(loc.Gone, Missing{Install: name, Path: p})
				}
			case f.DataSource != "":
				i := slices.IndexFunc(sources, func(ds DataSource) bool { return ds.Name == f.DataSource })
				switch {
				case i < 0:
					loc.Absent = append(loc.Absent, Missing{Install: name, Path: p})
				case inRepo(dataSourcePath(sources[i])):
					at = path.Clean(dataSourcePath(sources[i]))
				default:
					loc.Gone = append(loc.Gone, Missing{Install: name, Path: p})
				}
			}
			if at != p {
				loc.Moved = append(loc.Moved, Moved{Install: name, From: p, To: at})
			}
			in.Files[at] = f
		}
		loc.Record.Installs[name] = in
	}
	return loc
}

// markApp is app with an anfra-template meta saying mark: first in its
// <head>, with the indent of the line after it, or else on a line of its own
// after the doctype, or first in the file. Unmarked undoes it.
func markApp(app []byte, mark string) []byte {
	meta := []byte(`<meta name="anfra-template" content="` + html.EscapeString(mark) + `">`)
	at, inHead := headContent(app)
	switch {
	case inHead:
		rest := app[at:]
		indent := rest[:len(rest)-len(bytes.TrimLeft(rest, " \t\r\n"))]
		return slices.Concat(app[:at], indent, meta, rest)
	case at > 0:
		return slices.Concat(app[:at], []byte("\n"), meta, app[at:])
	}
	return slices.Concat(meta, []byte("\n"), app)
}

// headContent is where app's <head> content starts, just after its start
// tag, and true. With no <head>, it is the end of the doctype, or 0 without
// one, and false. A <head> in a comment or a script doesn't count.
func headContent(app []byte) (int, bool) {
	z := html.NewTokenizer(bytes.NewReader(app))
	doctype, offset := 0, 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return doctype, false
		}
		offset += len(z.Raw())
		switch tt {
		case html.DoctypeToken:
			doctype = offset
		case html.StartTagToken, html.SelfClosingTagToken:
			if name, _ := z.TagName(); string(name) == "head" {
				return offset, true
			}
		}
	}
}

// Unmarked is app without its anfra-template metas, each with the space
// before it, so an app add marked is as it was before. remove and map unmark
// an app they keep as no longer the install's: with its meta, a new install
// of the same name would take it for a copy of its own app.
func Unmarked(app []byte) []byte {
	var out []byte
	trimNewline := false
	z := html.NewTokenizer(bytes.NewReader(app))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return out
		}
		raw := z.Raw()
		if trimNewline {
			raw = bytes.TrimPrefix(bytes.TrimPrefix(raw, []byte("\r")), []byte("\n"))
			trimNewline = false
		}
		if (tt == html.StartTagToken || tt == html.SelfClosingTagToken) && isTemplateMeta(z.Token()) {
			out = bytes.TrimRight(out, " \t\r\n")
			trimNewline = len(out) == 0
			continue
		}
		out = append(out, raw...)
	}
}

func isTemplateMeta(t html.Token) bool {
	if t.Data != "meta" {
		return false
	}
	i := slices.IndexFunc(t.Attr, func(a html.Attribute) bool { return a.Key == "name" })
	return i >= 0 && strings.EqualFold(strings.TrimSpace(t.Attr[i].Val), "anfra-template")
}

// inRepo reports whether p, slash-separated, is a path inside the repo: not
// empty, absolute or out of it with "..". A data source can point anywhere,
// and a record lists only the repo's files.
func inRepo(p string) bool {
	return p != "" && filepath.IsLocal(filepath.FromSlash(p))
}

// declaringAll is the one file that declares every one of names.
func declaringAll(declaredIn map[string][]string, names []string) (string, bool) {
	files := declaredIn[names[0]]
	if len(files) != 1 {
		return "", false
	}
	for _, n := range names[1:] {
		if !slices.Equal(declaredIn[n], files) {
			return "", false
		}
	}
	return files[0], true
}

// Copied reports whether the install's file at path is an app found in
// several files, which commands leave as it is.
func (l Located) Copied(install, path string) bool {
	return slices.ContainsFunc(l.Copies, func(c Copies) bool { return c.Install == install && c.Path == path })
}

// Placed is cs, a re-map of the install, placed as Changeset.Placed places
// it, leaving out the install's files commands leave alone: its apps copied,
// its data absent, and its files gone. The copies and the absent data stay
// in cs's record, where the install records them, while the re-map still
// has them. The files gone are dropped from it.
func (l Located) Placed(cs Changeset, install string) Changeset {
	in := l.Record.Installs[install]
	kept := map[string]InstalledFile{}
	for _, c := range l.Copies {
		if c.Install == install {
			kept[c.Path] = in.Files[c.Path]
		}
	}
	for _, a := range l.Absent {
		if a.Install == install {
			kept[a.Path] = in.Files[a.Path]
		}
	}
	left := maps.Clone(kept)
	for _, g := range l.Gone {
		if g.Install == install {
			left[g.Path] = in.Files[g.Path]
		}
	}
	remapped := map[string]bool{}
	for p, f := range cs.Install.Files {
		remapped[f.identity(p)] = true
	}
	placed := cs.Placed(in, left)
	for p, f := range kept {
		if remapped[f.identity(p)] {
			placed.Install.Files[p] = f
		}
	}
	return placed
}

// Placed is cs with each file at the path of in's file with the same
// identity: where a re-map's file is in the repo now. A file in has no
// match for keeps its path, and one with the identity of a file of left is
// left out.
func (cs Changeset) Placed(in Install, left map[string]InstalledFile) Changeset {
	at := map[string]string{}
	for p, f := range in.Files {
		at[f.identity(p)] = p
	}
	out := map[string]bool{}
	for p, f := range left {
		out[f.identity(p)] = true
	}
	placed := cs
	placed.Files = map[string][]byte{}
	placed.Install.Files = map[string]InstalledFile{}
	for p, content := range cs.Files {
		f := cs.Install.Files[p]
		if out[f.identity(p)] {
			continue
		}
		q, ok := at[f.identity(p)]
		if !ok {
			q = p
		}
		placed.Files[q] = content
		placed.Install.Files[q] = f
	}
	return placed
}

// identity is what Locate finds f by, f being at path p.
func (f InstalledFile) identity(p string) string {
	switch {
	case f.App != "":
		return "app " + f.App
	case len(f.Objects) > 0:
		return "objects " + strings.Join(f.Objects, ",")
	case f.DataSource != "":
		return "data_source " + f.DataSource
	}
	return "path " + p
}

// Notice is what Locate found about the file at Path that the user should
// hear of: a Warning when it needs them, else what the record now says.
type Notice struct {
	Path    string
	Message string
	Warning bool
}

// Notices are what l found, in order of install and path: each file moved
// and app deleted, which the next add, map or remove records, and each app
// copied and model, dataset or data gone, which need the user.
func (l Located) Notices() []Notice {
	var out []Notice
	for _, m := range l.Moved {
		out = append(out, Notice{Path: m.To, Message: fmt.Sprintf("The install %s's %s is now %s. The next anfra template add, map or remove records its new path in %s.", m.Install, m.From, m.To, RecordFile)})
	}
	for _, d := range l.Deleted {
		out = append(out, Notice{Path: d.Path, Message: fmt.Sprintf("The install %s's app %s is deleted. The next anfra template add, map or remove drops it from %s.", d.Install, d.Path, RecordFile)})
	}
	for _, c := range l.Copies {
		out = append(out, Notice{Path: c.Path, Warning: true, Message: fmt.Sprintf("%s are each the install %s's %s, so anfra template uses neither. Remove or change the anfra-template meta of all but one.", strings.Join(c.Paths, " and "), c.Install, c.Path)})
	}
	for _, g := range l.Gone {
		out = append(out, Notice{Path: g.Path, Warning: true, Message: fmt.Sprintf("The install %s's %s is found nowhere: the models, datasets or data source it holds were renamed or deleted. The next anfra template map of %s drops it from %s.", g.Install, g.Path, g.Install, RecordFile)})
	}
	return out
}
