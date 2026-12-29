package templates

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
)

// Mapper maps a template's apps onto a user's repo. Its Parser reads the names
// the apps' queries use, and its Compiler compiles a template's modeling.
type Mapper struct {
	Parser   Parser
	Compiler Compiler
}

// Install is what an install takes from a template, and where it goes.
type Install struct {
	// ID is the install's random ID, the same in each of its apps.
	ID string
	// Folder is where its apps go in the repo, under apps/.
	Folder string
	Parts  Parts
	// Mapping is what the template's names become. Apps installed alone from a
	// template that ships modeling are mapped with it; for one without, only
	// its Listed are read.
	Mapping Mapping
}

// Unmapped is a name an installed app still uses as the template has it, on
// a line of the app's file in the repo.
type Unmapped struct {
	Name
	App  string `json:"app"`
	Line int    `json:"line"`
	// Control is whether a filter or a date drill names it there: the app
	// doesn't open until it's fixed.
	Control bool `json:"control,omitempty"`
}

// CodeName is a model.field, or a dataset in `dataset: '…'`, of the
// template's, that an app's code writes in a string, where no mapping
// rewrites it. Target is what the mapping makes of it: empty when nothing.
type CodeName struct {
	Name
	Target string `json:"target,omitempty"`
	App    string `json:"app"`
	Line   int    `json:"line"`
}

// Apply installs in's parts of t, and writes nothing. Modeling and data are
// copied byte for byte at their template paths, with the data source they
// need, which must be DuckDB on a file of t under example-data/, opened
// read-only with no access outside it. The modeling must compile on its own
// (checkTemplateModeling), each of its datasets on that data source; Resolve
// then compiles it over the repo. Apps go in in's folder, under apps/, each
// with a block naming the install, the template and the app's file in it.
//
// Apps installed alone from a template that ships modeling are mapped: the
// strings of their app declarations and template params blocks that name a
// dataset, model, field or value of t's are rewritten to in's mapping, and so
// is their anfra-datasets. Every other byte stays. Each app's block holds the
// part of the mapping it uses. A dataset with no target is refused; a model,
// field or value with none keeps its name, and is listed as Unmapped. The names
// an app's code writes in strings are listed as InCode, since nothing rewrites
// them. Apps of a template without modeling list in's Listed datasets, and none
// when it has none. Apps installed with modeling are copied as they are, and
// refused when their anfra-datasets lists a dataset the modeling doesn't
// compile to.
//
// The same template, parts, mapping and install ID give the same bytes.
func (m Mapper) Apply(ctx context.Context, t Template, in Install) (Changeset, error) {
	if err := checkFiles(t.Files); err != nil {
		return Changeset{}, err
	}
	if err := checkFolder(in.Folder); err != nil {
		return Changeset{}, err
	}
	shipped := t.Shipped()
	if err := in.Parts.Check(shipped); err != nil {
		return Changeset{}, err
	}
	cs := Changeset{Files: map[string][]byte{}}
	if err := m.copyModelingAndData(ctx, t, in.Parts, &cs); err != nil {
		return Changeset{}, err
	}
	for _, a := range slices.Compact(slices.Sorted(slices.Values(in.Parts.Apps))) {
		file := appsDir + a
		var installed installedApp
		var err error
		switch {
		case !shipped.Modeling:
			listed := slices.Compact(slices.Sorted(slices.Values(in.Mapping.Listed)))
			if i := slices.IndexFunc(listed, func(d string) bool { return !modelNameRe.MatchString(d) }); i >= 0 {
				return Changeset{}, fmt.Errorf("%q, picked for %s, isn't a dataset's name", listed[i], file)
			}
			installed = installedApp{content: listDatasets(t.Files[file], listed), mapping: Mapping{Listed: listed}}
		case !in.Parts.Modeling:
			installed, err = m.mapApp(ctx, t, t.Files[file], in.Mapping)
		default:
			installed, err = copiedApp(t.Files[file], *cs.modeling)
		}
		if err != nil {
			return Changeset{}, fmt.Errorf("map %s: %w", file, err)
		}
		p := path.Join(in.Folder, a)
		block := AppBlock{Install: in.ID, Parts: in.Parts.names(), Provenance: Provenance{
			Template: t.ID, Version: t.Version, Commit: t.Commit, File: file, Hash: Hash(installed.content), Mapping: installed.mapping,
		}}
		content, err := WithAppBlock(installed.content, block)
		if err != nil {
			return Changeset{}, fmt.Errorf("install %s: %w", file, err)
		}
		cs.Files[p] = content
		if installed.mapped {
			cs.InCode = append(cs.InCode, codeNames(t, t.Files[file], p, content, in.Mapping)...)
			cs.Unmapped = append(cs.Unmapped, installed.unmapped(p, content)...)
			for _, v := range installed.values {
				cs.Values = append(cs.Values, MappedValue{Name: v, Target: installed.mapping.Values[v.Field][v.Name], App: p})
			}
		}
	}
	return cs, nil
}

