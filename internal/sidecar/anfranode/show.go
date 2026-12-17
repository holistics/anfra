package anfranode

import (
	"context"
	"encoding/json/jsontext"
	"fmt"
	"reflect"

	"github.com/danielgtaylor/huma/v2"

	"github.com/holistics/anfra/shared/jsonkit"
)

// ShowRequest mirrors the sidecar's aml.show params: what to show, as the
// semantic catalog identifies it, an entity type and its fqn; both empty for
// the repo. DataSources are what compiling a dataset resolves its dialect from.
// Detail is how much of each object to show: empty for full. Digests asks for
// ShowRepo.Digests too, for the repo at the index detail.
type ShowRequest struct {
	RepoRef
	DataSources map[string]CompileDataSource `json:"dataSources"`
	Type        string                       `json:"type,omitempty"`
	Fqn         string                       `json:"fqn,omitempty"`
	Detail      string                       `json:"detail,omitempty"`
	Digests     bool                         `json:"digests,omitempty"`
}

// The details aml.show takes: how much of each object it shows.
const (
	// ShowFull shows each object's interface: a dataset's models, fields and
	// metrics.
	ShowFull = "full"
	// ShowIndex shows only who each object is and where it's defined, and for
	// the repo, its models too.
	ShowIndex = "index"
)

// ShowResult is aml.show's answer, which the core API passes through: the
// object shown, and what is wrong in the repo for it.
type ShowResult struct {
	Object      ShowObject     `json:"object"`
	Diagnostics []CompileError `json:"diagnostics" doc:"the problems in the repo that affect what is shown, such as files that don't compile, a dataset's data source that isn't configured, or a dataset that can't be shown in full. Empty when what is shown is complete."`
}

// ShowObject is one object of the repo, tagged by its kind: the repo, or a
// dataset. Exactly one of its fields is set. More kinds come (a model, a
// field, a metric), so a client must accept a kind it does not know.
type ShowObject struct {
	Repo    *ShowRepo
	Dataset *ShowDataset
}

// MarshalJSONTo encodes the object set, within the encoder it is in, so the
// encoder's options reach inside it (httpkit.JSONOptions).
func (o ShowObject) MarshalJSONTo(enc *jsontext.Encoder) error {
	switch {
	case o.Repo != nil:
		return jsonkit.MarshalEncode(enc, o.Repo)
	case o.Dataset != nil:
		return jsonkit.MarshalEncode(enc, o.Dataset)
	}
	return fmt.Errorf("anfranode: a ShowObject with nothing set")
}

func (o *ShowObject) UnmarshalJSON(b []byte) error {
	var tag struct {
		Kind string `json:"kind"`
	}
	if err := jsonkit.Unmarshal(b, &tag); err != nil {
		return err
	}
	switch tag.Kind {
	case "repo":
		o.Repo = &ShowRepo{}
		return jsonkit.Unmarshal(b, o.Repo)
	case "dataset":
		o.Dataset = &ShowDataset{}
		return jsonkit.Unmarshal(b, o.Dataset)
	}
	return fmt.Errorf("anfranode: aml.show answered an object of kind %q, which this anfra does not know", tag.Kind)
}

// Schema publishes the union, discriminated by kind.
func (ShowObject) Schema(r huma.Registry) *huma.Schema {
	repo := r.Schema(reflect.TypeFor[ShowRepo](), true, "")
	dataset := r.Schema(reflect.TypeFor[ShowDataset](), true, "")
	return &huma.Schema{
		Description: "the object shown, by kind; a client must accept a kind it does not know",
		OneOf:       []*huma.Schema{repo, dataset},
		Discriminator: &huma.Discriminator{PropertyName: "kind", Mapping: map[string]string{
			"repo": repo.Ref, "dataset": dataset.Ref,
		}},
	}
}

// ShowRepo is the repo: the datasets it offers, each in full, or in outline
// when it cannot be shown in full (a diagnostic says why). At the index
// detail, each dataset and model only by who it is and where it's defined.
type ShowRepo struct {
	Kind     string           `json:"kind" enum:"repo"`
	Datasets []ShowDataset    `json:"datasets" doc:"the repo's datasets, each in full, or in outline (without its models and metrics) when the dataset can't be shown in full. A diagnostic then says why. At the index detail, each has only its kind, fqn, name and location."`
	Models   []ShowIndexEntry `json:"models,omitempty" doc:"the repo's models, each with its fqn, name and location, sorted by fqn. Only at the index detail."`
	Digests  *ShowDigests     `json:"digests,omitempty" doc:"what tells two revisions of the repo apart. Present only when asked for, and a server that limits what its callers see leaves it out."`
}

