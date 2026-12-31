package templates

import "slices"

// Index is index.json, which anfra template index builds for a templates
// repo, and which every gallery, the CLI and cloud read.
type Index struct {
	Templates map[string]IndexEntry `json:"templates"`
}

// IndexEntry is one template of the index: its releases, and its latest
// release's manifest keys, parts, and what its apps use. An older release is
// described by the index.json at its tag.
type IndexEntry struct {
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	MinAnfraVersion string   `json:"min_anfra_version,omitempty"`
	Category        string   `json:"category"`
	Tags            []string `json:"tags,omitempty"`
	Authors         []Author `json:"authors,omitempty"`
	Apps            []string `json:"apps,omitempty"`
	Network         []string `json:"network,omitempty"`
	// Featured is its rank in featured.json, from 1: 0 when it isn't there.
	Featured int `json:"featured,omitzero"`
	// Latest is the latest release's version.
	Latest string `json:"latest"`
	// UpdatedAt is when the latest release was made, as RFC 3339.
	UpdatedAt string    `json:"updated_at"`
	Releases  []Release `json:"releases"`
	Parts     PartFiles `json:"parts"`
	// Datasets are, per template dataset the apps name, the fields they use
	// from it.
	Datasets map[string][]string `json:"datasets"`
	// Fields are what the apps use, keyed by model.field or a bare
	// dataset-level name.
	Fields map[string]Field `json:"fields"`
	// Models are the models of the template's modeling, which a bare name in
	// an app's AQL can be.
	Models []string `json:"models,omitempty"`
}

// Release is a released version: the hash of its files (Template.FilesHash),
// which is what identifies it, and the tarball that holds them, an asset of
// its tag's GitHub Release. A release's line is written once and never
// changes.
type Release struct {
	Version string `json:"version"`
	Hash    string `json:"hash"`
	Tarball string `json:"tarball"`
}

// describes reports whether e's fields and models are those of rel: an entry
// describes its latest release alone.
func (e IndexEntry) describes(rel Release) bool {
	i := slices.IndexFunc(e.Releases, func(r Release) bool { return r.Version == rel.Version })
	return e.Latest == rel.Version && i >= 0 && e.Releases[i].Hash == rel.Hash
}

// PartFiles are the files of each part a template ships, and whether its
// models are portable: none holds raw SQL, so they can be mapped onto
// another warehouse (phase 2).
type PartFiles struct {
	Apps     []AppFile `json:"apps"`
	Modeling []File    `json:"modeling"`
	Data     []File    `json:"data"`
	Portable bool      `json:"portable"`
}

// File is a file of a template and its size in bytes.
type File struct {
	Path string `json:"path"`
	Size int    `json:"size"`
}

// AppFile is an app of a template, its size in bytes, and the template
// datasets its anfra-datasets meta lists: those it may use. An app of a
// template without modeling lists none, and add lists those the user picks.
type AppFile struct {
	Path     string   `json:"path"`
	Size     int      `json:"size"`
	Datasets []string `json:"datasets"`
	// Unmappable is whether add can't map the app onto a user's names: it's in a
	// template with modeling, and has neither an app declaration nor a template
	// params block, so add rewrites only its anfra-datasets.
	Unmappable bool `json:"unmappable,omitempty"`
}