// copyModelingAndData adds the modeling and data parts takes of t to cs,
// once their data source and modeling are checked.
func (m Mapper) copyModelingAndData(ctx context.Context, t Template, parts Parts, cs *Changeset) error {
	if !parts.Data {
		return nil
	}
	sources, err := ParseDataSources(t.Files[DataSourcesFile])
	if err != nil {
		return fmt.Errorf("the template's %s: %w", DataSourcesFile, err)
	}
	var problems []string
	for _, ds := range sources {
		problems = append(problems, dataSourceProblems(t, ds)...)
	}
	if len(problems) > 0 {
		return fmt.Errorf("the template's %s can't be added to your repo: %s", DataSourcesFile, strings.Join(problems, "; "))
	}
	a, err := m.checkTemplateModeling(ctx, t, sources)
	if err != nil {
		return err
	}
	for p, content := range t.Files {
		if kindOf(p) == amlFile || kindOf(p) == duckdbFile {
			cs.Files[p] = content
		}
	}
	cs.DataSources, cs.modeling = sources, &a
	return nil
}

// copiedApp is app as an install with modeling copies it. It's refused when
// its anfra-datasets lists anything but a dataset the template's modeling, a,
// compiles to: any other name could be one of the repo's.
func copiedApp(app []byte, a compiled) (installedApp, error) {
	for _, d := range repoformat.AppDatasets(app) {
		if _, ok := a.datasets[d]; !ok {
			return installedApp{}, fmt.Errorf("its anfra-datasets lists %s, which isn't a dataset of the template's modeling. An app installed with the modeling may list only those, since another name could be one of your datasets", d)
		}
	}
	return installedApp{content: app}, nil
}

// installedApp is an app as it's installed, without its block, and the part
// of the mapping it used.
type installedApp struct {
	content []byte
	// mapped is whether it was mapped onto the repo's names.
	mapped  bool
	mapping Mapping
	// left are the names it still uses as the template has them, each at its
	// offset in content.
	left []leftName
	// values are the template's values it holds another value in place of.
	values []Name
}

type leftName struct {
	Name
	at      int
	control bool
}

// unmapped are app's left names, on their lines of content, app with its
// block. The block is above them all.
func (a installedApp) unmapped(app string, content []byte) []Unmapped {
	added := bytes.Count(content, []byte("\n")) - bytes.Count(a.content, []byte("\n"))
	var out []Unmapped
	for _, l := range a.left {
		u := Unmapped{Name: l.Name, App: app, Line: 1 + added + bytes.Count(a.content[:l.at], []byte("\n")), Control: l.control}
		if !slices.Contains(out, u) {
			out = append(out, u)
		}
	}
	return out
}

// edit replaces the bytes from start to end of a file with text.
type edit struct {
	start, end int
	text       []byte
}

