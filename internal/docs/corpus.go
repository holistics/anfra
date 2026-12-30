// Package docs holds the docs that `anfra docs` serves: the pages of the docs
// bundles that the docs repos export, cut into chunks.
//
// scripts/docs-corpus builds a Corpus from the bundles, and writes it with its
// search index as the asset, docs.gob.gz. anfra loads the asset as a Library,
// to search and read. The design is in docs/designs/docs-command.md.
package docs

// Corpus is every page that `anfra docs` serves, from every bundle.
type Corpus struct {
	Versions []Version `json:"versions"`
	Folders  []Folder  `json:"folders"`
	Pages    []Page    `json:"pages"`
	Names    []Name    `json:"names"`
}

// Version is the release of a bundle that the corpus was built from.
type Version struct {
	Bundle string `json:"bundle"`
	Source string `json:"source"`
	// Tag is the bundle's release. A bundle exported from a local checkout has none.
	Tag    string `json:"tag,omitempty"`
	Commit string `json:"commit"`
}

// Folder is a folder of pages, such as amql:/aql/cookbook/.
type Folder struct {
	// ID is the folder's id, which ends with "/".
	ID          string `json:"id"`
	Title       string `json:"title,omitempty"`
	Description string `json:"description,omitempty"`
}

// Page is a docs page, as markdown, and the chunks it's cut into.
type Page struct {
	// ID is the page's id: its source and its path, such as amql:/reference/aql/functions/time/running_total.
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Keywords    []string `json:"keywords,omitempty"`
	// Aliases are the page's old ids, from its site's redirects.
	Aliases []string `json:"aliases,omitempty"`
	// URL is the page on its website.
	URL string `json:"url"`
	// WebAnchors are the anchors of the page's headings on its website. A
	// section links to the website only when its anchor is in this list.
	WebAnchors []string `json:"web_anchors"`
	// Text is the page's markdown, without its frontmatter.
	Text   string  `json:"text"`
	Chunks []Chunk `json:"chunks"`
}

// Chunk is what search ranks and `read` returns: a section of a page, an h3
// of a long section, or a part of either. Its text is Page.Text[Start:End].
type Chunk struct {
	// Anchor is the chunk's anchor in its id: "top", a heading's anchor, or
	// "<anchor>~2" for a later part of a section too long for one chunk.
	Anchor string `json:"anchor"`
	// Headings is the chunk's heading path below the page's title, such as
	// ["Syntax"], or ["Examples", "Basic"] for an h3 cut from its section.
	Headings []string `json:"headings"`
	// Level is the level of the last heading in Headings: 2 for a section, 3
	// for an h3 cut from its section, and 0 for "top".
	Level int `json:"level,omitempty"`
	Start int `json:"start"`
	End   int `json:"end"`
	// Tokens estimates the chunk's size in tokens.
	Tokens int `json:"tokens"`
	// Subheadings are the headings inside the chunk, below its own heading.
	// Their anchors resolve to this chunk.
	Subheadings []Heading `json:"subheadings,omitempty"`
	// Joined are the anchors of chunks too short to stand alone that were
	// joined into this one. They resolve to this chunk.
	Joined []string `json:"joined,omitempty"`
}

// Heading is a markdown heading in a page.
type Heading struct {
	Level int `json:"level"`
	// Text is the heading's text, without its markup or its explicit anchor.
	Text string `json:"text"`
	// Anchor is the heading's explicit anchor, as in "## Syntax [#syntax]",
	// or else the slug of its text, as the docs' websites make it.
	Anchor string `json:"anchor"`
	// Start is the offset of the heading's line in the page's text.
	Start int `json:"start"`
}

// The kinds of thing a Name names.
const (
	NameFunction = "function" // an AQL function, such as running_total
	NameError    = "error"    // an error code, such as ERR-104
	NameType     = "type"     // an AML type, such as Dataset
	NameField    = "field"    // a field of an AML type, with its type: Dataset.models
)

// Name is the name of a function, an error code, an AML type or a field, and
// the page or section that defines it. `read` takes a name instead of an id,
// and a search for exactly a name ranks its section first. Several things may
// share a name.
type Name struct {
	// Name is matched whole, ignoring case.
	Name string `json:"name"`
	// Kind is NameFunction, NameError, NameType or NameField.
	Kind string `json:"kind"`
	// ID is the page or section that defines it, such as
	// amql:/reference/aql/error-reference#ERR-104.
	ID string `json:"id"`
	// About is the field's description, in its type's table, as plain text and
	// cut to about 200 characters. It's empty for the other kinds, and for a
	// field without one: the page or section says what they are.
	About string `json:"about,omitempty"`
}
