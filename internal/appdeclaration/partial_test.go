package appdeclaration_test

import (
	"slices"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// A dataset cut down for a reader of the apps keeps only what their filters and control mappings
// name, with nothing of how it's defined, and is marked so.
func TestAPartialDatasetKeepsWhatTheAppsName(t *testing.T) {
	sales := anfranode.ShowDataset{
		Kind: "dataset", Fqn: "sales", Name: "sales", Label: "Sales", Description: "the org's sales",
		Models: []anfranode.ShowModel{
			{Fqn: "users", Name: "users", Label: "Users", Description: "who bought", Fields: []anfranode.ShowField{
				{Fqn: "users.region", Name: "region", Label: "Region", Role: "dimension", Type: "text", Description: "where", Definition: "{{ #SOURCE.region }}"},
				{Fqn: "users.salary", Name: "salary", Role: "dimension", Type: "number"},
			}},
			{Fqn: "orders", Name: "orders", Fields: []anfranode.ShowField{
				{Fqn: "orders.created_at", Name: "created_at", Role: "dimension", Type: "datetime"},
				{Fqn: "orders.amount", Name: "amount", Role: "dimension", Type: "number"},
			}},
			{Fqn: "secrets", Name: "secrets", Fields: []anfranode.ShowField{{Fqn: "secrets.key", Name: "key", Type: "text"}}},
		},
		Metrics:       []anfranode.ShowField{{Fqn: "sales.revenue", Name: "revenue", Role: "metric", Type: "number", Definition: "sum(orders.amount)"}, {Fqn: "sales.margin", Name: "margin", Role: "metric", Type: "number"}},
		Relationships: []anfranode.ShowRelationship{{From: "orders.user_id", To: "users.id"}},
	}
	app := appdeclaration.App{
		Queries: map[string]appdeclaration.Query{"revenue": {Dataset: "sales", AQL: "explore { dimensions { secret: secrets.key } }"}},
		Filters: map[string]appdeclaration.Filter{"region": {Dataset: "sales", Field: "users.region"}, "dates": {Type: "date"}},
		Mappings: []appdeclaration.Mapping{
			{Kind: appdeclaration.ControlMapping, From: appdeclaration.Endpoint{Kind: appdeclaration.FilterEndpoint, Name: "dates"}, To: appdeclaration.Endpoint{Kind: appdeclaration.QueryEndpoint, Name: "revenue"}, Field: "orders.created_at"},
			{Kind: appdeclaration.ControlMapping, From: appdeclaration.Endpoint{Kind: appdeclaration.FilterEndpoint, Name: "big"}, To: appdeclaration.Endpoint{Kind: appdeclaration.QueryEndpoint, Name: "revenue"}, Field: "revenue"},
		},
	}

	cut, ok := appdeclaration.PartialDataset([]appdeclaration.App{app}, sales)
	if !ok {
		t.Fatal("not shown, though the app's query uses it")
	}
	if cut.Fqn != "sales" || cut.Label != "Sales" || cut.Description != "" || cut.Relationships != nil {
		t.Errorf("dataset: %+v", cut)
	}
	var fields []string
	for _, m := range cut.Models {
		if m.Description != "" {
			t.Errorf("model %s keeps its description", m.Fqn)
		}
		for _, f := range m.Fields {
			fields = append(fields, f.Fqn)
			if f.Description != "" || f.Definition != "" {
				t.Errorf("field %s keeps how it's defined: %+v", f.Fqn, f)
			}
		}
	}
	for _, m := range cut.Metrics {
		fields = append(fields, m.Fqn)
		if m.Definition != "" {
			t.Errorf("metric %s keeps its definition", m.Fqn)
		}
	}
	if want := []string{"users.region", "orders.created_at", "sales.revenue"}; !slices.Equal(fields, want) {
		t.Errorf("fields: got %v, want %v (a field used only in AQL isn't kept)", fields, want)
	}
	if p := cut.Permissions; p == nil || p.Read != "partial" || p.CanQuery == nil || *p.CanQuery {
		t.Errorf("permissions: %+v", p)
	}

	failed := anfranode.ShowDataset{Kind: "dataset", Fqn: "sales", Name: "sales", Label: "Sales"}
	if _, ok := appdeclaration.PartialDataset([]appdeclaration.App{app}, failed); ok {
		t.Error("shown a dataset that failed to compile, which core answers without models")
	}
	if _, ok := appdeclaration.PartialDataset([]appdeclaration.App{app}, anfranode.ShowDataset{Fqn: "hr", Models: sales.Models}); ok {
		t.Error("shown a dataset no query or filter of the app uses")
	}
}
