package templates

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"maps"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// Severity is whether a finding keeps a template from being published.
type Severity string

const (
	// Error fails check: the template can't be published as it is.
	Error Severity = "error"
	// Warning doesn't: the template works, but less well than it could.
	Warning Severity = "warning"
)

// Finding is something check found in a template: the file and line it is
// at, or the manifest field it is about, and why.
type Finding struct {
	// File is a path within the template, "" when the finding is about the
	// whole template.
	File string `json:"file"`
	// Line is 1-based, 0 when the finding is about the whole file.
	Line int `json:"line,omitempty"`
	// Field is the manifest key, or the field of the template, it is about.
	Field    string   `json:"field,omitempty"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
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

// Queries are anfra-node's aql.validate and aql.compile_to_sql, which check
// a template's queries against its own modeling. anfra-node's client is one.
type Queries interface {
	ValidateAQL(ctx context.Context, req anfranode.CompileToSQLRequest) (anfranode.ValidateAQLResult, error)
	CompileToSQL(ctx context.Context, req anfranode.CompileToSQLRequest) (anfranode.CompileToSQLResult, error)
}

// Checker checks templates before they are released, and describes them for
// the index. It reads their apps as text, as the Mapper does, and runs none:
// queries are checked against the template's own modeling by anfra-node.
type Checker struct {
	Mapper
	Queries Queries
}

// findings collects what check finds.
type findings []Finding

func (fs *findings) add(sev Severity, file string, line int, format string, args ...any) {
	*fs = append(*fs, Finding{File: file, Line: line, Severity: sev, Message: fmt.Sprintf(format, args...)})
}

// Check is every problem of the template in dir of repo, a templates repo,
// in order of file and line. A template with errors can't be released; one
// with warnings alone can. An error means the check couldn't run.
//
// It runs the rules add runs before it installs (the paths a template may
// hold, their limits, how many files and bytes a release's tarball may hold,
// the data source, and the modeling compiled alone), so a release can't ship
// a template add refuses, with the same messages.
func (c Checker) Check(ctx context.Context, repo fs.FS, dir string) ([]Finding, error) {
	var out findings
	if dir == "." {
		out.add(Error, manifestFile, 0, "a template is a folder inside a templates repo, and this one is at the repo's root. Move it into a folder of its own")
		return out, nil
	}
	t, read, err := readForCheck(repo, dir)
	if err != nil {
		return nil, err
	}
	out = append(out, read...)
	refused := fileProblems(t.Files)
	for _, p := range refused {
		out.add(Error, p.path, 0, "%s", p.err)
	}
	if len(t.Files) > limits.entries {
		out.add(Error, "", 0, "the template holds over %d files", limits.entries)
	} else if len(refused) == 0 {
		tarball, err := releaseTarball(dir, t.Files)
		if err != nil {
			return nil, err
		}
		hash, err := t.FilesHash()
		if err != nil {
			return nil, err
		}
		if err := CheckTarball(tarball, dir, hash); err != nil {
			out.add(Error, "", 0, "a release of the template can't be installed: %v", err)
		}
	}
	m, manifestRead, problems := readManifest(t)
	out = append(out, problems...)
	shipped := t.Shipped()
	if _, ok := t.Files[previewFile]; !ok {
		out.add(Error, previewFile, 0, "the template has no preview.png, the picture the gallery shows of it, 2:1")
	}
	out = append(out, checkParts(t, shipped)...)
	others, err := clashes(repo, dir, t)
	if err != nil {
		return nil, err
	}
	out = append(out, others...)

	var own *ownModeling
	if shipped.Modeling {
		var found []Finding
		own, found, err = c.readOwnModeling(ctx, t)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
		if own != nil {
			defer own.close()
			t.Fields, t.Models = own.fields(), own.models()
			out = append(out, own.nameClashes(t)...)
		}
	}
	used := map[string]bool{}
	for _, a := range shipped.Apps {
		found, err := c.checkApp(ctx, t, appsDir+a, shipped.Modeling, own, used)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	if own != nil && manifestRead {
		out = append(out, meaningFindings(m, own, used)...)
	}
	slices.SortStableFunc(out, func(a, b Finding) int {
		return cmp.Or(cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line))
	})
	return out, nil
}

// readForCheck reads every file of the template in dir of repo, as
// ReadTemplate would but without refusing it: a file a template can't hold is
// read too, for Check to name. What isn't a regular file with one name is a
// finding.
func readForCheck(repo fs.FS, dir string) (Template, []Finding, error) {
	t := Template{ID: dir, Files: map[string][]byte{}}
	var out findings
	err := fs.WalkDir(repo, dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, dir+"/")
		if d.IsDir() || p == dir {
			return nil
		}
		if !d.Type().IsRegular() {
			out.add(Error, rel, 0, "the template's %s isn't a regular file", rel)
			return nil
		}
		content, err := readRegular(repo, p, limits.duckdb)
		if err != nil {
			out.add(Error, rel, 0, "read the template's %s: %v", rel, err)
			return nil
		}
		t.Files[rel] = content
		return nil
	})
	return t, out, err
}

// checkParts checks the parts t ships hang together, and its data source.
func checkParts(t Template, shipped Parts) []Finding {
	var out findings
	switch {
	case shipped.Modeling && !shipped.Data:
		out.add(Error, "models", 0, "the template ships modeling without data, so its apps can't run on their own. Add the data under example-data/, with its data source in .anfra/data_sources.yml")
	case shipped.Data && !shipped.Modeling:
		out.add(Error, "example-data", 0, "the template ships data without modeling, so nothing would query it. Add the models and datasets, or remove the data")
	case len(shipped.Apps) == 0 && !shipped.Modeling:
		out.add(Error, "apps", 0, "the template ships nothing. Add an app under apps/, and list it in anfra-template.json's apps")
	}
	content, ok := t.Files[DataSourcesFile]
	switch {
	case !shipped.Data:
		return out
	case !ok:
		out.add(Error, DataSourcesFile, 0, "the template ships data but no data source for it. Add .anfra/data_sources.yml, which a template commits, since it holds no credentials")
		return out
	}
	sources, err := ParseDataSources(content)
	if err != nil {
		out.add(Error, DataSourcesFile, 0, "the data sources don't read: %v", err)
		return out
	}
	if len(sources) == 0 {
		out.add(Error, DataSourcesFile, 0, "the template ships data, and its .anfra/data_sources.yml declares no data source for it. List one under data_sources:")
		return out
	}
	lines := dataSourceLines(content)
	for _, ds := range sources {
		for _, msg := range dataSourceProblems(t, ds) {
			out = append(out, Finding{File: DataSourcesFile, Line: lines[ds.Name], Field: ds.Name, Severity: Error, Message: msg})
		}
	}
	return out
}

// stackPart is a model, dataset or data source of a template, with the file
// it is in and its content.
type stackPart struct {
	file    string
	line    int
	content []byte
}

// stackParts are the models and datasets t's AML files declare at the start
// of a line, as "model orders", and its data sources, as "data source
// ecommerce". It reads text, to tell authors of two templates that share
// modeling that their copies differ, and decides nothing about access.
func stackParts(t Template) map[string]stackPart {
	parts := map[string]stackPart{}
	for p, content := range t.Files {
		if kindOf(p) != amlFile {
			continue
		}
		for i, line := range strings.Split(string(content), "\n") {
			kind, rest, ok := strings.Cut(strings.TrimSpace(line), " ")
			name, _, _ := strings.Cut(strings.TrimSpace(rest), " ")
			if ok && (kind == "Model" || kind == "Dataset") && modelNameRe.MatchString(name) {
				parts[strings.ToLower(kind)+" "+name] = stackPart{p, i + 1, content}
			}
		}
	}
	if sources, err := ParseDataSources(t.Files[DataSourcesFile]); err == nil {
		lines := dataSourceLines(t.Files[DataSourcesFile])
		for _, ds := range sources {
			parts["data source "+ds.Name] = stackPart{DataSourcesFile, lines[ds.Name], ds.Entry}
		}
	}
	return parts
}

// clashes are the models, datasets and data sources of t, in dir, that
// another template of repo has under the same name, at another path or with
// other content. Templates that share modeling hold identical copies of it,
// since a repo can hold only one of each.
func clashes(repo fs.FS, dir string, t Template) ([]Finding, error) {
	dirs, err := TemplateDirs(repo)
	if err != nil {
		return nil, err
	}
	mine := stackParts(t)
	var out findings
	for _, other := range dirs {
		if other == dir || other == "." {
			continue
		}
		o, _, err := readForCheck(repo, other)
		if err != nil {
			return nil, err
		}
		theirs := stackParts(o)
		for _, name := range slices.Sorted(maps.Keys(mine)) {
			a, b := mine[name], theirs[name]
			if b.file == "" || a.file == b.file && bytes.Equal(a.content, b.content) {
				continue
			}
			out.add(Error, a.file, a.line, "the %s is also in the template %s, at %s, with other content. Templates that share modeling hold identical copies of it, so make the two the same, or rename one", name, other, b.file)
		}
	}
	return out, nil
}

// checkApp is what's wrong with the app at p of t. used gathers the fields
// its queries, controls and template params block use.
func (c Checker) checkApp(ctx context.Context, t Template, p string, modeling bool, own *ownModeling, used map[string]bool) ([]Finding, error) {
	content := t.Files[p]
	var out findings
	if script, issue := findAppBlock(content); script != nil || issue != nil {
		line := 0
		if script != nil {
			line = script.Line
		}
		out.add(Error, p, line, "the app has a <script type=%q>, so it came from an install, and its mapping would publish your own names and data values. Remove the script, and put the template's own names back", appBlockType)
	}
	decl, declIssues := repoformat.ReadAppDeclaration(content)
	for _, i := range declIssues {
		out.add(Error, p, i.Line, "the app declaration can't be read: %s", i.Message)
	}
	block, blockIssues := repoformat.ReadTemplateParams(content)
	for _, i := range blockIssues {
		out.add(Error, p, i.Line, "the template params block can't be read: %s", i.Message)
	}
	listed, hasList := repoformat.AppDatasetList(content)
	metaLine := repoformat.AppDatasetsLine(content)
	if !modeling {
		if decl != nil {
			out.add(Error, p, decl.Line(), "the template ships no modeling, so nothing has the names its app declaration queries. Ship the modeling and data the app runs on, or build its queries from the datasets add gives it at runtime")
		}
		if block != nil {
			out.add(Error, p, block.Line(), "the template ships no modeling, so nothing has the names its template params block holds. Ship the modeling and data the app runs on, or remove the block")
		}
		if !hasList || len(listed) > 0 {
			out.add(Error, p, metaLine, `an app of a template without modeling lists no dataset, since add lists the ones the user picks. Write <meta name="anfra-datasets" content=""> in its <head>`)
		}
		return out, nil
	}
	named := map[string]bool{}
	if decl != nil {
		found, err := c.checkDeclaration(ctx, p, decl, own, named, used)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	if block != nil {
		out = append(out, checkBlock(p, block, own, named, used)...)
	}
	mixed, _ := repoformat.AppIsMixed(content)
	if decl == nil && block == nil && len(declIssues) == 0 && len(blockIssues) == 0 {
		out.add(Warning, p, 0, "the app has neither an app declaration nor a template params block, so add can't map it onto a user's names: it rewrites only its anfra-datasets. Declare its queries in a <script type=\"application/anfra-app\">, or name what its code uses in a <script type=\"application/anfra-template-params\">")
	}
	if own != nil && (decl == nil || mixed) {
		for _, n := range codeNames(t, content, p, content, Mapping{}) {
			out.add(Warning, p, n.Line, "the app's code names the template's %s %s, which add doesn't rewrite. Take it from the template params block with Anfra.templateParams()", n.Kind, n.Name.Name)
		}
	}
	switch {
	case !hasList:
		out.add(Error, p, 0, `the app has no <meta name="anfra-datasets">, so it may use no dataset. List the datasets it uses: %s`, strings.Join(slices.Sorted(maps.Keys(named)), " "))
	case decl != nil || block != nil:
		listedSet := map[string]bool{}
		for _, d := range listed {
			listedSet[d] = true
		}
		if missing := absent(named, listedSet); len(missing) > 0 {
			out.add(Error, p, metaLine, `the app uses the datasets %s, which its <meta name="anfra-datasets"> doesn't list. Add them`, strings.Join(missing, ", "))
		}
		if extra := absent(listedSet, named); len(extra) > 0 {
			out.add(Error, p, metaLine, `the app's <meta name="anfra-datasets"> lists %s, which neither its app declaration nor its template params block names, so add couldn't map them. Remove them, or name them in the template params block`, strings.Join(extra, ", "))
		}
	}
	return out, nil
}

