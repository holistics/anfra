package appdeclaration

// DatasetDescriptor is a dataset as the SDK takes it (web/sdk's DatasetDescriptor): what a
// definition's queries and controls are checked against. A dataset and a model are named by their
// fqn, as a query names them.
type DatasetDescriptor struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Label         string         `json:"label,omitempty"`
	DataModels    []DataModel    `json:"data_models"`
	Metrics       []Metric       `json:"metrics"`
	Relationships []Relationship `json:"relationships,omitempty"`
}

// DataModel is a model as a dataset uses it.
type DataModel struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Label  string  `json:"label,omitempty"`
	Fields []Field `json:"fields"`
}

// Field is a model's field.
type Field struct {
	Name             string `json:"name"`
	Label            string `json:"label,omitempty"`
	Type             string `json:"type"`
	IsCustomMeasure  bool   `json:"is_custom_measure"`
	DefinedInDataset bool   `json:"defined_in_dataset,omitzero"`
	IsHidden         bool   `json:"is_hidden,omitzero"`
	IsParam          bool   `json:"is_param,omitzero"`
}

// Metric is a dataset's metric.
type Metric struct {
	Name  string `json:"name"`
	Label string `json:"label,omitempty"`
	Type  string `json:"type"`
}

// Relationship is a relationship between two of a dataset's models.
type Relationship struct {
	Name      string `json:"name,omitempty"`
	From      string `json:"from"`
	To        string `json:"to"`
	Type      string `json:"type"`
	Active    bool   `json:"active"`
	Direction string `json:"direction"`
}
