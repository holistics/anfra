package templates

import (
	"bytes"
	"maps"
	"slices"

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