// mapApp rewrites the names app uses to mapping's targets.
func (m Mapper) mapApp(ctx context.Context, t Template, app []byte, mapping Mapping) (installedApp, error) {
	uses, err := m.uses(ctx, t, app)
	if err != nil {
		return installedApp{}, err
	}
	listed, _ := repoformat.AppDatasetList(app)
	datasets := slices.Clone(listed)
	for _, u := range uses {
		if u.Kind == DatasetName {
			datasets = append(datasets, u.Name.Name)
		}
	}
	slices.Sort(datasets)
	used := Mapping{}
	var targets []string
	for _, d := range slices.Compact(datasets) {
		target, ok := mapping.Datasets[d]
		if !ok {
			return installedApp{}, fmt.Errorf("the template's dataset %s is mapped onto none of yours. Every dataset must be, since a name left in the app could match a dataset someone adds later", d)
		}
		if err := checkTarget(Name{Kind: DatasetName, Name: d}, target); err != nil {
			return installedApp{}, err
		}
		setTarget(&used, Name{Kind: DatasetName, Name: d}, target)
		targets = append(targets, target)
	}

	var edits []edit
	var left []use
	var values []Name
	for _, u := range uses {
		target, ok := mapping.target(u.Name)
		if !ok {
			left = append(left, u)
			continue
		}
		text, err := u.text(target)
		if err != nil {
			return installedApp{}, err
		}
		setTarget(&used, u.Name, target)
		edits = append(edits, edit{u.start, u.end, text})
		if u.Kind == ValueName && target != u.Name.Name && !slices.Contains(values, u.Name) {
			values = append(values, u.Name)
		}
	}
	if err := checkRawStrings(app, uses, edits); err != nil {
		return installedApp{}, err
	}
	content := splice(app, edits)
	if err := m.readsBackAQL(ctx, content, uses, edits, mapping); err != nil {
		return installedApp{}, err
	}
	slices.SortFunc(values, func(a, b Name) int { return cmp.Or(cmp.Compare(a.Field, b.Field), cmp.Compare(a.Name, b.Name)) })
	a := installedApp{mapped: true, mapping: used, values: values}
	for _, u := range left {
		a.left = append(a.left, leftName{Name: u.Name, at: shifted(edits, u.start), control: u.control})
	}
	slices.Sort(targets)
	listing := listingEdits(content, slices.Compact(targets))
	for i := range a.left {
		a.left[i].at = shifted(listing, a.left[i].at)
	}
	a.content = splice(content, listing)
	if err := readsBack(app, a.content); err != nil {
		return installedApp{}, err
	}
	return a, nil
}

// target is what m maps name to, if anything.
func (m Mapping) target(name Name) (string, bool) {
	var target string
	var ok bool
	switch name.Kind {
	case DatasetName:
		target, ok = m.Datasets[name.Name]
	case ModelName:
		target, ok = m.Models[name.Name]
	case FieldName:
		target, ok = m.Fields[name.Name]
	case ValueName:
		target, ok = m.Values[name.Field][name.Name]
	}
	return target, ok
}

// setTarget adds name's target to m.
func setTarget(m *Mapping, name Name, target string) {
	set := func(section *map[string]string, key string) {
		if *section == nil {
			*section = map[string]string{}
		}
		(*section)[key] = target
	}
	switch name.Kind {
	case DatasetName:
		set(&m.Datasets, name.Name)
	case ModelName:
		set(&m.Models, name.Name)
	case FieldName:
		set(&m.Fields, name.Name)
	case ValueName:
		if m.Values == nil {
			m.Values = map[string]map[string]string{}
		}
		values := m.Values[name.Field]
		set(&values, name.Name)
		m.Values[name.Field] = values
	}
}

// checkTarget refuses a target that can't stand for name: a dataset or a
// model is a name, and a field can't be empty. A dataset's name with a space
// in it would list two in anfra-datasets.
func checkTarget(name Name, target string) error {
	switch {
	case !utf8.ValidString(target) || strings.ContainsFunc(target, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }):
		return fmt.Errorf("the %s %s can't be mapped onto %q, which has a control character or a line break", name.Kind, name.Name, target)
	case (name.Kind == DatasetName || name.Kind == ModelName) && !modelNameRe.MatchString(target):
		return fmt.Errorf("the %s %s can't be mapped onto %q, which isn't a %s's name", name.Kind, name.Name, target, name.Kind)
	case name.Kind == FieldName && strings.TrimSpace(target) == "":
		return fmt.Errorf("the field %s can't be mapped onto an empty name. Leave it unmapped instead", name.Name)
	}
	return nil
}

// modelNameRe is a dataset's or a model's name.
var modelNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// fieldNameRe is a field's name, as opposed to an AQL expression.
var fieldNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)

// text is target as it's written where u is: as AQL in a query, and escaped
// for the string it's in.
func (u use) text(target string) ([]byte, error) {
	if err := checkTarget(u.Name, target); err != nil {
		return nil, err
	}
	expression := u.Kind == FieldName && !fieldNameRe.MatchString(target)
	if expression && u.control {
		return nil, fmt.Errorf("the field %s is named by a filter or a date drill, on line %d, and those take no expression, so it can't be mapped onto %q. Map it onto a field: if none fits, add a dimension to your model, or leave it unmapped", u.Name.Name, u.line, target)
	}
	text := target
	switch {
	case expression && (u.aql || u.block):
		text = "(" + target + ")"
	case u.aql && u.Kind == ValueName:
		text = "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(target) + "'"
	}
	if !u.in.Raw {
		return jsonStringContent(text), nil
	}
	if problem := rawProblem(text); problem != "" {
		return nil, fmt.Errorf("%q, the target of the %s %s on line %d, has %s, which can't be written between backticks. Map it onto another, or write the string in the template between quotes", target, u.Kind, u.Name.Name, u.line, problem)
	}
	return []byte(text), nil
}