// absent are the keys of these that others lacks, in order.
func absent(these, others map[string]bool) []string {
	var out []string
	for _, k := range slices.Sorted(maps.Keys(these)) {
		if !others[k] {
			out = append(out, k)
		}
	}
	return out
}

// checkDeclaration is what's wrong with the app declaration d of the app at
// p: AQL that isn't between backticks or can't be read, and once checked
// against the template's own modeling with AQL v2, a query that doesn't
// validate, a column without an alias, a name a query defines that its
// dataset has too, and a control on a field its dataset lacks. named gathers
// the datasets it names, and used the fields.
func (c Checker) checkDeclaration(ctx context.Context, p string, d *repoformat.AppDeclaration, own *ownModeling, named, used map[string]bool) ([]Finding, error) {
	var out findings
	for _, q := range slices.Sorted(maps.Keys(d.Queries)) {
		query := d.Queries[q]
		named[query.Dataset] = true
		if span, _ := d.Span("queries", q, "aql"); !span.Raw {
			out.add(Error, p, d.Line("queries", q, "aql"), "queries.%s's AQL is in quotes, so add can't find its names in the file. Write it between backticks", q)
			continue
		}
		refs, err := c.Parser.AQLReferences(ctx, anfranode.AQLReferencesRequest{AQL: query.AQL, Options: &anfranode.AQLReferencesOptions{UseV2Compiler: true}})
		if err != nil {
			return nil, fmt.Errorf("read the names queries.%s of %s uses: %w", q, p, err)
		}
		for _, pr := range refs.Problems {
			out.add(Error, p, d.AQLLine(q, max(pr.Line, 1)), "add can't read every name queries.%s uses, so it couldn't map it: %s", q, pr.Message)
		}
		for _, n := range refs.Names {
			used[strings.TrimPrefix(n.Model+"."+n.Name, ".")] = true
		}
		if own == nil {
			continue
		}
		if _, ok := own.datasets[query.Dataset]; !ok {
			out.add(Error, p, d.Line("queries", q, "dataset"), "queries.%s uses the dataset %q, which the template's modeling doesn't have. Its datasets are %s", q, query.Dataset, strings.Join(own.datasetNames(), ", "))
			continue
		}
		found, err := c.checkQuery(ctx, p, d, q, own, refs)
		if err != nil {
			return nil, err
		}
		out = append(out, found...)
	}
	checkField := func(dataset, field string, path ...string) {
		used[field] = true
		if own == nil {
			return
		}
		if ds, ok := own.datasets[dataset]; ok && !ds.fields[field] {
			out.add(Error, p, d.Line(path...), "%s names %q, which isn't a field or metric of the template's dataset %s", strings.Join(path, "."), field, dataset)
		}
	}
	appliesTo := func(to map[string]repoformat.AppliesTo, path ...string) {
		for _, q := range slices.Sorted(maps.Keys(to)) {
			checkField(d.Queries[q].Dataset, to[q].Field, slices.Concat(path, []string{"appliesTo", q})...)
		}
	}
	for _, f := range slices.Sorted(maps.Keys(d.Filters)) {
		filter := d.Filters[f]
		named[filter.Dataset] = true
		if own != nil {
			if _, ok := own.datasets[filter.Dataset]; !ok {
				out.add(Error, p, d.Line("filters", f, "dataset"), "filters.%s uses the dataset %q, which the template's modeling doesn't have", f, filter.Dataset)
			}
		}
		checkField(filter.Dataset, filter.Field, "filters", f, "field")
		appliesTo(filter.AppliesTo, "filters", f)
	}
	for _, dd := range slices.Sorted(maps.Keys(d.DateDrills)) {
		appliesTo(d.DateDrills[dd].AppliesTo, "dateDrills", dd)
	}
	return out, nil
}