// ShowDigests is what tells two revisions of a repo apart without reading
// their files.
//
// What the repo's AML says is divided between Resources and Files. A resource is
// an object whose changes are told apart from the rest of its file: for now,
// only a dataset. Everything else, such as a model or a constant, counts as its
// file's. Files that aren't AML aren't covered.
//
// A host must not show it to a caller who may see only part of the repo: even
// a digest of SQL confirms a guess of it.
type ShowDigests struct {
	Version   string                `json:"version" doc:"how the digests were computed. Digests of different versions can't be compared."`
	Resources []ShowResourceDigests `json:"resources" doc:"each resource's digests, sorted by id. For now, only datasets have their own."`
	Files     []ShowFileDigest      `json:"files" doc:"each AML file that says anything besides its resources, such as a model or a constant, sorted by path"`
}

// ShowResourceDigests is what tells two versions of a resource apart, in two
// ways. Contents change when its own text does. RuntimeDeps change when what it
// reads does, even if the edit was elsewhere: a new table in a model changes
// the Usage of the data source in each dataset that uses the model, and none of
// their Contents.
type ShowResourceDigests struct {
	Kind        string            `json:"kind" doc:"what it is. For now, always dataset, but a client must accept a kind it does not know."`
	ID          string            `json:"id" doc:"its id within its kind: a dataset's fully qualified name"`
	Path        string            `json:"path" doc:"the file that defines it, relative to the repo's root"`
	Contents    map[string]string `json:"contents" doc:"a digest of each part of what it says, by the part's name. A dataset's are its own properties, as AML names them: label, description, ai_context, models, relationships, metric (all of its metrics), dimension (all of its dimensions, without their SQL), and data_source_name. Besides those, sql is the SQL written in its dimensions, and rest is everything no other part covers. A part it has nothing of is absent. A client must accept a part it does not know."`
	RuntimeDeps []ShowRuntimeDep  `json:"runtimeDeps" doc:"what it reads data from when a query runs, by what each name resolves to. For now, only a dataset's data source. It can change while the contents don't, such as when a constant it names changes."`
}

// ShowRuntimeDep is something a resource reads data from.
type ShowRuntimeDep struct {
	Kind  string `json:"kind" doc:"what it is, such as data_source"`
	ID    string `json:"id" doc:"its id within its kind: a data source's name, whether or not it's configured"`
	Usage string `json:"usage,omitempty" doc:"a digest of how the resource uses it, and not of what it is. For a dataset's data source, that's everything the dataset compiles to, with its models, constants, and functions filled in, and the dataset's rest. So it changes whenever the SQL of some query on the dataset could. It leaves out labels, descriptions, and formats that no query uses. Absent when it can't be told, which a client must take as a change."`
}

// ShowFileDigest is the digest of what an AML file says besides its resources.
type ShowFileDigest struct {
	Path string `json:"path" doc:"the file, relative to the repo's root"`
	Rest string `json:"rest" doc:"the digest of everything in the file outside its resources"`
}

// ShowIndexEntry is an object at the index detail: who it is, and where it's
// defined.
type ShowIndexEntry struct {
	Kind     string       `json:"kind" enum:"model"`
	Fqn      string       `json:"fqn" doc:"its fully qualified name"`
	Name     string       `json:"name"`
	Location ShowLocation `json:"location"`
}

// ShowLocation is where an object is defined in the repo.
type ShowLocation struct {
	File string `json:"file" doc:"the file that defines it, relative to the repo's root, such as models/orders.model.aml"`
}

// ShowDataset is a dataset: in outline, who it is; in full, also its models
// and metrics; at the index detail, only who it is and where it's defined. Its
// interface, not its implementation: what a caller needs to
// write a query against it or read a query's result, nothing of how it is
// built.
type ShowDataset struct {
	Kind          string             `json:"kind" enum:"dataset"`
	Fqn           string             `json:"fqn" doc:"the dataset's fully qualified name, as AQL and the catalog name it"`
	Name          string             `json:"name"`
	Label         string             `json:"label,omitempty"`
	Description   string             `json:"description,omitempty"`
	Tags          []ShowTag          `json:"tags,omitempty" doc:"its @tags, in the order the AML writes them. Absent when it has none."`
	Location      *ShowLocation      `json:"location,omitempty" doc:"where it's defined"`
	Models        []ShowModel        `json:"models,omitempty" doc:"the models the dataset uses. Absent when the dataset is shown in outline, or at the index detail."`
	Metrics       []ShowField        `json:"metrics,omitempty" doc:"the dataset's metrics. Absent when the dataset is shown in outline, or at the index detail."`
	Relationships []ShowRelationship `json:"relationships,omitempty" doc:"the relationships between its models. Absent if the dataset failed to load, or at the index detail."`
	Permissions   *ShowPermissions   `json:"permissions,omitempty" doc:"what the caller may do with the dataset, when it's less than everything. Absent means everything: core never sets it, and a host sets it when it shows the dataset cut down for a caller."`
}

