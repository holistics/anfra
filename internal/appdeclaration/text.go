package appdeclaration

import (
	"maps"
	"slices"

	"github.com/holistics/anfra/shared/repoformat"
)

// ReadText is the app a definition declares in its application/anfra-app script, read from its text
// with nothing run (repoformat.ReadAppDeclaration). It answers one of three things: nil and no
// issues for a definition with no app declaration, nil and the issues for one that isn't right, or
// the app. Its mappings are in another order than the page's, which means nothing.
func ReadText(definition []byte) (*App, []repoformat.AppIssue) {
	d, issues := repoformat.ReadAppDeclaration(definition)
	if d == nil {
		return nil, issues
	}
	return appOf(d), nil
}

// appOf is d as App.toJSON() writes the app that Anfra.loadApp() builds from it.
func appOf(d *repoformat.AppDeclaration) *App {
	a := &App{
		Name: d.Name, Title: d.Title, Timezone: d.Timezone, WeekStartDay: d.WeekStartDay,
		Queries: map[string]Query{}, Filters: map[string]Filter{}, DateDrills: map[string]DateDrill{},
	}
	if input := (AppInputDefaults{Timezone: d.Query.Default.Input.Timezone, WeekStartDay: d.Query.Default.Input.WeekStartDay}); input != (AppInputDefaults{}) {
		a.Query = &AppQuerySettings{Default: &AppQueryDefaults{Input: &input}}
	}
	if d.Guardrails.AllowPluginExploratoryQueries {
		a.Guardrails = &AppGuardrails{AllowPluginExploratoryQueries: true}
	}
	for name, q := range d.Queries {
		a.Queries[name] = Query{Dataset: q.Dataset, AQL: q.AQL, PageSize: int(q.PageSize)}
	}
	for _, name := range slices.Sorted(maps.Keys(d.Filters)) {
		f := d.Filters[name]
		a.Filters[name] = Filter{Field: f.Field, Dataset: f.Dataset, Type: f.Type, Label: f.Label}
		a.mapControl(Endpoint{FilterEndpoint, name}, f.AppliesTo)
	}
	for _, name := range slices.Sorted(maps.Keys(d.DateDrills)) {
		g := d.DateDrills[name]
		a.DateDrills[name] = DateDrill{Default: g.Default, Label: g.Label}
		a.mapControl(Endpoint{DateDrillEndpoint, name}, g.AppliesTo)
	}
	for _, from := range slices.Sorted(maps.Keys(d.CrossFilters)) {
		for _, to := range slices.Sorted(maps.Keys(d.CrossFilters[from])) {
			a.Mappings = append(a.Mappings, Mapping{
				Kind: CrossFilterMapping, ID: from + "." + to,
				From: Endpoint{QueryEndpoint, from}, To: Endpoint{QueryEndpoint, to},
			})
		}
	}
	return a
}

func (a *App) mapControl(control Endpoint, targets map[string]repoformat.AppliesTo) {
	for _, query := range slices.Sorted(maps.Keys(targets)) {
		on := targets[query]
		a.Mappings = append(a.Mappings, Mapping{
			Kind: ControlMapping, ID: control.Name + "." + query + "." + on.Field,
			From: control, To: Endpoint{QueryEndpoint, query}, Field: on.Field, Aggregation: on.Aggregation,
		})
	}
}
