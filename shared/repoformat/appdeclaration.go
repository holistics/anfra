package repoformat

import (
	"bytes"
	"cmp"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/internal/querycache"
	"github.com/holistics/anfra/shared/jsonkit"
)

// appDeclarationType is the type of the <script> a definition writes its app declaration in.
const appDeclarationType = "application/anfra-app"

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

	source appDeclarationSource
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

// valueError is what's wrong with a value of an app declaration, said to its author after the
// value's place in it.
type valueError string

func (e valueError) Error() string { return string(e) }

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
	text, line := "", 0
	page, ok := pageAppDeclarations(content)
	for _, s := range AppScripts(content) {
		t, ok := s.AppDeclarationText()
		if !ok {
			continue
		}
		if line > 0 {
			return nil, []AppIssue{{Line: s.Line, Message: fmt.Sprintf(`This is a second <script type=%q>, and an app has only one. Put everything in the first, on line %d`, appDeclarationType, line)}}
		}
		text, line = t, s.Line
	}
	if line == 0 && len(page) == 0 && ok {
		return nil, nil
	}
	if !ok || len(page) != 1 || line == 0 || page[0] != text {
		return nil, []AppIssue{{Line: max(line, 1), Message: fmt.Sprintf(`The page's HTML leaves it unclear where its <script type=%q> is or what it holds. Close the script, put it directly in the <head> or <body>, outside any <svg> or <math>, and fix any tag before it that isn't closed`, appDeclarationType)}}
	}
	return parseAppDeclaration(text, line)
}

