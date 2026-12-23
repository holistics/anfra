package datasource

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/repo"
)

// The file's schema. Connection keys map straight to canal-query's dbconfig,
// and any value may refer to environment variables (reference.go):
//
//	data_sources:
//	  demo:
//	    type: postgresql
//	    connection:
//	      host: localhost
//	      port: 5432
//	      user: anfra
//	      password: ${DEMO_PASSWORD}
//	      dbname: anfra
//	    settings:
//	      statement_timeout_ms: 60000
//	      require_ssl: true
type fileSchema struct {
	DataSources map[string]fileDataSource `yaml:"data_sources"`
}

// fileDataSource is a data source as written, references unresolved.
type fileDataSource struct {
	Type       yaml.Node `yaml:"type"`
	Connection yaml.Node `yaml:"connection"`
	Settings   yaml.Node `yaml:"settings"`
}

// File is a repo's data_sources.yml, as Load read it. It is a DataSources
// whose references to variables are resolved only when a value is asked for:
// every type for Dialects, and one data source's connection and settings for
// Connection. So a variable that isn't set fails only what needs it.
type File struct {
	path    string
	sources map[string]fileDataSource
	vars    *variables
}

// Load reads the local repo's data_sources.yml, in its config dir. It checks
// what doesn't depend on a variable's value: the YAML, each data source's
// type, and how every reference is written. Variables come from the
// environment, then from the repo's .env.
func Load(local repo.Local) (*File, error) {
	path := filepath.Join(local.ConfigDir, FileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%s doesn't exist. Run `anfra init --data-sources` to create it, then fill in your database's connection", path)
		}
		return nil, err
	}

	var parsed fileSchema
	if err := yaml.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	for name, ds := range parsed.DataSources {
		if ds.Type.Kind == 0 || ds.Type.Kind == yaml.ScalarNode && (ds.Type.Value == "" || ds.Type.Tag == "!!null") {
			return nil, fmt.Errorf("data source %q in %s is missing `type`", name, path)
		}
		for _, n := range []struct {
			key  string
			node *yaml.Node
		}{{"type", &ds.Type}, {"connection", &ds.Connection}, {"settings", &ds.Settings}} {
			if err := checkReferences(n.node, n.key); err != nil {
				return nil, fmt.Errorf("data source %q in %s: %w", name, path, err)
			}
		}
	}
	if len(parsed.DataSources) == 0 {
		return nil, fmt.Errorf("%s has no data sources", path)
	}
	return &File{
		path:    path,
		sources: parsed.DataSources,
		vars:    &variables{dotEnvPath: local.DotEnvPath()},
	}, nil
}

// Names is every data source's name, sorted. It resolves nothing.
func (f *File) Names() []string {
	names := make([]string, 0, len(f.sources))
	for name := range f.sources {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Dialects is every data source's name and type, sorted by name. A type that
// refers to a variable that isn't set fails it.
func (f *File) Dialects(context.Context) ([]Dialect, error) {
	out := make([]Dialect, 0, len(f.sources))
	for _, name := range f.Names() {
		r := resolving{vars: f.vars}
		dbType, err := f.dbType(&r, name)
		if err == nil {
			err = f.unsetError(name, r.unset)
		}
		if err != nil {
			return nil, err
		}
		out = append(out, Dialect{Name: name, DBType: dbType})
	}
	return out, nil
}

// Types is every data source's type, sorted by its name. A type that can't be
// read, as when it refers to a variable that isn't set, is "".
func (f *File) Types() []string {
	types := make([]string, 0, len(f.sources))
	for _, name := range f.Names() {
		r := resolving{vars: f.vars}
		dbType, err := f.dbType(&r, name)
		if err != nil || len(r.unset) > 0 {
			dbType = ""
		}
		types = append(types, dbType)
	}
	return types
}

// Connection is DataSource's, whatever the mode: a file holds no grants.
func (f *File) Connection(_ context.Context, name string, _ DataPermMode) (DataSource, error) {
	return f.DataSource(name)
}

// DataSource is the data source named name, every reference in it resolved,
// with its connection's identity. One that refers to a variable that isn't set
// fails, naming every such variable.
func (f *File) DataSource(name string) (DataSource, error) {
	if _, ok := f.sources[name]; !ok {
		return DataSource{}, fmt.Errorf("%w: %q", ErrUnknown, name)
	}
	src := f.sources[name]
	r := resolving{vars: f.vars}
	dbType, err := f.dbType(&r, name)
	if err != nil {
		return DataSource{}, err
	}
	var connection, settings map[string]any
	if err := f.decode(&r, name, "connection", &src.Connection, &connection); err != nil {
		return DataSource{}, err
	}
	if err := f.decode(&r, name, "settings", &src.Settings, &settings); err != nil {
		return DataSource{}, err
	}
	if err := f.unsetError(name, r.unset); err != nil {
		return DataSource{}, err
	}
	identity, err := ConnectionIdentity(connection)
	if err != nil {
		return DataSource{}, fmt.Errorf("data source %q in %s: %w", name, f.path, err)
	}
	return DataSource{Name: name, DBType: dbType, Connection: connection, Settings: settings, Identity: identity}, nil
}

func (f *File) dbType(r *resolving, name string) (string, error) {
	var dbType string
	src := f.sources[name]
	if err := f.decode(r, name, "type", &src.Type, &dbType); err != nil {
		return "", err
	}
	return dbType, nil
}

// decode resolves the node at key and decodes it into out. A node left out of
// the file leaves out as it is.
func (f *File) decode(r *resolving, name, key string, n *yaml.Node, out any) error {
	if n.Kind == 0 {
		return nil
	}
	resolved, err := r.resolve(n)
	if err != nil {
		return fmt.Errorf("data source %q in %s: %w", name, f.path, err)
	}
	if len(r.unset) > 0 {
		return nil // reported once every value is resolved
	}
	if err := resolved.Decode(out); err != nil {
		return fmt.Errorf("data source %q in %s: %s: %w", name, f.path, key, err)
	}
	return nil
}

// unsetError says which variables data source name refers to that aren't
// set, if any.
func (f *File) unsetError(name string, unset []string) error {
	if len(unset) == 0 {
		return nil
	}
	verb, pronoun := "isn't", "it"
	if len(unset) > 1 {
		verb, pronoun = "aren't", "them"
	}
	return fmt.Errorf("data source %q in %s uses %s, which %s set. Set %s in anfra's environment or in %s, or give a default, as in ${%s:-value}",
		name, f.path, joinAnd(unset), verb, pronoun, f.vars.dotEnvPath, unset[0])
}

// joinAnd is names as a list in a sentence: "A", "A and B", "A, B, and C".
func joinAnd(names []string) string {
	switch len(names) {
	case 1:
		return names[0]
	case 2:
		return names[0] + " and " + names[1]
	}
	return strings.Join(names[:len(names)-1], ", ") + ", and " + names[len(names)-1]
}