// rawProblem is what s has that can't be between backticks in a data script,
// or "": a backtick or ${ would end the string or be read as a fill, and
// </script or <!-- would end the script early.
func rawProblem(s string) string {
	lower := strings.ToLower(s)
	for _, p := range []struct{ text, says string }{{"`", "a backtick"}, {"${", "${"}, {"</script", "</script"}, {"<!--", "<!--"}} {
		if strings.Contains(lower, p.text) {
			return p.says
		}
	}
	return ""
}

// jsonStringContent is s in a JSON string, without its quotes. A "<" is
// escaped, so nothing can end the script or open a comment in it.
func jsonStringContent(s string) []byte {
	var b []byte
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b = append(b, '\\', byte(r))
		case r < ' ' || r == '<':
			b = fmt.Appendf(b, `\u%04x`, r)
		default:
			b = append(b, string(r)...)
		}
	}
	return b
}

// checkRawStrings refuses edits that, together, leave a raw string with what
// can't be between backticks, such as a $ written before a {.
func checkRawStrings(app []byte, uses []use, edits []edit) error {
	for _, u := range uses {
		if !u.in.Raw {
			continue
		}
		var inside []edit
		for _, e := range edits {
			if e.start >= u.in.Start && e.end <= u.in.End {
				inside = append(inside, edit{e.start - u.in.Start, e.end - u.in.Start, e.text})
			}
		}
		if problem := rawProblem(string(splice(app[u.in.Start:u.in.End], inside))); problem != "" {
			return fmt.Errorf("the string on line %d would have %s once mapped, which can't be written between backticks. Map its names onto others, or write it in the template between quotes", u.line, problem)
		}
	}
	return nil
}

// splice is content with edits, which don't overlap, made.
func splice(content []byte, edits []edit) []byte {
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(a.start, b.start) })
	var out []byte
	at := 0
	for _, e := range edits {
		out = append(append(out, content[at:e.start]...), e.text...)
		at = e.end
	}
	return append(out, content[at:]...)
}

// shifted is where offset of a file is once edits are made.
func shifted(edits []edit, offset int) int {
	moved := offset
	for _, e := range edits {
		if e.end <= offset {
			moved += len(e.text) - (e.end - e.start)
		}
	}
	return moved
}

// readsBack refuses a mapped app whose app declaration or template params block
// no longer reads, which a rewrite must never cause.
func readsBack(original, mapped []byte) error {
	if d, _ := repoformat.ReadAppDeclaration(original); d != nil {
		if _, issues := repoformat.ReadAppDeclaration(mapped); len(issues) > 0 {
			return fmt.Errorf("once mapped, its app declaration can't be read: line %d: %s", issues[0].Line, issues[0].Message)
		}
	}
	if b, _ := repoformat.ReadTemplateParams(original); b != nil {
		if _, issues := repoformat.ReadTemplateParams(mapped); len(issues) > 0 {
			return fmt.Errorf("once mapped, its template params block can't be read: line %d: %s", issues[0].Line, issues[0].Message)
		}
	}
	return nil
}

var (
	jsStringRe    = regexp.MustCompile("(?s)'(?:[^'\\\\\\n]|\\\\.)*'|\"(?:[^\"\\\\\\n]|\\\\.)*\"|`(?:[^`\\\\]|\\\\.)*`")
	modelFieldRe  = regexp.MustCompile(`\b[A-Za-z_][A-Za-z0-9_]*\.[A-Za-z_][A-Za-z0-9_]*\b`)
	datasetCodeRe = regexp.MustCompile("\\bdataset\\s*:\\s*['\"`]([^'\"`\\\\]+)['\"`]")
)

