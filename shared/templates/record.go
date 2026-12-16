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
	"path/filepath"
	"regexp"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/shared/repoformat"
)

// RecordFile is the install record, relative to the repo's root.
const RecordFile = repoformat.TemplatesFile

// Record is a repo's install record: its installs, by install folder.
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
	// Files are the repo's files the install wrote or reused, each with its
	// content's Hash as installed. A file several installs reused is listed
	// under each.
	Files map[string]string `yaml:"files"`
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
}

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
	for _, folder := range slices.Sorted(maps.Keys(r.Installs)) {
		for _, p := range slices.Sorted(maps.Keys(r.Installs[folder].Files)) {
			if h := r.Installs[folder].Files[p]; !hashRe.MatchString(h) {
				return Record{}, fmt.Errorf("read %s: the install %s lists %s with the hash %q. A hash is \"sha256:\" followed by 64 hex digits", RecordFile, folder, p, h)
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

// InstallsListing are the folders of the installs that list path among their
// files, in order of name. path is slash-separated and relative to the repo
// root.
func (r Record) InstallsListing(path string) []string {
	var folders []string
	for folder, in := range r.Installs {
		if _, ok := in.Files[path]; ok {
			folders = append(folders, folder)
		}
	}
	slices.Sort(folders)
	return folders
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
