package appdeclaration

import (
	"context"
	"errors"
	"fmt"

	"github.com/holistics/anfra/internal/aml"
	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// DatasetsOf are the datasets of the repo cc acts on, as a Data App is provisioned with them: each
// that show can show in full, as the SDK's toDescriptor builds it from show
// (web/sdk/src/api/datasets.ts). It needs anfra-node, as show does.
func DatasetsOf(ctx context.Context, cc command.CommandContext) (map[string]DatasetDescriptor, error) {
	if err := command.RequireSidecars(cc, command.Sidecars{Node: true}); err != nil {
		return nil, err
	}
	sources, err := cc.ResolveDataSources()
	if err != nil {
		return nil, err
	}
	shown, err := aml.Show(ctx, cc.Clients.Node, cc.Repo, sources, "", "")
	if err != nil {
		return nil, fmt.Errorf("show the repo's datasets: %w", err)
	}
	if shown.Object.Repo == nil {
		return nil, errors.New("show answered a dataset, not the repo")
	}
	datasets := map[string]DatasetDescriptor{}
	for _, d := range shown.Object.Repo.Datasets {
		if d.Models != nil {
			datasets[d.Fqn] = descriptorOf(d)
		}
	}
	return datasets, nil
}

func descriptorOf(d anfranode.ShowDataset) DatasetDescriptor {
	out := DatasetDescriptor{ID: d.Fqn, Name: d.Fqn, Label: d.Label, DataModels: []DataModel{}, Metrics: []Metric{}}
	for _, m := range d.Models {
		model := DataModel{ID: m.Fqn, Name: m.Fqn, Label: m.Label, Fields: []Field{}}
		for _, f := range m.Fields {
			model.Fields = append(model.Fields, Field{
				Name: f.Name, Label: f.Label, Type: f.Type,
				IsCustomMeasure: f.Role == "measure", DefinedInDataset: f.DefinedInDataset,
				IsHidden: f.Hidden, IsParam: f.Role == "param",
			})
		}
		out.DataModels = append(out.DataModels, model)
	}
	for _, m := range d.Metrics {
		out.Metrics = append(out.Metrics, Metric{Name: m.Name, Label: m.Label, Type: m.Type})
	}
	for _, r := range d.Relationships {
		out.Relationships = append(out.Relationships, Relationship{
			Name: r.Name, From: r.From, To: r.To, Type: r.Type, Active: r.Active, Direction: r.Direction,
		})
	}
	return out
}
