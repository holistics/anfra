package repoformat

import (
	"encoding/json/jsontext"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/querycache"
	"github.com/holistics/anfra/shared/jsonkit"
)

// appDeclarationScript is the <script> a definition writes its app declaration in.
var appDeclarationScript = dataScript{
	scriptType:  "application/anfra-app",
	name:        "app declaration",
	emptyAdvice: `Declare the app's queries in it, such as { "queries": { … } }`,
	fillAdvice:  "Write the value out, or make it a control",
}

// AppDeclaration is what a Data App definition declares in its application/anfra-app script: its
// queries, controls and mappings, read as text. The SDK reads the same script in the page, with
// Anfra.loadApp() (web/sdk/src/app/loadApp.ts), and takes the same keys.
type AppDeclaration struct {
	Name         string                              `json:"name"`
	Title        string                              `json:"title"`
	Timezone     string                              `json:"timezone"`
	WeekStartDay string                              `json:"weekStartDay"`
	Query        AppQuerySettings                    `json:"query"`
	Queries      map[string]AppQuery                 `json:"queries"`
	Filters      map[string]AppFilter                `json:"filters"`
	DateDrills   map[string]AppDateDrill             `json:"dateDrills"`
	CrossFilters map[string]map[string]AllDimensions `json:"crossFilters"`
	Guardrails   AppGuardrails                       `json:"guardrails"`

	*scriptValues `json:"-"`
}

// AppGuardrails is what an app lets a page do beyond what it declares. None of it is access control.
type AppGuardrails struct {
	// AllowPluginExploratoryQueries lets the host's plugins run queries the app doesn't declare, such
	// as the rows behind a chart's point.
	AllowPluginExploratoryQueries bool `json:"allowPluginExploratoryQueries"`
}

// AppQuerySettings is what the app's queries get when they set none.
type AppQuerySettings struct {
	Default struct {
		Input struct {
			Timezone     string `json:"timezone"`
			WeekStartDay string `json:"weekStartDay"`
		} `json:"input"`
		Cache AppQueryCache `json:"cache"`
	} `json:"default"`
}

// AppQueryCache is how a query uses the query cache.
type AppQueryCache struct {
	Duration string `json:"duration"`
}

// AppQuery is a query an app declares. PageSize is 0 for one that isn't paged.
type AppQuery struct {
	Dataset  string        `json:"dataset"`
	AQL      string        `json:"aql"`
	PageSize PageSize      `json:"pageSize"`
	Cache    AppQueryCache `json:"cache"`
}

// AppFilter is a filter an app declares, and the queries it applies to, by name.
type AppFilter struct {
	Dataset          string               `json:"dataset"`
	Field            string               `json:"field"`
	Type             string               `json:"type"`
	Label            string               `json:"label"`
	Default          *AppCondition        `json:"default"`
	SuggestedOptions []AppSuggestedOption `json:"suggestedOptions"`
	AppliesTo        map[string]AppliesTo `json:"appliesTo"`
}

// AppCondition is the condition a filter starts with.
type AppCondition struct {
	Operator string           `json:"operator"`
	Values   []ConditionValue `json:"values"`
	Modifier string           `json:"modifier"`
}

// AppSuggestedOption is a value a filter offers its readers.
type AppSuggestedOption struct {
	Value ConditionValue `json:"value"`
}

// AppDateDrill is a date drill an app declares, and the queries it applies to, by name.
type AppDateDrill struct {
	Default   string               `json:"default"`
	Label     string               `json:"label"`
	AppliesTo map[string]AppliesTo `json:"appliesTo"`
}

// AppliesTo is the field of a query that a control applies to, and for a filter, the aggregation
// of it: "orders.amount", or { "field": "orders.amount", "aggregation": "sum" }.
type AppliesTo struct {
	Field       string `json:"field"`
	Aggregation string `json:"aggregation"`
}

// AllDimensions is a cross-filter's value, true: every dimension its source query shows filters
// its target. A list of columns is kept for limiting it to some, and refused until something
// enforces that.
type AllDimensions struct{}

// ConditionValue is a value of a condition: a string, a number or a boolean.
type ConditionValue struct{ any }

// PageSize is a whole number of rows, at least 1.
type PageSize int

// UnmarshalJSONFrom reads a field alone, or with its aggregation.
func (a *AppliesTo) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindString:
		return jsonkit.UnmarshalDecode(dec, &a.Field)
	case jsontext.KindBeginObject:
		type fieldAndAggregation AppliesTo
		return jsonkit.UnmarshalDecode(dec, (*fieldAndAggregation)(a))
	}
	return refuse(dec, `must be a field, such as "orders.amount", or { "field": "orders.amount", "aggregation": "sum" }`)
}

// UnmarshalJSONFrom reads true, and refuses anything else.
func (*AllDimensions) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	if dec.PeekKind() == jsontext.KindTrue {
		return dec.SkipValue()
	}
	return refuse(dec, "must be true, which filters by every dimension of the query that the reader picks rows in. Limiting it to some isn't supported yet")
}

