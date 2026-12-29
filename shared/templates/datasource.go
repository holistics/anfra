package templates

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"path"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// DataSource is a data source as data_sources.yml writes it.
type DataSource struct {
	Name string
	// Entry is the YAML under its name, with keys in order of name, so two
	// entries that say the same have the same bytes.
	Entry []byte
}

// ParseDataSources reads the data sources of a data_sources.yml, or of its
// .example, in order of name.
func ParseDataSources(content []byte) ([]DataSource, error) {
	var file struct {
		DataSources map[string]any `yaml:"data_sources"`
	}
	if err := yaml.Unmarshal(content, &file); err != nil {
		return nil, err
	}
	sources := make([]DataSource, 0, len(file.DataSources))
	for _, name := range slices.Sorted(maps.Keys(file.DataSources)) {
		var b bytes.Buffer
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		if err := enc.Encode(file.DataSources[name]); err != nil {
			return nil, err
		}
		_ = enc.Close()
		sources = append(sources, DataSource{Name: name, Entry: b.Bytes()})
	}
	return sources, nil
}

// dataSourceLines are the lines of a data_sources.yml its data sources start
// at, by name. A data source that can't be found is left out.
func dataSourceLines(content []byte) map[string]int {
	lines := map[string]int{}
	var doc yaml.Node
	if yaml.Unmarshal(content, &doc) != nil || len(doc.Content) == 0 {
		return lines
	}
	top := doc.Content[0]
	for i := 0; i+1 < len(top.Content); i += 2 {
		if top.Content[i].Value != "data_sources" {
			continue
		}
		sources := top.Content[i+1]
		for j := 0; j+1 < len(sources.Content); j += 2 {
			lines[sources.Content[j].Value] = sources.Content[j].Line
		}
	}
	return lines
}

// AddDataSources is content, a data_sources.yml or its .example, with
// sources added at the end of its data sources. The rest of it, comments
// included, keeps its bytes.
func AddDataSources(content []byte, sources []DataSource) ([]byte, error) {
	if len(sources) == 0 {
		return content, nil
	}
	lines := strings.SplitAfter(string(content), "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > 0 && !strings.HasSuffix(lines[len(lines)-1], "\n") {
		lines[len(lines)-1] += "\n"
	}
	start, end, indent := dataSourcesBlock(lines)
	if indent == "" {
		indent = "  "
	}
	var added []string
	for _, ds := range sources {
		added = append(added, indent+ds.Name+":\n")
		for _, l := range strings.SplitAfter(strings.TrimSuffix(string(ds.Entry), "\n"), "\n") {
			added = append(added, indent+indent+strings.TrimSuffix(l, "\n")+"\n")
		}
	}
	switch {
	case start < 0:
		lines = append(append(lines, "data_sources:\n"), added...)
	default:
		lines[start] = "data_sources:\n"
		lines = slices.Insert(lines, end, added...)
	}
	out := []byte(strings.Join(lines, ""))
	before, err := ParseDataSources(content)
	if err != nil {
		return nil, err
	}
	if err := checkEdited(out, slices.Concat(before, sources)); err != nil {
		return nil, err
	}
	return out, nil
}

// checkEdited fails unless content, an edited data_sources.yml, holds exactly
// want: an edit by lines can lose what a file writes in flow style, as
// data_sources: {warehouse: {...}}.
func checkEdited(content []byte, want []DataSource) error {
	got, err := ParseDataSources(content)
	if err != nil {
		return err
	}
	slices.SortFunc(want, func(a, b DataSource) int { return strings.Compare(a.Name, b.Name) })
	if !slices.EqualFunc(got, want, func(a, b DataSource) bool { return a.Name == b.Name && bytes.Equal(a.Entry, b.Entry) }) {
		return errors.New("its data sources can't be changed line by line without changing others: write each data source on lines of its own, under data_sources:")
	}
	return nil
}

