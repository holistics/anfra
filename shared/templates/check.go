package templates

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// Finding is one reason a template can't be published: the file and line
// it is at, or the manifest field it is about, and why.
type Finding struct {
	// File is a path within the template.
	File string `json:"file"`
	// Line is 1-based, 0 when the finding is about the whole file.
	Line int `json:"line,omitempty"`
	// Field is the manifest key, or the field of the template, it is about.
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

func (f Finding) String() string {
	where := f.File
	if f.Line > 0 {
		where += fmt.Sprintf(":%d", f.Line)
	}
	if f.Field != "" {
		where += " (" + f.Field + ")"
	}
	return where + ": " + f.Message
}

// Compiled is a query compiled: its SQL, and its output columns as
// anfra-node describes them.
type Compiled struct {
	SQL     string                    `json:"sql"`
	Columns []anfranode.ExploreColumn `json:"columns"`
}

// QueryParser is the parser calls check and index make: Parser's, and the
// references of a whole query.
type QueryParser interface {
	Parser
	AQLReferences(ctx context.Context, req anfranode.AQLQueryRequest) (anfranode.AQLReferencesResult, error)
}

// Stack is a template's own modeling and data, read as a repo of its own.
type Stack interface {
	// List is its datasets, with their fields as AQL names them.
	List(ctx context.Context) ([]CatalogDataset, error)
	// Values are a field's most common values in dataset, most common first.
	Values(ctx context.Context, dataset, field string) ([]string, error)
	// Compile compiles a query on dataset. An error says why it doesn't.
	Compile(ctx context.Context, dataset, aql string) (Compiled, error)
	// Declare runs an app in the app declaration reader against the stack's
	// datasets, and answers what it declares at startup.
	Declare(ctx context.Context, app []byte) (appdeclaration.Result, error)
}

// Checker checks templates before they are published: it reads their apps
// with Parser, and, for a template with modeling, runs them against its
// Stack.
type Checker struct {
	Parser QueryParser
	// Stack is the checked template's: nil when it ships no modeling.
	Stack Stack
}

// Check answers every reason the template in dir of repo, a templates repo,
// can't be published, in order of file and line. An error means the check
// couldn't run.
func (c Checker) Check(ctx context.Context, repo fs.FS, dir string) ([]Finding, error) {
	t, err := ReadTemplate(repo, dir)
	if err != nil {
		return nil, err
	}
	m, manifestRead, findings := readManifest(t)
	shipped := t.Shipped()
	if _, ok := t.Files["preview.png"]; !ok {
		findings = append(findings, Finding{File: "preview.png", Message: "the template has no preview.png, the gallery's preview, 2:1"})
	}
	findings = append(findings, checkParts(t, shipped)...)
	others, err := clashes(repo, dir, t)
	if err != nil {
		return nil, err
	}
	findings = append(findings, others...)

	reads := map[string]appRead{}
	for _, a := range shipped.Apps {
		p := appsDir + a
		html := string(t.Files[p])
		findings = append(findings, scanHTML(p, html)...)
		r, err := c.readApp(ctx, html)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", p, err)
		}
		reads[a] = r
		findings = append(findings, datasetsFindings(p, html, r.ex, shipped.Modeling)...)
		if shipped.Modeling {
			findings = append(findings, r.strictFindings(p, html)...)
		} else {
			findings = append(findings, r.dynamicFindings(p, html)...)
		}
	}
	// Without data and its data source, the stack doesn't load: checkParts
	// says so.
	if shipped.Modeling && shipped.Data && t.Files[DataSourcesFile] != nil && c.Stack != nil {
		stack, err := c.checkStack(ctx, t, m, manifestRead, reads)
		if err != nil {
			return nil, err
		}
		findings = append(findings, stack...)
	}
	slices.SortStableFunc(findings, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	return findings, nil
}

// renameDataSourcesExample is check's fix for a template that commits its
// data source as .anfra/data_sources.yml.example.
const renameDataSourcesExample = "rename it to data_sources.yml. A template's data source holds no credentials, so the template commits it as it is, and anfra serve and anfra query then run in the template's folder"

// CheckDataSource refuses t when it ships data with its data source only as
// .anfra/data_sources.yml.example, which an install would leave out.
func (t Template) CheckDataSource() error {
	if _, ok := t.Files[DataSourcesFile]; ok || t.Files[dataSourcesExample] == nil || !t.Shipped().Data {
		return nil
	}
	return fmt.Errorf("the template ships data, but its data source is %s, which add doesn't install, so %s", dataSourcesExample, renameDataSourcesExample)
}

// checkParts checks the parts t ships hang together, and its data source.
func checkParts(t Template, shipped Parts) []Finding {
	var out []Finding
	switch {
	case shipped.Modeling && !shipped.Data:
		out = append(out, Finding{File: "models", Message: "the template ships modeling without data: its apps couldn't run on their own. Add the data under example-data/, with its data source in .anfra/data_sources.yml"})
	case shipped.Data && !shipped.Modeling:
		out = append(out, Finding{File: "example-data", Message: "the template ships data without modeling: nothing would query it. Add the models and datasets, or remove the data"})
	case len(shipped.Apps) == 0 && !shipped.Modeling:
		out = append(out, Finding{File: "apps", Message: "the template ships nothing, so add an app under apps/ and list it in manifest.json's apps"})
	}
	if _, ok := t.Files[dataSourcesExample]; ok {
		out = append(out, Finding{File: dataSourcesExample, Message: renameDataSourcesExample})
	}
	content, ok := t.Files[DataSourcesFile]
	switch {
	case !shipped.Data:
		return out
	case !ok && t.Files[dataSourcesExample] != nil:
		return out
	case !ok:
		return append(out, Finding{File: DataSourcesFile, Message: "the template ships data but no data source for it: add .anfra/data_sources.yml"})
	}
	sources, err := ParseDataSources(content)
	if err != nil {
		return append(out, Finding{File: DataSourcesFile, Message: fmt.Sprintf("the data sources don't read: %v", err)})
	}
	for _, ds := range sources {
		for _, msg := range dataSourceProblems(t, ds) {
			out = append(out, Finding{File: DataSourcesFile, Field: ds.Name, Message: msg})
		}
	}
	return out
}

// dataSourceProblems is what keeps ds, a data source of t, from being added
// to a user's repo: a template's data source is DuckDB, opens a .duckdb file
// of t directly under example-data/, and opens it read-only with no access
// outside it, as anfra init's sample source does.
func dataSourceProblems(t Template, ds DataSource) []string {
	var entry struct {
		Type       string `yaml:"type"`
		Connection struct {
			Path string `yaml:"path"`
		} `yaml:"connection"`
	}
	if err := yaml.Unmarshal(ds.Entry, &entry); err != nil {
		return []string{fmt.Sprintf("the data source %s doesn't read: %v", ds.Name, err)}
	}
	if entry.Type != "duckdb" {
		return []string{fmt.Sprintf("the data source %s is %q: a template's data is DuckDB", ds.Name, entry.Type)}
	}
	var out []string
	file, query, _ := strings.Cut(entry.Connection.Path, "?")
	if !strings.HasPrefix(file, dataDir) || path.Clean(file) != file || !data(file) {
		out = append(out, fmt.Sprintf("the data source %s opens %s: a template's data is a .duckdb file directly under example-data/", ds.Name, file))
	} else if _, ok := t.Files[file]; !ok {
		out = append(out, fmt.Sprintf("the data source %s opens %s, which the template doesn't have", ds.Name, file))
	}
	q, err := url.ParseQuery(query)
	if err != nil || q.Get("access_mode") != "read_only" {
		out = append(out, fmt.Sprintf("the data source %s doesn't open its file read-only: end its path with ?access_mode=read_only", ds.Name))
	}
	if err != nil || q.Get("enable_external_access") != "false" {
		out = append(out, fmt.Sprintf("the data source %s leaves DuckDB's access outside its file on: end its path with &enable_external_access=false", ds.Name))
	}
	return out
}

// stackPart is a model, dataset or data source of a template, by what names
// it, with the file it is in and its content.
type stackPart struct {
	file    string
	content []byte
}

// stackParts are the models and datasets t declares, as "model orders", and
// its data sources, as "data source ecommerce".
func stackParts(t Template) map[string]stackPart {
	parts := map[string]stackPart{}
	for p, content := range t.Files {
		if modeling(p) && strings.HasSuffix(p, ".aml") {
			for _, name := range declared(content) {
				parts[name] = stackPart{p, content}
			}
		}
	}
	if sources, err := ParseDataSources(t.Files[DataSourcesFile]); err == nil {
		for _, ds := range sources {
			parts["data source "+ds.Name] = stackPart{DataSourcesFile, ds.Entry}
		}
	}
	return parts
}

// clashes are the models, datasets and data sources of t, in dir, that
// another template of repo has under the same name, at another path or with
// other content: templates that share a stack hold identical copies of it.
func clashes(repo fs.FS, dir string, t Template) ([]Finding, error) {
	dirs, err := TemplateDirs(repo)
	if err != nil {
		return nil, err
	}
	mine := stackParts(t)
	var out []Finding
	for _, other := range dirs {
		if other == dir {
			continue
		}
		o, err := ReadTemplate(repo, other)
		if err != nil {
			return nil, err
		}
		theirs := stackParts(o)
		for _, name := range slices.Sorted(maps.Keys(mine)) {
			a, b := mine[name], theirs[name]
			if b.file == "" || a.file == b.file && bytes.Equal(a.content, b.content) {
				continue
			}
			out = append(out, Finding{File: a.file, Message: fmt.Sprintf(
				"the %s is also in the template %s, at %s, with other content: templates that share a stack hold identical copies of it. Make the two the same, or rename one",
				name, other, b.file)})
		}
	}
	return out, nil
}

// checkStack runs the rules that need the template's own modeling: unique
// bare field names, the startup queries, and the manifest's fields.
func (c Checker) checkStack(ctx context.Context, t Template, m Manifest, manifestRead bool, reads map[string]appRead) ([]Finding, error) {
	datasets, err := c.Stack.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("read the template's datasets: %w", err)
	}
	var out []Finding
	bare := map[string][]string{}
	for _, d := range datasets {
		for _, f := range d.Fields {
			if !strings.Contains(f.Name, ".") {
				bare[f.Name] = append(bare[f.Name], d.Name)
			}
		}
	}
	for _, name := range slices.Sorted(maps.Keys(bare)) {
		if ds := bare[name]; len(ds) > 1 {
			out = append(out, Finding{File: datasetFile(t, ds[1]), Field: name, Message: fmt.Sprintf(
				"the datasets %s both define %s: the mapper keys a field by its bare name once for the whole template, so give each its own name",
				strings.Join(ds, " and "), name)})
		}
	}

	for _, a := range slices.Sorted(maps.Keys(reads)) {
		p := appsDir + a
		found, err := c.checkStartup(ctx, p, t.Files[p])
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}

	if !manifestRead {
		return out, nil
	}
	used := map[string]bool{}
	for _, r := range reads {
		for key := range r.fields() {
			used[key] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if f, ok := fieldOf(datasets, key); ok && f.Kind == Metric && strings.TrimSpace(m.Fields[key].Description) == "" {
			out = append(out, Finding{File: manifestFile, Field: key, Message: fmt.Sprintf(
				"the apps use the metric %s, and the manifest's fields give it no description: the mapper matches it on its meaning", key)})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(m.Fields)) {
		if !used[key] {
			out = append(out, Finding{File: manifestFile, Field: key, Message: fmt.Sprintf(
				"the manifest's fields describe %s, which no query of the apps uses", key)})
		}
	}
	return out, nil
}

// checkStartup runs the app at p in the declaration reader, and checks each
// query it declares at startup against the stack.
func (c Checker) checkStartup(ctx context.Context, p string, html []byte) ([]Finding, error) {
	decl, err := c.Stack.Declare(ctx, html)
	if err != nil {
		return nil, fmt.Errorf("read the declaration of %s: %w", p, err)
	}
	var out []Finding
	for _, pr := range decl.Problems {
		out = append(out, Finding{File: p, Line: pr.Line, Message: "running the app as anfra serve does: " + pr.Message})
	}
	for _, app := range decl.Apps {
		queries, _ := app["queries"].(map[string]any)
		for _, name := range slices.Sorted(maps.Keys(queries)) {
			q, _ := queries[name].(map[string]any)
			dataset, _ := q["dataset"].(string)
			aql, _ := q["aql"].(string)
			line := queryLine(string(html), name)
			compiled, err := c.Stack.Compile(ctx, dataset, aql)
			if err != nil {
				out = append(out, Finding{File: p, Line: line, Message: fmt.Sprintf(
					"the startup query %s doesn't validate against the template's modeling and data: %v", name, err)})
				continue
			}
			if bare := unaliased(compiled); len(bare) > 0 {
				out = append(out, Finding{File: p, Line: line, Message: fmt.Sprintf(
					"the startup query %s has output columns named after their field (%s): mapping rewrites the field, and with it the row key the app reads. Give each an alias no field has, as name: field",
					name, strings.Join(bare, ", "))})
			}
		}
	}
	return out, nil
}

// unaliased are the output columns of a query that take their name from
// what they draw, so a rewrite of a field renames them: AQL names a
// dimension model->field and an expression after its function and fields,
// as its SQL's last SELECT shows, and a metric by its own name, which only
// its column's description tells from an alias.
func unaliased(q Compiled) []string {
	var out []string
	for _, m := range sqlAlias.FindAllStringSubmatch(lastSelect(q.SQL), -1) {
		if strings.Contains(m[1], "->") {
			out = append(out, strings.ReplaceAll(m[1], "->", "."))
		}
	}
	for _, col := range q.Columns {
		if col.ModelID == "" && !col.Adhoc && col.Name == col.FieldName {
			out = append(out, col.FieldName)
		}
	}
	return out
}

var sqlAlias = regexp.MustCompile(`\bAS "([^"]+)"`)

// lastSelect is the select list of sql's outermost SELECT: from the last
// line that starts one to its FROM.
func lastSelect(sql string) string {
	i := strings.LastIndex(sql, "\nSELECT\n")
	if i < 0 {
		if !strings.HasPrefix(sql, "SELECT\n") {
			return ""
		}
	} else {
		sql = sql[i+1:]
	}
	list, _, _ := strings.Cut(sql, "\nFROM")
	return list
}

// queryLine is the line of html that creates the query name, or that names
// it for a helper to create: 0 when name is never written as a literal.
func queryLine(html, name string) int {
	for _, prefix := range []string{"createQuery(", ""} {
		for _, q := range []string{"'", `"`, "`"} {
			if i := strings.Index(html, prefix+q+name+q); i >= 0 {
				return lineAt(html, i)
			}
		}
	}
	return 0
}

// lineAt is the 1-based line of html that byte offset is on.
func lineAt(html string, offset int) int {
	return 1 + strings.Count(html[:offset], "\n")
}

// datasetFile is the file of t that declares the dataset name.
func datasetFile(t Template, name string) string {
	for _, p := range slices.Sorted(maps.Keys(t.Files)) {
		if strings.HasPrefix(p, "datasets/") && slices.Contains(declared(t.Files[p]), "dataset "+name) {
			return p
		}
	}
	return "datasets/"
}

// fieldOf is the field key names in any of datasets.
func fieldOf(datasets []CatalogDataset, key string) (CatalogField, bool) {
	for _, d := range datasets {
		for _, f := range d.Fields {
			if f.Name == key {
				return f, true
			}
		}
	}
	return CatalogField{}, false
}