// UnmarshalJSONFrom reads a string, a number or a boolean.
func (v *ConditionValue) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	switch dec.PeekKind() {
	case jsontext.KindBeginObject, jsontext.KindBeginArray:
		return refuse(dec, "must be a string, a number, or true or false")
	}
	return jsonkit.UnmarshalDecode(dec, &v.any)
}

// UnmarshalJSONFrom reads a number as JavaScript does, so 5e1 is 50.
func (p *PageSize) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	const maxSafeInteger = 1<<53 - 1
	var n float64
	if err := jsonkit.UnmarshalDecode(dec, &n); err != nil {
		return err
	}
	if n != math.Trunc(n) || n < 1 || n > maxSafeInteger {
		return valueError("must be a whole number of at least 1")
	}
	*p = PageSize(n)
	return nil
}

// refuse reads past dec's next value and says what's wrong with it.
func refuse(dec *jsontext.Decoder, why string) error {
	if err := dec.SkipValue(); err != nil {
		return err
	}
	return valueError(why)
}

// ReadAppDeclaration reads the app declaration in a Data App definition's text, running nothing. It
// answers one of three things: nil and no issues for a definition that has none, nil and the
// issues for one that isn't right, or the app declaration. It never answers part of one.
func ReadAppDeclaration(content []byte) (*AppDeclaration, []AppIssue) {
	d := &AppDeclaration{}
	values, issues := appDeclarationScript.read(content, d)
	if values == nil {
		return nil, issues
	}
	d.scriptValues = values
	if issues := d.check(); len(issues) > 0 {
		return nil, issues
	}
	return d, nil
}

var loadAppCallRe = regexp.MustCompile(`\bloadApp\s*\(`)

// LoadAppIssue is the issue of a definition whose calls to Anfra.loadApp() find no app declaration,
// or nil: it has none, or it's below the scripts that call. It looks for the calls in the scripts'
// text, so one that waits for the page to load is an issue too. Nothing about access rests on it.
func LoadAppIssue(content []byte) *AppIssue {
	called, declared, inModule := 0, 0, false
	for _, s := range AppScripts(content) {
		if appDeclarationScript.is(s) {
			if declared == 0 {
				declared = s.Line
			}
			continue
		}
		runs, module := s.Runs()
		call := loadAppCallRe.FindStringIndex(s.Source)
		if !runs || call == nil {
			continue
		}
		if declared > 0 {
			return nil
		}
		if called == 0 {
			called = s.Line + strings.Count(s.Source[:call[0]], "\n")
		}
		if module {
			inModule = true
		}
	}
	switch {
	case called == 0, declared > 0 && inModule:
		return nil
	case declared == 0:
		return &AppIssue{Line: called, Message: fmt.Sprintf("Anfra.loadApp() is called, but the page has no <script type=%q> for it to load. Add one above this script, or fix its type", appDeclarationScript.scriptType)}
	}
	return &AppIssue{Line: called, Message: fmt.Sprintf("Anfra.loadApp() is called above the app declaration, which starts on line %d, so it won't find it. Move the <script type=%q> above this script", declared, appDeclarationScript.scriptType)}
}

// AQLLine is the line of the definition that line n of a query's AQL is on, counting from 1.
func (d *AppDeclaration) AQLLine(query string, n int) int {
	aql, _ := d.at("queries", query, "aql")
	if aql.span.Raw {
		return aql.line + n - 1
	}
	return aql.line
}