// pageAppDeclarations is the text of each app declaration in the document a browser builds from
// content. AppScripts knows their lines but only follows the tags, so what the two don't agree on
// isn't read. One in an <svg> or a <math> reads as "", which no app declaration does. It is not ok
// when there is no document to compare with.
func pageAppDeclarations(content []byte) (texts []string, ok bool) {
	if !bytes.Contains(bytes.ToLower(content), []byte("anfra-app")) {
		return nil, true
	}
	doc, err := html.Parse(bytes.NewReader(content))
	if err != nil {
		return nil, false
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && n.Data == "template" && n.Namespace == "" {
			return
		}
		if n.Type == html.ElementNode && n.Data == "script" {
			script := AppScript{Attrs: map[string]string{}}
			for _, a := range n.Attr {
				script.Attrs[a.Key] = a.Val
			}
			for c := n.FirstChild; c != nil && n.Namespace == ""; c = c.NextSibling {
				script.Source += c.Data
			}
			if text, ok := script.AppDeclarationText(); ok {
				texts = append(texts, text)
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return texts, true
}

var loadAppCallRe = regexp.MustCompile(`\bloadApp\s*\(`)

// LoadAppIssue is the issue of a definition whose calls to Anfra.loadApp() find no app declaration,
// or nil: it has none, or it's below the scripts that call. It looks for the calls in the scripts'
// text, so one that waits for the page to load is an issue too. Nothing about access rests on it.
func LoadAppIssue(content []byte) *AppIssue {
	called, declared, inModule := 0, 0, false
	for _, s := range AppScripts(content) {
		if _, ok := s.AppDeclarationText(); ok {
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
		return &AppIssue{Line: called, Message: fmt.Sprintf("Anfra.loadApp() is called, but the page has no <script type=%q> for it to load. Add one above this script, or fix its type", appDeclarationType)}
	}
	return &AppIssue{Line: called, Message: fmt.Sprintf("Anfra.loadApp() is called above the app declaration, which starts on line %d, so it won't find it. Move the <script type=%q> above this script", declared, appDeclarationType)}
}

// AppDeclarationText is what's in s when it's an app declaration, as a page's script reads it: a
// browser turns each line ending into a line feed, and a NUL into U+FFFD.
func (s AppScript) AppDeclarationText() (text string, ok bool) {
	if !strings.EqualFold(strings.Trim(s.Attrs["type"], "\t\n\f\r "), appDeclarationType) {
		return "", false
	}
	return strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "\uFFFD").Replace(s.Source), true
}

// parseAppDeclaration reads text, an app declaration that starts on line.
func parseAppDeclaration(text string, line int) (*AppDeclaration, []AppIssue) {
	if strings.TrimSpace(text) == "" {
		return nil, []AppIssue{{Line: line, Message: `The app declaration is empty. Declare the app's queries in it, such as { "queries": { … } }, or remove the script`}}
	}
	var newlines []int
	for i := range len(text) {
		if text[i] == '\n' {
			newlines = append(newlines, i)
		}
	}
	lineAt := func(offset int) int {
		before, _ := slices.BinarySearch(newlines, offset)
		return line + before
	}
	quoted, issue := quoteRawStrings(text)
	if issue != nil {
		return nil, []AppIssue{{Line: lineAt(issue.offset), Message: issue.message}}
	}
	jsonLineAt := func(offset int64) int { return lineAt(quoted.sourceOffset(int(offset))) }

	d := &AppDeclaration{source: appDeclarationSource{inside: map[valueKey]int{}}}
	if issue := d.source.scan(quoted, jsonLineAt); issue != nil {
		return nil, []AppIssue{*issue}
	}
	if err := jsonkit.UnmarshalStrict(quoted.json, d); err != nil {
		return nil, []AppIssue{jsonIssue(err, jsonLineAt)}
	}
	if issues := d.check(); len(issues) > 0 {
		return nil, issues
	}
	return d, nil
}

// rawString is a string written between backticks: where it is in the script's text, and in the
// JSON it was turned into.
type rawString struct{ start, end, jsonStart, jsonEnd int }

// quotedJSON is an app declaration with each raw string turned into a JSON string.
type quotedJSON struct {
	json []byte
	raw  []rawString
}

// sourceOffset is where in the script's text the JSON's byte at offset comes from. For one in a
// raw string, it's where the raw string starts.
func (q quotedJSON) sourceOffset(offset int) int {
	after := sort.Search(len(q.raw), func(i int) bool { return q.raw[i].jsonStart > offset })
	if after == 0 {
		return offset
	}
	r := q.raw[after-1]
	if offset < r.jsonEnd {
		return r.start
	}
	return r.end + offset - r.jsonEnd
}

// endsRaw is whether a raw string's last byte in the JSON is at offset.
func (q quotedJSON) endsRaw(offset int) bool {
	_, ok := slices.BinarySearchFunc(q.raw, offset+1, func(r rawString, end int) int { return cmp.Compare(r.jsonEnd, end) })
	return ok
}

type textIssue struct {
	offset  int
	message string
}

// quoteRawStrings turns text, JSON whose strings may be written between backticks, into JSON. Text
// between backticks is kept exactly as written: it has no escapes, and no ${}. Every other mistake
// is left for the JSON parser to refuse. The SDK's quoteRawStrings is the same scan.
func quoteRawStrings(text string) (quotedJSON, *textIssue) {
	var q quotedJSON
	for i := 0; i < len(text); {
		switch text[i] {
		case '"':
			end := jsonStringEnd(text, i)
			if end < 0 {
				q.json = append(q.json, text[i:]...)
				return q, nil
			}
			q.json = append(q.json, text[i:end]...)
			i = end
		case '`':
			length := strings.IndexByte(text[i+1:], '`')
			if length < 0 {
				return q, &textIssue{i, "This backtick is never closed. End the text it starts with another backtick"}
			}
			raw, end := text[i+1:i+1+length], i+length+2
			if at := strings.Index(raw, "${"); at >= 0 {
				return q, &textIssue{i + 1 + at, "There's a ${ between backticks, but the app declaration is read as text, so nothing fills it in. Write the value out, or make it a control"}
			}
			if strings.HasPrefix(strings.TrimLeft(text[end:], " \t\n\r"), ":") {
				return q, &textIssue{i, fmt.Sprintf("A key can't be in backticks. Write it as %q", raw)}
			}
			start := len(q.json)
			q.json = appendQuoted(q.json, raw)
			q.raw = append(q.raw, rawString{start: i, end: end, jsonStart: start, jsonEnd: len(q.json)})
			i = end
		default:
			q.json = append(q.json, text[i])
			i++
		}
	}
	return q, nil
}

// jsonStringEnd is where the JSON string that starts at i ends, or -1 when it isn't closed on its
// line, as one must be.
func jsonStringEnd(text string, i int) int {
	for i++; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '"':
			return i + 1
		case '\n':
			return -1
		}
	}
	return -1
}

// appendQuoted appends s to b as a JSON string. Invalid UTF-8 is kept, for the parser to refuse.
func appendQuoted(b []byte, s string) []byte {
	b = append(b, '"')
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"' || c == '\\':
			b = append(b, '\\', c)
		case c < ' ':
			b = fmt.Appendf(b, `\u%04x`, c)
		default:
			b = append(b, c)
		}
	}
	return append(b, '"')
}

