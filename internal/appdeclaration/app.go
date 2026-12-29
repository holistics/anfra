package appdeclaration

// App is one app of a declaration, as App.toJSON() writes it, read back for the parts calls
// are checked against. Keys it doesn't name are ignored, so a declaration from a newer SDK still
// reads; what such a key adds is then allowed nowhere, since the check knows nothing of it.
type App struct {
	Name         string               `json:"name,omitempty"`
	Title        string               `json:"title,omitempty"`
	Timezone     string               `json:"timezone,omitempty"`
	WeekStartDay string               `json:"weekStartDay,omitempty"`
	Query        *AppQuerySettings    `json:"query,omitempty"`
	Queries      map[string]Query     `json:"queries"`
	Filters      map[string]Filter    `json:"filters"`
	DateDrills   map[string]DateDrill `json:"dateDrills"`
	Mappings     []Mapping            `json:"mappings"`
	Guardrails   *AppGuardrails       `json:"guardrails,omitempty"`
}

// AppGuardrails is what an app lets a page do beyond what it declares. None of it is access control.
type AppGuardrails struct {
	AllowPluginExploratoryQueries bool `json:"allowPluginExploratoryQueries,omitempty"`
}

// AllowsExploratoryQueries reports whether queries that the app doesn't declare may be opened from it.
func (a App) AllowsExploratoryQueries() bool {
	return a.Guardrails != nil && a.Guardrails.AllowPluginExploratoryQueries
}

// AppQuerySettings is what an app's queries get when they set none.
type AppQuerySettings struct {
	Default *AppQueryDefaults `json:"default,omitempty"`
}

// AppQueryDefaults is the input and cache an app's queries get when they set none.
type AppQueryDefaults struct {
	Input *AppInputDefaults `json:"input,omitempty"`
}

// AppInputDefaults is the input an app's queries get when they set none, overriding the app's own
// time zone and week start for its queries.
type AppInputDefaults struct {
	Timezone     string `json:"timezone,omitempty"`
	WeekStartDay string `json:"weekStartDay,omitempty"`
}

// Query is a query an app declares.
type Query struct {
	Dataset  string `json:"dataset"`
	AQL      string `json:"aql"`
	PageSize int    `json:"pageSize,omitempty"`
}

// Filter is a filter control an app declares.
type Filter struct {
	Field   string `json:"field,omitempty"`
	Dataset string `json:"dataset,omitempty"`
	Type    string `json:"type,omitempty"`
	Label   string `json:"label,omitempty"`
}

// DateDrill is a date drill control an app declares.
type DateDrill struct {
	Default string `json:"default,omitempty"`
	Label   string `json:"label,omitempty"`
}

// MappingKind is what kind of edge a Mapping is.
type MappingKind string

const (
	// ControlMapping: a filter or date drill applies to a field of a query.
	ControlMapping MappingKind = "control"
	// CrossFilterMapping: rows picked in one query filter another.
	CrossFilterMapping MappingKind = "crossFilter"
)

// EndpointKind is what an end of a Mapping is.
type EndpointKind string

const (
	FilterEndpoint    EndpointKind = "filter"
	DateDrillEndpoint EndpointKind = "dateDrill"
	QueryEndpoint     EndpointKind = "query"
)

// Mapping is an edge of an app: a control mapped to a query's field, or a cross-filter between two
// queries.
type Mapping struct {
	Kind MappingKind `json:"kind"`
	ID   string      `json:"id"`
	From Endpoint    `json:"from"`
	To   Endpoint    `json:"to"`
	// Field is the query's field a control applies to, as model.field or a metric's name. Empty for
	// a cross-filter.
	Field string `json:"field,omitempty"`
	// Aggregation is applied to Field before a filter's condition, such as sum. Empty for none.
	Aggregation string `json:"aggregation,omitempty"`
}

// Endpoint is an end of a Mapping: a control or a query, by name.
type Endpoint struct {
	Kind EndpointKind `json:"kind"`
	Name string       `json:"name"`
}

// Defaults is the time zone and week start the app's queries send: its query.default.input's,
// else its own. Empty for one it sets neither way, which a page then leaves out.
func (a App) Defaults() (timezone, weekStartDay string) {
	timezone, weekStartDay = a.Timezone, a.WeekStartDay
	if a.Query != nil && a.Query.Default != nil && a.Query.Default.Input != nil {
		if in := a.Query.Default.Input; in.Timezone != "" {
			timezone = in.Timezone
		}
		if in := a.Query.Default.Input; in.WeekStartDay != "" {
			weekStartDay = in.WeekStartDay
		}
	}
	return timezone, weekStartDay
}