// appNameRe is what the names of apps, queries, filters and date drills can be. They
// are ids, which the page's markup refers to, not labels. The SDK has the same rule
// (web/sdk/src/common/names.ts).
var appNameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,99}$`)

const appNameRule = "Start with a letter, then use only letters (a to z), digits, _ and -, up to 100 characters in all, such as revenue_by_month"

var (
	weekStartDays = []string{"monday", "tuesday", "wednesday", "thursday", "friday", "saturday", "sunday"}
	filterTypes   = []string{"string", "number", "date", "boolean"}
	dateGrains    = []string{"year", "quarter", "month", "week", "day", "hour", "minute"}
	aggregations  = []string{"sum", "avg", "max", "min", "count", "count distinct", "median", "stdev", "stdevp", "var", "varp"}
)

// check is what's wrong with d beyond its format: a value out of its choices, a query or filter
// that lacks what it needs, and a mapping between things that aren't declared. The SDK refuses the
// same as it builds the app.
func (d *AppDeclaration) check() []AppIssue {
	mistakes := scriptMistakes{script: appDeclarationScript, values: d.scriptValues}
	add, say := mistakes.add, mistakes.say
	choice := func(value string, choices []string, path ...string) {
		if _, given := d.at(path...); given && !slices.Contains(choices, value) {
			add(path, "is %q. Use %s", value, oneOf(choices))
		}
	}
	duration := func(value string, path ...string) {
		if _, given := d.at(path...); !given {
			return
		}
		if parsed, err := time.ParseDuration(value); err != nil || parsed < 0 || strings.HasPrefix(value, "+") {
			add(path, "is %q, which isn't a duration. Use one such as 30s, 10m or 2h", value)
		} else if parsed > querycache.MaxDuration {
			add(path, "is %q, which is over 168h (7 days), the longest a result can be cached", value)
		}
	}

	if _, given := d.at("name"); given && !appNameRe.MatchString(d.Name) {
		add([]string{"name"}, "can't be %q. %s", d.Name, appNameRule)
	}
	choice(d.WeekStartDay, weekStartDays, "weekStartDay")
	choice(d.Query.Default.Input.WeekStartDay, weekStartDays, "query", "default", "input", "weekStartDay")
	duration(d.Query.Default.Cache.Duration, "query", "default", "cache", "duration")

	queryChoices := d.queryChoices()
	declared := map[string][]string{}
	for _, part := range []struct {
		key   string
		names []string
	}{{"queries", names(d.Queries)}, {"filters", names(d.Filters)}, {"dateDrills", names(d.DateDrills)}} {
		for _, name := range part.names {
			path := []string{part.key, name}
			if name == "" {
				say(path, func() string { return "a name in " + part.key + " is empty. Give it one" })
			} else if !appNameRe.MatchString(name) {
				say(path, func() string { return fmt.Sprintf("%s can't have the name %q. %s", part.key, name, appNameRule) })
			}
			if first, taken := declared[name]; taken {
				add(path, "has the same name as %s. Give each query, filter and date drill its own", strings.Join(first, "."))
				continue
			}
			declared[name] = path
		}
	}

	for _, name := range names(d.Queries) {
		q, path := d.Queries[name], []string{"queries", name}
		if q.Dataset == "" {
			add(path, "has no dataset. Name the one it queries")
		}
		if strings.TrimSpace(q.AQL) == "" {
			add(path, "has no aql. Write its query")
		}
		duration(q.Cache.Duration, "queries", name, "cache", "duration")
	}
	appliesTo := func(control []string, targets map[string]AppliesTo) {
		for _, query := range names(targets) {
			path := append(slices.Clone(control), "appliesTo", query)
			if _, ok := d.Queries[query]; !ok {
				add(path, "names a query that isn't declared. %s", queryChoices)
			}
			if targets[query].Field == "" {
				add(path, "has no field. Name the query's field it applies to")
			}
		}
	}
	for _, name := range names(d.Filters) {
		f, path := d.Filters[name], []string{"filters", name}
		choice(f.Type, filterTypes, "filters", name, "type")
		switch {
		case f.Field != "" && f.Dataset == "":
			add(path, "names a field but no dataset. Name the field's dataset")
		case f.Field == "" && f.Type == "":
			add(path, "has no field, so it needs a type. Use %s", oneOf(filterTypes))
		}
		if f.Default != nil && f.Default.Operator == "" {
			add([]string{"filters", name, "default"}, "has no operator. Give it one, such as is")
		}
		for i, o := range f.SuggestedOptions {
			if o.Value.any == nil {
				add([]string{"filters", name, "suggestedOptions", strconv.Itoa(i)}, "has no value")
			}
		}
		if f.Type == "number" && f.hasNumber() {
			add(path, `filters numbers, so give its values as strings, as query results give them ("5", not 5)`)
		}
		appliesTo(path, f.AppliesTo)
		for _, query := range names(f.AppliesTo) {
			choice(f.AppliesTo[query].Aggregation, aggregations, "filters", name, "appliesTo", query, "aggregation")
		}
	}
	for _, name := range names(d.DateDrills) {
		g := d.DateDrills[name]
		choice(g.Default, dateGrains, "dateDrills", name, "default")
		appliesTo([]string{"dateDrills", name}, g.AppliesTo)
		for _, query := range names(g.AppliesTo) {
			path := []string{"dateDrills", name, "appliesTo", query, "aggregation"}
			if _, given := d.at(path...); given {
				add(path, "can't be set: a date drill changes a field's grain, and only a filter applies to an aggregation")
			}
		}
	}
	for _, from := range names(d.CrossFilters) {
		source, ok := d.Queries[from]
		if !ok {
			add([]string{"crossFilters", from}, "names a query that isn't declared. %s", queryChoices)
			continue
		}
		for _, to := range names(d.CrossFilters[from]) {
			path := []string{"crossFilters", from, to}
			target, ok := d.Queries[to]
			switch {
			case !ok:
				add(path, "names a query that isn't declared. %s", queryChoices)
			case from == to:
				add(path, "makes a query cross-filter itself. Remove it")
			case source.Dataset != target.Dataset:
				add(path, "is between two datasets, %s and %s, and a cross-filter works within one", source.Dataset, target.Dataset)
			}
		}
	}
	return mistakes.issues()
}

// queryChoices says which queries d declares, for a name that's none of them.
func (d *AppDeclaration) queryChoices() string {
	if len(d.Queries) == 0 {
		return "It declares none"
	}
	return "Use " + oneOf(names(d.Queries))
}

// hasNumber is whether a value f starts with or offers is written as a number.
func (f AppFilter) hasNumber() bool {
	isNumber := func(v ConditionValue) bool { _, ok := v.any.(float64); return ok }
	return f.Default != nil && slices.ContainsFunc(f.Default.Values, isNumber) ||
		slices.ContainsFunc(f.SuggestedOptions, func(o AppSuggestedOption) bool { return isNumber(o.Value) })
}