// appDeclarationSource is where each value of an app declaration is in the definition.
type appDeclarationSource struct {
	// values is every value, the whole of the app declaration first.
	values []sourceValue
	// inside is the index in values of what an object or a list holds.
	inside map[valueKey]int
}

// sourceValue is the line a value starts on, and whether it's written between backticks.
type sourceValue struct {
	line int
	raw  bool
}

// valueKey is a key of an object, or an index of a list, that is itself at container in values.
type valueKey struct {
	container int
	key       string
}

const (
	// maxAppDeclarationDepth is deeper than any key of an app declaration nests.
	maxAppDeclarationDepth = 8
	// maxAppNameLength is the longest a name can be, in characters. A mapping's id repeats the
	// names it's between, and a message the names above a mistake. The SDK has the same limit.
	maxAppNameLength = 100
	// maxAppDeclarationIssues is how many mistakes are told at once.
	maxAppDeclarationIssues = 20
)

// scan records where q's values are, and finds what keeps it from being JSON, a name that's too
// long, and a null, which would otherwise read as a value left out.
func (s *appDeclarationSource) scan(q quotedJSON, lineAt func(int64) int) *AppIssue {
	dec := jsontext.NewDecoder(bytes.NewReader(q.json))
	var open []int  // the objects and lists being read, by index in s.values, the outermost first
	var name string // the last name read, whose value comes next
	for {
		token, err := dec.ReadToken()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			issue := jsonIssue(err, lineAt)
			return &issue
		}
		end := dec.InputOffset() - 1
		if dec.StackDepth() > maxAppDeclarationDepth {
			return &AppIssue{Line: lineAt(end), Message: "The app declaration nests objects and lists deeper than any of its keys take"}
		}
		kind := token.Kind()
		switch kind {
		case jsontext.KindEndObject, jsontext.KindEndArray:
			open = open[:len(open)-1]
			continue
		case jsontext.KindNull:
			return &AppIssue{Line: lineAt(end), Message: fmt.Sprintf("In the app declaration, %s is null. Give it a value, or leave it out", place(dec.StackPointer()))}
		}
		if len(open) > 0 {
			// An object's length counts its names and its values.
			container, length := dec.StackIndex(len(open))
			key := strconv.FormatInt(length-1, 10)
			if container == jsontext.KindBeginObject {
				if length%2 == 1 {
					name = token.String()
					if n := utf8.RuneCountInString(name); n > maxAppNameLength {
						return &AppIssue{Line: lineAt(end), Message: fmt.Sprintf("The app declaration has a name of %d characters, and the longest it can be is %d. Shorten it", n, maxAppNameLength)}
					}
					continue
				}
				key = name
			}
			s.inside[valueKey{open[len(open)-1], key}] = len(s.values)
		}
		if kind == jsontext.KindBeginObject || kind == jsontext.KindBeginArray {
			open = append(open, len(s.values))
		}
		s.values = append(s.values, sourceValue{line: lineAt(end), raw: q.endsRaw(int(end))})
	}
}

// at is the value at path, and whether there is one.
func (s *appDeclarationSource) at(path ...string) (sourceValue, bool) {
	i := 0
	for _, key := range path {
		var ok bool
		if i, ok = s.inside[valueKey{i, key}]; !ok {
			return sourceValue{}, false
		}
	}
	return s.values[i], true
}

// Line is the line of the definition that the value at path starts on, such as that of
// Line("filters", "dates", "field").
func (d *AppDeclaration) Line(path ...string) int {
	v, _ := d.source.at(path...)
	return v.line
}

// AQLLine is the line of the definition that line n of a query's AQL is on, counting from 1.
func (d *AppDeclaration) AQLLine(query string, n int) int {
	aql, _ := d.source.at("queries", query, "aql")
	if aql.raw {
		return aql.line + n - 1
	}
	return aql.line
}

// place is how a message names the value at p: queries.kpis.aql.
func place(p jsontext.Pointer) string {
	if p == "" {
		return "the whole of it"
	}
	return strings.Join(slices.Collect(p.Tokens()), ".")
}