// RemoveDataSourcesOf is content, a data_sources.yml or its .example,
// without the data sources whose connection's path is one of files, and
// their names. The rest of it keeps its bytes.
func RemoveDataSourcesOf(content []byte, files []string) ([]byte, []string, error) {
	sources, err := ParseDataSources(content)
	if err != nil {
		return nil, nil, err
	}
	var names []string
	for _, ds := range sources {
		if file := dataSourcePath(ds); file != "" && slices.Contains(files, file) {
			names = append(names, ds.Name)
		}
	}
	if len(names) == 0 {
		return content, nil, nil
	}
	lines := strings.SplitAfter(string(content), "\n")
	start, end, indent := dataSourcesBlock(lines)
	var kept []string
	kept = append(kept, lines[:start+1]...)
	removing := false
	for _, l := range lines[start+1 : end] {
		if key, ok := strings.CutPrefix(l, indent); ok && key != "" && key[0] != ' ' && key[0] != '#' && key[0] != '\n' {
			name, _, _ := strings.Cut(key, ":")
			removing = slices.Contains(names, strings.TrimSpace(name))
		}
		if !removing {
			kept = append(kept, l)
		}
	}
	kept = append(kept, lines[end:]...)
	out := []byte(strings.Join(kept, ""))
	left := slices.DeleteFunc(sources, func(ds DataSource) bool { return slices.Contains(names, ds.Name) })
	if err := checkEdited(out, left); err != nil {
		return nil, nil, err
	}
	return out, names, nil
}

// dataSourcePath is the file ds's connection.path names, before its ?, and
// cleaned, so ./data/x.duckdb is data/x.duckdb, or "" when it names none.
func dataSourcePath(ds DataSource) string {
	var entry struct {
		Connection struct {
			Path string `yaml:"path"`
		} `yaml:"connection"`
	}
	if yaml.Unmarshal(ds.Entry, &entry) != nil {
		return ""
	}
	file, _, _ := strings.Cut(entry.Connection.Path, "?")
	if file == "" {
		return ""
	}
	return path.Clean(file)
}

// dataSourcesBlock finds the top-level data_sources key among lines: its
// line, the line after its block, and the indent of the names in it. start
// is -1 when there is none.
func dataSourcesBlock(lines []string) (start, end int, indent string) {
	start = slices.IndexFunc(lines, func(l string) bool { return strings.HasPrefix(l, "data_sources:") })
	if start < 0 {
		return -1, len(lines), ""
	}
	end = len(lines)
	for i := start + 1; i < len(lines); i++ {
		l := lines[i]
		trimmed := strings.TrimLeft(l, " ")
		if trimmed == "" || trimmed == "\n" || trimmed[0] == '#' {
			continue
		}
		if trimmed == l {
			end = i
			break
		}
		if indent == "" {
			indent = l[:len(l)-len(trimmed)]
		}
	}
	for end > start+1 && strings.TrimSpace(lines[end-1]) == "" {
		end--
	}
	return start, end, indent
}

// dataSourceProblems is what keeps ds, a data source of t, from being added
// to a user's repo. It fails closed: a template's data source has a plain name
// and only a type, duckdb, and a connection path, which opens a .duckdb file of
// t directly under example-data/ with exactly the query anfra init's sample
// source has. DuckDB reads its options' names in any case, so any other query
// could turn an option back on.
func dataSourceProblems(t Template, ds DataSource) []string {
	if !modelNameRe.MatchString(ds.Name) {
		return []string{fmt.Sprintf("the data source %q isn't a name: a template's data source is named with letters, digits and _", ds.Name)}
	}
	var entry struct {
		Type       string `yaml:"type"`
		Connection struct {
			Path string `yaml:"path"`
		} `yaml:"connection"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(ds.Entry))
	dec.KnownFields(true)
	if err := dec.Decode(&entry); err != nil {
		return []string{fmt.Sprintf("the data source %s has more than a type and a connection path, or doesn't read: %v", ds.Name, err)}
	}
	if entry.Type != "duckdb" {
		return []string{fmt.Sprintf("the data source %s is %q: a template's data is DuckDB", ds.Name, entry.Type)}
	}
	if strings.Contains(entry.Connection.Path, "$") {
		return []string{fmt.Sprintf("the data source %s's path reads a variable: a template's data source names its file as it is", ds.Name)}
	}
	var out []string
	file, query, _ := strings.Cut(entry.Connection.Path, "?")
	if !strings.HasPrefix(file, dataDir) || path.Clean(file) != file || !data(file) {
		out = append(out, fmt.Sprintf("the data source %s opens %s: a template's data is a .duckdb file directly under example-data/", ds.Name, file))
	} else if _, ok := t.Files[file]; !ok {
		out = append(out, fmt.Sprintf("the data source %s opens %s, which the template doesn't have", ds.Name, file))
	}
	options := strings.Split(query, "&")
	slices.Sort(options)
	if !slices.Equal(options, []string{"access_mode=read_only", "enable_external_access=false"}) {
		out = append(out, fmt.Sprintf("the data source %s must open its file read-only with no access outside it: end its path with ?access_mode=read_only&enable_external_access=false and nothing else", ds.Name))
	}
	return out
}
