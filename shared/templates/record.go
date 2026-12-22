// Package templates installs app templates into a repo, and keeps the
// install record, .anfra/templates.yml, which says where each install came
// from, which parts it took, how it was mapped, and which files it wrote.
// Plan recommends a mapping, Apply maps a template's parts onto the repo with
// one, and Resolve sets them against what the repo has. None writes
// anything, so the CLI and a platform each do their own I/O.
// docs/designs/templates.md is its design. anfra core owns it, as it owns
// the repo format; anfra-cloud imports it.
package templates

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/shared/repoformat"
)

// RecordFile is the install record, relative to the repo's root.
const RecordFile = repoformat.TemplatesFile

// Record is a repo's install record: its installs, by install name.
type Record struct {
	Installs map[string]Install `yaml:"installs"`
}

// Install is one template installed into the repo.
type Install struct {
	// Template is the template's ID, owner/repo[/path], or the absolute path
	// of the folder on disk it was installed from, with no version or commit.
	Template string `yaml:"template"`
	Version  string `yaml:"version,omitempty"`
	// Commit is the template repo's commit the files were installed from.
	Commit string `yaml:"commit,omitempty"`
	Parts  Parts  `yaml:"parts"`
	// Mapping is what the installed apps were mapped onto. Empty when
	// modeling and data were installed.
	Mapping Mapping `yaml:"mapping"`
	// Files are the repo's files the install wrote or reused, by where each
	// is now. A file several installs reused is listed under each.
	Files map[string]InstalledFile `yaml:"files"`
}

// InstalledFile is a file an install wrote or reused: its content's Hash as
// installed, and what Locate finds it by when it moves. At most one of App,
// Objects and DataSource is set; a file with none is found at its path.
type InstalledFile struct {
	Hash string `yaml:"hash"`
	// App is an app's file in the template, apps/overview.html, which the
	// app's anfra-template meta names after the install's name.
	App string `yaml:"app,omitempty"`
	// Objects are the models and datasets a modeling file declares, as
	// "model orders": it is the file that declares them all.
	Objects []string `yaml:"objects,omitempty,flow"`
	// DataSource is the data source a data file is the connection.path of.
	DataSource string `yaml:"data_source,omitempty"`
}

// Local reports whether in was installed from a folder on disk, which only
// the machine that installed it has.
func (in Install) Local() bool {
	return filepath.IsAbs(in.Template)
}

// Parts are the parts of a template an install took.
type Parts struct {
	// Apps are the app files installed, by name within the template's apps.
	Apps     []string `yaml:"apps,flow"`
	Modeling bool     `yaml:"modeling"`
	Data     bool     `yaml:"data"`
}

// Mapping is how an install's apps were mapped onto the repo's datasets and
// fields. It holds the whole install: a field is keyed once, by model.field or
// a bare dataset-level name, under no dataset.
type Mapping struct {
	// Datasets are, by template dataset, the repo's dataset it became.
	// Several may become the same one.
	Datasets map[string]string `yaml:"datasets,omitempty"`
	// Fields are, by template field, the AQL each became: a field's name, or
	// an expression.
	Fields map[string]string `yaml:"fields,omitempty"`
	// Values are, by template field, the literal values it was filtered on,
	// each with the repo's value it became.
	Values map[string]map[string]string `yaml:"values,omitempty"`
	// Listed are the repo's datasets the apps of a template without modeling
	// list as the ones they use, which the user picked: those apps query
	// whatever datasets they are given.
	Listed DatasetList `yaml:"listed,omitempty,flow"`
}

// DatasetList is a list of the repo's datasets the user picked. nil is no
// pick at all; an empty list is a pick of none, which the record keeps as
// listed: [], so the next pick starts from it rather than from every
// dataset.
type DatasetList []string

// IsZero tells the record's encoder to leave out a list only when there was
// no pick.
func (l DatasetList) IsZero() bool { return l == nil }

var hashRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// Hash is how the record names a file's content: sha256: and its hex digest.
func Hash(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// Parse reads an install record's content. Empty content is a record with no
// installs. It refuses a key it doesn't know, so an older anfra never writes
// back a record a newer one wrote and loses what it doesn't know of.
func Parse(content []byte) (Record, error) {
	var r Record
	dec := yaml.NewDecoder(bytes.NewReader(content))
	dec.KnownFields(true)
	if err := dec.Decode(&r); err != nil && !errors.Is(err, io.EOF) {
		return Record{}, fmt.Errorf("read %s: %w", RecordFile, err)
	}
	if r.Installs == nil {
		r.Installs = map[string]Install{}
	}
	for _, name := range slices.Sorted(maps.Keys(r.Installs)) {
		for _, p := range slices.Sorted(maps.Keys(r.Installs[name].Files)) {
			if !inRepo(p) {
				return Record{}, fmt.Errorf("read %s: the install %s lists %s, which is outside the repo. A file's path is relative to the repo's root, with no \"..\"", RecordFile, name, p)
			}
			if h := r.Installs[name].Files[p].Hash; !hashRe.MatchString(h) {
				return Record{}, fmt.Errorf("read %s: the install %s lists %s with the hash %q. A hash is \"sha256:\" followed by 64 hex digits", RecordFile, name, p, h)
			}
		}
	}
	return r, nil
}

// Format is r as the record's file holds it. Installs, mappings and files
// are in order of name, whatever order they were added in, so each install
// has one place in the file. Two members' installs merge cleanly in anfra pull
// when another install sits between them; ones that sort side by side, or two
// members each creating the file, conflict as any text edits at one spot do.
func (r Record) Format() []byte {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(r); err != nil {
		panic(fmt.Sprintf("format %s: %v", RecordFile, err)) // plain maps, strings and bools always encode
	}
	_ = enc.Close()
	return b.Bytes()
}

// InstallsListing are the names of the installs that list path among their
// files, in order. path is slash-separated and relative to the repo root.
func (r Record) InstallsListing(path string) []string {
	var names []string
	for name, in := range r.Installs {
		if _, ok := in.Files[path]; ok {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// NewInstallName is the name the record gives a new install of t into
// repo: the template's folder, the last part of its ID, then -2, -3 for
// further installs. It skips a name an app's anfra-template meta still
// uses, as one copied from another repo can, so a new install's apps are
// never taken for copies of it.
func (r Record) NewInstallName(t Template, repo Repo) string {
	marked := map[string]bool{}
	for p, content := range repo.Files {
		if repoformat.DataApp(p) {
			for _, mark := range repoformat.AppTemplate(content) {
				install, _, _ := strings.Cut(mark, "/")
				marked[install] = true
			}
		}
	}
	base := path.Base(filepath.ToSlash(t.ID))
	name := base
	for n := 2; ; n++ {
		if _, ok := r.Installs[name]; !ok && !marked[name] {
			return name
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

// Read reads the install record of the repo at dir: a record with no installs
// when it has none.
func Read(dir string) (Record, error) {
	content, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(RecordFile)))
	if errors.Is(err, fs.ErrNotExist) {
		return Parse(nil)
	}
	if err != nil {
		return Record{}, err
	}
	return Parse(content)
}

// Write writes r as the install record of the repo at dir.
func Write(dir string, r Record) error {
	p := filepath.Join(dir, filepath.FromSlash(RecordFile))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		return err
	}
	return os.WriteFile(p, r.Format(), 0o644) //nolint:gosec // G306: committed and published with the repo, like its other files
}