// ShowPermissions is what a caller may do with a dataset shown to them, as hints for what to offer:
// the server checks each request itself.
type ShowPermissions struct {
	Read     string `json:"read,omitempty" enum:"full,partial,none" doc:"partial: the dataset holds only the models, fields and metrics the caller's Data App names, and no relationships, so a field it lacks may still exist. none: the caller may not see what the dataset holds, so only its name is here. Absent means full."`
	CanQuery *bool  `json:"can_query,omitempty" doc:"false: the caller can't query the dataset, so any query on it fails. Absent means true."`
}

// ShowRelationship is a relationship between two of a dataset's models: the
// field of one that joins to the field of the other.
type ShowRelationship struct {
	Name      string `json:"name,omitempty" doc:"its name, if the AML gives one"`
	From      string `json:"from" doc:"one side's field, as <model fqn>.<field>"`
	To        string `json:"to" doc:"the other side's field, as <model fqn>.<field>"`
	Type      string `json:"type" enum:"one_to_one,many_to_one,range,many_to_many" doc:"its cardinality, from side first"`
	Active    bool   `json:"active" doc:"whether queries join through it by default"`
	Direction string `json:"direction" enum:"one_way,two_way" doc:"which way filters pass through it"`
}

// ShowModel is a model as a dataset uses it, with the fields AQL can
// reference on it.
type ShowModel struct {
	Fqn         string      `json:"fqn" doc:"the model's fully qualified name: what AQL writes before a field"`
	Name        string      `json:"name"`
	Label       string      `json:"label,omitempty"`
	Description string      `json:"description,omitempty"`
	Tags        []ShowTag   `json:"tags,omitempty" doc:"its @tags, in the order the AML writes them. Absent when it has none."`
	Fields      []ShowField `json:"fields"`
}

// ShowField is a field or a metric.
type ShowField struct {
	Fqn              string `json:"fqn" doc:"the catalog's identity: <model fqn>.<name>, or <dataset fqn>.<name> for a dataset-level field or a metric"`
	Name             string `json:"name" doc:"the field's or metric's name. AQL writes a field as <model fqn>.<name>, and a metric by its name alone."`
	Label            string `json:"label,omitempty"`
	Description      string `json:"description,omitempty"`
	Role             string `json:"role" enum:"dimension,measure,param,metric"`
	Type             string `json:"type" doc:"the field's semantic type, such as number, text, date, datetime, or truefalse"`
	Aggregation      string `json:"aggregation,omitempty" doc:"a measure's aggregation, such as sum or count distinct; custom for a custom one"`
	Hidden           bool   `json:"hidden"`
	Format           any    `json:"format,omitzero" doc:"how a value displays, as the AML declares it"`
	Definition       string `json:"definition,omitempty" doc:"the definition of a field or metric written in AQL"`
	DefinedInDataset bool   `json:"definedInDataset,omitzero" doc:"a dimension the dataset declares on one of its models"`
}

// ShowTag is a @tag on a dataset or a model. A Tag that declares the name
// gives its color and description.
type ShowTag struct {
	Name        string `json:"name" doc:"the tag's name, as the AML writes it"`
	Color       string `json:"color,omitempty" doc:"its color, as the Tag that declares it gives it. Absent when no Tag declares it, or the Tag gives none."`
	Description string `json:"description,omitempty" doc:"its description, as the Tag that declares it gives it. Absent when no Tag declares it, or the Tag gives none."`
}

// ShowAML shows an object of the repo, read from its compiled AML.
func (c *Client) ShowAML(ctx context.Context, req ShowRequest) (ShowResult, error) {
	var res ShowResult
	if err := req.RepoRef.check(); err != nil {
		return res, err
	}
	err := c.Call(ctx, "aml.show", req, &res)
	return res, err
}