// codeNames are the template's model.field names, and datasets in
// `dataset: '…'`, that the code of app, installed from template's file, writes
// in strings, with what mapping makes of each. It reads the text of the
// scripts that run, so it can miss a name built from parts, and can't tell a
// bare name from any other word.
func codeNames(t Template, file []byte, app string, content []byte, mapping Mapping) []CodeName {
	datasets := map[string]bool{}
	for _, f := range t.Fields {
		for _, d := range f.Datasets {
			datasets[d] = true
		}
	}
	for _, d := range repoformat.AppDatasets(file) {
		datasets[d] = true
	}
	for d := range mapping.Datasets {
		datasets[d] = true
	}
	var out []CodeName
	add := func(name Name, s repoformat.AppScript, at int) {
		target, _ := mapping.target(name)
		out = append(out, CodeName{Name: name, Target: target, App: app, Line: s.Line + strings.Count(s.Source[:at], "\n")})
	}
	for _, s := range repoformat.AppScripts(content) {
		if runs, _ := s.Runs(); !runs {
			continue
		}
		for _, m := range datasetCodeRe.FindAllStringSubmatchIndex(s.Source, -1) {
			if name := s.Source[m[2]:m[3]]; datasets[name] {
				add(Name{Kind: DatasetName, Name: name}, s, m[2])
			}
		}
		for _, str := range jsStringRe.FindAllStringIndex(s.Source, -1) {
			for _, m := range modelFieldRe.FindAllStringIndex(s.Source[str[0]:str[1]], -1) {
				if name := s.Source[str[0]+m[0] : str[0]+m[1]]; isField(t, name) {
					add(Name{Kind: FieldName, Name: name}, s, str[0]+m[0])
				}
			}
		}
	}
	slices.SortStableFunc(out, func(a, b CodeName) int { return cmp.Compare(a.Line, b.Line) })
	return out
}

// isField reports whether name is one of t's fields.
func isField(t Template, name string) bool {
	if _, ok := t.Fields[name]; ok {
		return true
	}
	model, _, _ := strings.Cut(name, ".")
	return slices.Contains(t.Models, model)
}

// aqlRef is a name or a value a query's AQL reads, at its offset in the app's
// file.
type aqlRef struct {
	value bool
	at    int
	text  string
}

// readsBackAQL refuses mapped, an app once edits wrote its names, when
// anfra-node reads its queries' AQL with other names or values than the
// mapping wrote: each target where the template's name was, and every other
// name as it was. The names of an expression a field is mapped onto are the
// user's own, so they aren't compared.
func (m Mapper) readsBackAQL(ctx context.Context, mapped []byte, uses []use, edits []edit, mapping Mapping) error {
	var want, got []aqlRef
	var expressions [][2]int
	for _, u := range uses {
		if !u.aql {
			continue
		}
		at := shifted(edits, u.start)
		text, ok := mapping.target(u.Name)
		switch {
		case !ok:
			text = u.Name.Name
		case u.Kind == FieldName && !fieldNameRe.MatchString(text):
			expressions = append(expressions, [2]int{at, at + len(text) + 2})
			continue
		}
		want = append(want, aqlRef{value: u.Kind == ValueName, at: at, text: text})
	}
	decl, _ := repoformat.ReadAppDeclaration(mapped)
	if decl == nil {
		return nil
	}
	inExpression := func(at int) bool {
		return slices.ContainsFunc(expressions, func(e [2]int) bool { return at >= e[0] && at < e[1] })
	}
	for _, q := range slices.Sorted(maps.Keys(decl.Queries)) {
		span, _ := decl.Span("queries", q, "aql")
		refs, err := m.Parser.AQLReferences(ctx, anfranode.AQLReferencesRequest{AQL: decl.Queries[q].AQL, Options: &anfranode.AQLReferencesOptions{UseV2Compiler: true}})
		if err != nil {
			return fmt.Errorf("read query %s once mapped: %w", q, err)
		}
		if len(refs.Problems) > 0 {
			return fmt.Errorf("once mapped, the names query %s uses can't all be read: %s", q, refs.Problems[0].Message)
		}
		offsets := pageOffsets(mapped[span.Start:span.End])
		add := func(value bool, at anfranode.Span, text string) {
			if at := span.Start + offsets[at.Start]; !inExpression(at) {
				got = append(got, aqlRef{value: value, at: at, text: text})
			}
		}
		for _, n := range refs.Names {
			add(false, n.Span, strings.TrimPrefix(n.Model+"."+n.Name, "."))
		}
		for _, l := range refs.Literals {
			add(true, l.Span, l.Value)
		}
	}
	order := func(a, b aqlRef) int { return cmp.Compare(a.at, b.at) }
	slices.SortFunc(want, order)
	slices.SortFunc(got, order)
	if !slices.Equal(want, got) {
		return errors.New("once mapped, its queries' AQL reads other names or values than the mapping wrote, so it wasn't installed")
	}
	return nil
}