// jsonIssue is err, the JSON parser's, as the author reads it.
func jsonIssue(err error, lineAt func(int64) int) AppIssue {
	const in = "In the app declaration, "
	if e, ok := errors.AsType[*jsontext.SyntacticError](err); ok {
		line := lineAt(e.ByteOffset)
		if errors.Is(e.Err, jsontext.ErrDuplicateName) {
			return AppIssue{Line: line, Message: in + place(e.JSONPointer) + " is there twice. Keep one"}
		}
		return AppIssue{Line: line, Message: "The app declaration isn't valid JSON: " + strings.TrimPrefix(e.Err.Error(), "jsontext: ") + ". Only text between backticks may differ from JSON, so check for a comment, a comma after the last item, or a missing quote"}
	}
	e, ok := errors.AsType[*jsonkit.SemanticError](err)
	if !ok {
		return AppIssue{Line: lineAt(0), Message: "The app declaration can't be read: " + err.Error()}
	}
	line, at := lineAt(e.ByteOffset), place(e.JSONPointer)
	if why, ok := errors.AsType[valueError](e.Err); ok {
		return AppIssue{Line: line, Message: in + at + " " + string(why)}
	}
	switch {
	case errors.Is(e.Err, jsonkit.ErrUnknownName):
		return AppIssue{Line: line, Message: in + at + " isn't a key it takes here. " + keysOf(e.GoType)}
	case errors.Is(e.Err, strconv.ErrRange):
		return AppIssue{Line: line, Message: in + at + " is a number too large to hold"}
	}
	return AppIssue{Line: line, Message: in + at + " must be " + kindOf(e.GoType)}
}

// keysOf says which keys an object read into t takes.
func keysOf(t reflect.Type) string {
	var keys []string
	for f := range t.Fields() {
		if key := f.Tag.Get("json"); key != "" {
			keys = append(keys, key)
		}
	}
	return "Use " + oneOf(keys)
}

func kindOf(t reflect.Type) string {
	switch t.Kind() {
	case reflect.String:
		return "a string"
	case reflect.Float64:
		return "a number"
	case reflect.Slice:
		return "a list, [ … ]"
	}
	return "an object, { … }"
}

// oneOf lists words as a choice: a, b or c.
func oneOf(words []string) string {
	if len(words) == 1 {
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " or " + words[len(words)-1]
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
// same as it builds the app. In the order of the lines, and at most maxAppDeclarationIssues, with one
// more to say there are others.
func (d *AppDeclaration) check() []AppIssue {
	var issues []AppIssue
	more := false
	// A message is made only when it's told: one can name every query, and there can be as many.
	say := func(path []string, message func() string) {
		if len(issues) >= maxAppDeclarationIssues {
			more = true
			return
		}
		issues = append(issues, AppIssue{Line: d.Line(path...), Message: "In the app declaration, " + message()})
	}
	add := func(path []string, format string, args ...any) {
		say(path, func() string { return strings.Join(path, ".") + " " + fmt.Sprintf(format, args...) })
	}
	choice := func(value string, choices []string, path ...string) {
		if _, given := d.source.at(path...); given && !slices.Contains(choices, value) {
			add(path, "is %q. Use %s", value, oneOf(choices))
		}
	}
	duration := func(value string, path ...string) {
		if _, given := d.source.at(path...); !given {
			return
		}
		if parsed, err := time.ParseDuration(value); err != nil || parsed < 0 || strings.HasPrefix(value, "+") {
			add(path, "is %q, which isn't a duration. Use one such as 30s, 10m or 2h", value)
		} else if parsed > querycache.MaxDuration {
			add(path, "is %q, which is over 168h (7 days), the longest a result can be cached", value)
		}
	}

	if _, given := d.source.at("name"); given && !appNameRe.MatchString(d.Name) {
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
			if _, given := d.source.at(path...); given {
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
	slices.SortStableFunc(issues, func(a, b AppIssue) int { return cmp.Compare(a.Line, b.Line) })
	if more {
		issues = append(issues, AppIssue{Line: issues[len(issues)-1].Line, Message: "The app declaration has more mistakes than these. Fix these, then check it again"})
	}
	return issues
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

// names is m's keys, sorted.
func names[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