// checkQuery checks query q of d against its dataset in own, with AQL v2: it
// must validate, give each column an alias, and define no name the dataset
// has, unless it is a column that is that field, as revenue: revenue.
func (c Checker) checkQuery(ctx context.Context, p string, d *repoformat.AppDeclaration, q string, own *ownModeling, refs anfranode.AQLReferencesResult) ([]Finding, error) {
	var out findings
	query := d.Queries[q]
	ds := own.datasets[query.Dataset]
	for _, def := range refs.Definitions {
		full := strings.TrimPrefix(def.Model+"."+def.Name, ".")
		if !ds.names[full] || def.Kind == anfranode.DefinedColumn && def.Field == full {
			continue
		}
		line := d.AQLLine(q, 1+strings.Count(query.AQL[:min(def.Span.Start, len(query.AQL))], "\n"))
		out.add(Error, p, line, "queries.%s defines %s as a %s, and the template's dataset %s has %s too, so one can be read in place of the other. Give it a name the dataset doesn't have", q, def.Name, def.Kind, query.Dataset, full)
	}
	req := anfranode.CompileToSQLRequest{
		RepoRef: own.ref, DatasetFqn: query.Dataset, AQL: query.AQL, DataSources: own.dialects,
		Options: &anfranode.CompileOptions{UseV2Compiler: true},
	}
	valid, err := c.Queries.ValidateAQL(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("validate queries.%s of %s: %w", q, p, err)
	}
	failed := false
	for _, g := range valid.Diagnostics {
		if g.Severity != "error" {
			continue
		}
		failed = true
		line := 1
		if g.Line != nil {
			line = *g.Line
		}
		out.add(Error, p, d.AQLLine(q, line), "queries.%s doesn't work on the template's dataset %s with AQL v2: %s", q, query.Dataset, strings.TrimSpace(g.Message))
	}
	if failed {
		return out, nil
	}
	compiled, err := c.Queries.CompileToSQL(ctx, req)
	if err != nil {
		return nil, fmt.Errorf("compile queries.%s of %s: %w", q, p, err)
	}
	aliases := map[string]bool{}
	for _, def := range refs.Definitions {
		if def.Kind == anfranode.DefinedColumn {
			aliases[def.Name] = true
		}
	}
	var bare []string
	for _, col := range sqlColumns(compiled.SQL) {
		if !aliases[col] {
			bare = append(bare, strings.ReplaceAll(col, "->", "."))
		}
	}
	if len(bare) > 0 {
		out.add(Error, p, d.AQLLine(q, 1), "queries.%s has columns without an alias (%s), and each takes its name from its field. add rewrites the field, and with it the name of the column the app reads. Give each column an alias, as revenue: revenue", q, strings.Join(bare, ", "))
	}
	return out, nil
}

