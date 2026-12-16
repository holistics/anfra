package appdeclaration

import (
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// PartialDataset is d as apps name it, for a reader who may run the apps' queries without querying d
// themselves: its name and label, and of its models and metrics only the fields and metrics the
// apps' filters and control mappings name, each with its label, role, type and format. Nothing
// else is kept: no description, definition, tag or relationship. It's marked partial, and not for
// queries of the reader's own. ok is false when none of the apps' queries or filters uses d, so the
// reader gets none of it, or when d failed to compile.
//
// A page looks up each filter's field in its dataset's descriptor as it declares the filter, to
// check the field exists and to infer the filter's type, and again to ask for its suggestions; so
// those are kept. A field the apps use only in a query's AQL isn't kept: the page sends the AQL as
// written, and the result's columns carry their own labels and types.
func PartialDataset(apps []App, d anfranode.ShowDataset) (cut anfranode.ShowDataset, ok bool) {
	// A dataset without models means it failed to compile. Don't mark it partial, so the SDK can
	// tell missing models from a failed compile apart from missing models in a partial dataset.
	if d.Models == nil {
		return anfranode.ShowDataset{}, false
	}
	named := map[string]bool{}
	for _, a := range apps {
		for _, q := range a.Queries {
			ok = ok || q.Dataset == d.Fqn
		}
		for _, f := range a.Filters {
			if f.Dataset == d.Fqn && f.Field != "" {
				ok = true
				named[f.Field] = true
			}
		}
		for _, m := range a.Mappings {
			if m.Kind != ControlMapping || m.To.Kind != QueryEndpoint || m.Field == "" {
				continue
			}
			if q, found := a.Queries[m.To.Name]; found && q.Dataset == d.Fqn {
				named[m.Field] = true
			}
		}
	}
	if !ok {
		return anfranode.ShowDataset{}, false
	}

	cut = anfranode.ShowDataset{Kind: d.Kind, Fqn: d.Fqn, Name: d.Name, Label: d.Label}
	for _, m := range d.Models {
		var fields []anfranode.ShowField
		for _, f := range m.Fields {
			if named[m.Fqn+"."+f.Name] {
				fields = append(fields, outline(f))
			}
		}
		if len(fields) > 0 {
			cut.Models = append(cut.Models, anfranode.ShowModel{Fqn: m.Fqn, Name: m.Name, Label: m.Label, Fields: fields})
		}
	}
	for _, metric := range d.Metrics {
		if named[metric.Name] && !strings.Contains(metric.Name, ".") {
			cut.Metrics = append(cut.Metrics, outline(metric))
		}
	}
	no := false
	cut.Permissions = &anfranode.ShowPermissions{Read: "partial", CanQuery: &no}
	return cut, true
}

// outline is f with what a page needs to use it, and none of how it's defined.
func outline(f anfranode.ShowField) anfranode.ShowField {
	return anfranode.ShowField{Fqn: f.Fqn, Name: f.Name, Label: f.Label, Role: f.Role, Type: f.Type, Hidden: f.Hidden, Format: f.Format}
}
