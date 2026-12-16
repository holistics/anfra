package templates

import (
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/holistics/anfra/shared/jsonkit"
)

// Template is a template's files at one commit, as a Fetcher returns it.
type Template struct {
	// ID is owner/repo[/path].
	ID string
	// Version is the release fetched: "" for a commit fetched by #ref.
	Version string
	Commit  string
	// Files are the template folder's files, by slash-separated path within
	// it: apps/overview.html, models/ecommerce/orders.model.aml.
	Files map[string][]byte
	// Fields are what the index derived of each field the template's apps
	// use, keyed by model.field or a bare dataset-level name.
	Fields map[string]Field
}

// FieldKind is whether a field is a metric or a dimension.
type FieldKind string

const (
	Metric    FieldKind = "metric"
	Dimension FieldKind = "dimension"
)

// Field is a template field as the index describes it.
type Field struct {
	Kind FieldKind `json:"kind"`
	// Type is its AML type: text, number, date, datetime, truefalse.
	Type string `json:"type"`
	// Datasets are the template datasets whose apps use it.
	Datasets []string `json:"datasets"`
	Label    string   `json:"label,omitempty"`
	// Description, Synonyms and Values are the author's, from the manifest.
	Description string   `json:"description,omitempty"`
	Synonyms    []string `json:"synonyms,omitempty"`
	// Values are what each literal the AQL compares it with means.
	Values map[string]string `json:"values,omitempty"`
	// Definition is a metric's AQL in the template's dataset:
	// revenue / total_orders.
	Definition string `json:"definition,omitempty"`
	// Controls are the values the apps' filter controls set on it, which no
	// mapping rewrites.
	Controls []Control `json:"controls,omitempty"`
	// Name is its name in its model, or its bare name.
	Name string `json:"name,omitempty"`
	// Grains are the date truncations the AQL puts on it: month, week.
	Grains []string `json:"grains,omitempty"`
	// Literals are the values the AQL compares it with, which a mapping can
	// rewrite.
	Literals []string `json:"literals,omitempty"`
	// Queries are the startup queries that use it, and Apps the apps.
	Queries []QueryUse `json:"queries,omitempty"`
	Apps    []string   `json:"apps,omitempty"`
	// Samples are some of its values in the template's data: a text
	// dimension's most common.
	Samples []string `json:"samples,omitempty"`
}

// Control is a value an app's filter control sets on a field: a
// createFilter's default or one of its options, or a setCondition's value.
type Control struct {
	App string `json:"app"`
	// Call is the SDK call that sets it: createFilter or setCondition.
	Call  string `json:"call"`
	Value string `json:"value"`
}

// accepts reports whether a target of kind and type got can stand for f: the
// same kind and type, or a datetime for a date.
func (f Field) accepts(got Field) bool {
	return f.Kind == got.Kind && (f.Type == got.Type || f.Type == "date" && got.Type == "datetime")
}

// DataSourcesFile is where a template commits its data source, as an anfra
// repo keeps its data sources.
const DataSourcesFile = ".anfra/data_sources.yml"

const (
	appsDir = "apps/"
	dataDir = "example-data/"
	// dataSourcesExample is where an anfra repo commits its data sources
	// without their credentials, and a template never does.
	dataSourcesExample = DataSourcesFile + ".example"
)

// app is the name of the app at p, within the template's apps, or "" when p
// is not an app: an .html file directly under apps/.
func app(p string) string {
	name, ok := strings.CutPrefix(p, appsDir)
	if !ok || strings.Contains(name, "/") || path.Ext(name) != ".html" {
		return ""
	}
	return name
}

func modeling(p string) bool {
	return strings.HasPrefix(p, "models/") || strings.HasPrefix(p, "datasets/")
}

func data(p string) bool {
	name, ok := strings.CutPrefix(p, dataDir)
	return ok && !strings.Contains(name, "/") && path.Ext(name) == ".duckdb" || p == DataSourcesFile
}

// Shipped is every part t ships, detected from its files: its apps by name,
// whether it has modeling and whether it has data.
func (t Template) Shipped() Parts {
	p := Parts{Apps: []string{}}
	for _, f := range slices.Sorted(maps.Keys(t.Files)) {
		if name := app(f); name != "" {
			p.Apps = append(p.Apps, name)
		}
		p.Modeling = p.Modeling || modeling(f)
		p.Data = p.Data || data(f)
	}
	return p
}

// Check refuses a selection of parts that can't be installed from a template
// that ships shipped. Phase 1 installs apps alone, apps with modeling and
// data, or modeling and data.
func (p Parts) Check(shipped Parts) error {
	switch {
	case len(p.Apps) == 0 && !p.Modeling && !p.Data:
		return errors.New("pick at least one part: apps, modeling or data")
	case p.Data && !p.Modeling:
		return errors.New("data needs modeling: the data is what the template's models query")
	case p.Modeling && !shipped.Modeling:
		return errors.New("the template ships no modeling")
	case p.Data && !shipped.Data:
		return errors.New("the template ships no data")
	case p.Modeling && !p.Data:
		return errors.New("modeling without data maps the models onto your warehouse, which comes in phase 2. Pick data too, or apps alone")
	}
	for _, a := range p.Apps {
		if !slices.Contains(shipped.Apps, a) {
			return fmt.Errorf("the template has no app %s. Its apps are %s", a, strings.Join(shipped.Apps, ", "))
		}
	}
	return nil
}

// manifestFile is the template's manifest, which its author writes.
const manifestFile = "manifest.json"

// CheckAnfraVersion refuses t when its manifest's min_anfra_version is newer
// than running, the anfra installing it. A running version that isn't a
// release's, or a build from source that comes after no release (0.0.0, as a
// test binary's), is let through.
func (t Template) CheckAnfraVersion(running string) error {
	content, ok := t.Files[manifestFile]
	if !ok {
		return nil
	}
	var m struct {
		MinAnfraVersion string `json:"min_anfra_version"`
	}
	if err := jsonkit.Unmarshal(content, &m); err != nil {
		return fmt.Errorf("read the template's %s: %w", manifestFile, err)
	}
	if m.MinAnfraVersion == "" || !semver.IsValid("v"+running) || semver.Canonical("v"+running) == "v0.0.0" {
		return nil
	}
	if semver.Compare("v"+running, "v"+m.MinAnfraVersion) < 0 {
		return fmt.Errorf("%s needs anfra %s or later, and this is anfra %s. Run `anfra update`, then add it again", t.ID, m.MinAnfraVersion, running)
	}
	return nil
}