// sqlColumns are the names of the columns sql's outermost SELECT gives, as
// anfra-node writes it: from the last line that starts a SELECT to its FROM,
// each column ending in AS "name".
func sqlColumns(sql string) []string {
	if i := strings.LastIndex(sql, "\nSELECT\n"); i >= 0 {
		sql = sql[i+1:]
	} else if !strings.HasPrefix(sql, "SELECT\n") {
		return nil
	}
	list, _, _ := strings.Cut(sql, "\nFROM")
	var out []string
	for _, line := range strings.Split(list, "\n") {
		line = strings.TrimSuffix(strings.TrimSpace(line), ",")
		if i := strings.LastIndex(line, ` AS "`); i >= 0 && strings.HasSuffix(line, `"`) {
			out = append(out, line[i+len(` AS "`):len(line)-1])
		}
	}
	return out
}

// checkBlock is what's wrong with the template params block b of the app at p:
// a name it holds that the template's modeling doesn't have. named gathers its
// datasets, and used its fields.
func checkBlock(p string, b *repoformat.TemplateParams, own *ownModeling, named, used map[string]bool) []Finding {
	var out findings
	var datasets []ownDataset
	for _, k := range slices.Sorted(maps.Keys(b.Datasets)) {
		named[b.Datasets[k]] = true
		if own == nil {
			continue
		}
		ds, ok := own.datasets[b.Datasets[k]]
		if !ok {
			out.add(Error, p, b.Line("datasets", k), "the template params block's datasets.%s is %q, which the template's modeling doesn't have. Its datasets are %s", k, b.Datasets[k], strings.Join(own.datasetNames(), ", "))
			continue
		}
		datasets = append(datasets, ds)
	}
	for _, f := range b.Fields {
		used[f] = true
	}
	if own == nil {
		return out
	}
	for _, k := range slices.Sorted(maps.Keys(b.Models)) {
		m := b.Models[k]
		if !slices.ContainsFunc(datasets, func(ds ownDataset) bool { return slices.Contains(ds.modelNames, m) }) {
			out.add(Error, p, b.Line("models", k), "the template params block's models.%s is %q, which no dataset of the block has", k, m)
		}
	}
	for _, k := range slices.Sorted(maps.Keys(b.Fields)) {
		f := b.Fields[k]
		if !slices.ContainsFunc(datasets, func(ds ownDataset) bool { return ds.fields[f] }) {
			out.add(Error, p, b.Line("fields", k), "the template params block's fields.%s is %q, which isn't a field or metric of any dataset of the block", k, f)
		}
	}
	return out
}

// meaningFindings are warnings about the manifest's fields: a metric the apps
// use with no description, which add's recommendations read, and a field
// described that no app uses.
func meaningFindings(m Manifest, own *ownModeling, used map[string]bool) []Finding {
	var out findings
	metrics := map[string]bool{}
	for _, ds := range own.datasets {
		for _, name := range ds.metrics {
			metrics[name] = true
		}
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if metrics[key] && strings.TrimSpace(m.Fields[key].Description) == "" {
			out = append(out, Finding{File: manifestFile, Field: key, Severity: Warning, Message: fmt.Sprintf(
				"the apps use the metric %s, and the manifest's fields don't describe it. add shows the description to whoever picks one of their own metrics for it", key)})
		}
	}
	for _, key := range slices.Sorted(maps.Keys(m.Fields)) {
		if !used[key] {
			out = append(out, Finding{File: manifestFile, Field: key, Severity: Warning, Message: fmt.Sprintf(
				"the manifest's fields describe %s, which no app uses", key)})
		}
	}
	return out
}
