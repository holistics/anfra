package templates

import (
	"fmt"
	"math"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// How Plan scores a candidate, out of 100, and the least it lists. Tuned on
// the fixture repos in testdata/catalogs.
const (
	nameWeight        = 60
	modelWeight       = 15
	descriptionWeight = 15
	valuesWeight      = 15
	aggregationWeight = 10
	minScore          = 20
	// composedScore is a composed metric's: a user's own field that scores
	// as well wins.
	composedScore = 50
)

// scored is a part of a candidate's score and the reason for it.
type scored struct {
	points float64
	reason string
}

// score scores the user's field u as the target of the template field key,
// whose apps compare it with literals; values are u's most common values.
func score(key string, f Field, literals []string, u CatalogField, values []string) Candidate {
	tModel, tName := splitKey(key)
	uModel, uName := splitKey(u.Name)
	tModelTerms, uModelTerms := terms(tModel), terms(uModel)
	var parts []scored

	type phrase struct {
		kind, text string
		terms      []string
	}
	phrases := []phrase{{"name", tName, without(terms(tName), tModelTerms)}, {"label", f.Label, terms(f.Label)}}
	for _, s := range f.Synonyms {
		phrases = append(phrases, phrase{"synonym", s, terms(s)})
	}
	var name phrase
	sim := 0.0
	for _, p := range phrases {
		for _, ut := range [][]string{without(terms(uName), uModelTerms), terms(u.Label)} {
			if s := jaccard(p.terms, ut); s > sim {
				sim, name = s, p
			}
		}
	}
	if sim == 1 {
		parts = append(parts, scored{nameWeight, name.kind + " match: " + name.text})
	} else if sim > 0 {
		parts = append(parts, scored{nameWeight * sim, "similar name: " + u.Name})
	}

	if len(literals) > 0 && len(values) > 0 {
		n := 0
		for _, l := range literals {
			if matchValue(l, f.Values[l], values).Match != "" {
				n++
			}
		}
		if n > 0 {
			parts = append(parts, scored{valuesWeight * float64(n) / float64(len(literals)), fmt.Sprintf("values match: %d of %d", n, len(literals))})
		}
	}

	if d := minus(terms(f.Description), terms(tName)); len(d) > 0 {
		shared := intersect(d, terms(u.Description+" "+u.AIContext))
		if len(shared) > 0 {
			parts = append(parts, scored{descriptionWeight * float64(len(shared)) / float64(len(d)), "description overlap: " + strings.Join(shared, ", ")})
		}
	}

	if f.Kind == Metric {
		if agg := aggregation(f.Definition); agg != "" && agg == aggregation(u.Definition) {
			parts = append(parts, scored{aggregationWeight, "same aggregation: " + agg})
		}
	}

	if tModel != "" && uModel != "" {
		if s := jaccard(tModelTerms, uModelTerms); s > 0 {
			parts = append(parts, scored{modelWeight * s, "model match: " + uModel})
		}
	}

	total := 0.0
	var reasons []string
	for _, p := range parts {
		total += p.points
		reasons = append(reasons, p.reason)
	}
	return Candidate{Target: u.Name, Score: min(100, int(math.Round(total))), Reason: strings.Join(reasons, "; ")}
}

// splitKey is a field's model, empty for a dataset-level field, and name.
func splitKey(key string) (model, name string) {
	if m, n, ok := strings.Cut(key, "."); ok {
		return m, n
	}
	return "", key
}

var leadingCall = regexp.MustCompile(`^\s*([A-Za-z_][A-Za-z0-9_]*)\s*\(`)

// aggregation is the function a metric's definition starts with: sum in
// sum(orders.amount) - sum(refunds.amount).
func aggregation(definition string) string {
	if m := leadingCall.FindStringSubmatch(definition); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

// The vocabulary names are read with: abbreviations spelled out, then words
// that mean the same in a dataset's names brought to one.
var (
	abbreviations = map[string]string{
		"amt": "amount", "avg": "average", "cd": "code", "cnt": "count", "cust": "customer",
		"dt": "date", "n": "count", "num": "count", "ord": "order", "qty": "quantity",
		"rev": "revenue", "rtn": "return", "ts": "timestamp",
	}
	synonyms = map[string]string{
		"created": "time", "placed": "time", "timestamp": "time", "datetime": "time", "date": "time",
		"sale": "revenue", "gmv": "revenue", "income": "revenue", "turnover": "revenue",
		"number":   "count",
		"cause":    "reason",
		"state":    "status",
		"refund":   "return",
		"purchase": "order",
		"user":     "customer", "buyer": "customer", "client": "customer",
		"mean": "average",
	}
	stopWords = map[string]bool{
		"a": true, "an": true, "and": true, "at": true, "by": true, "for": true, "in": true, "is": true,
		"it": true, "of": true, "on": true, "or": true, "per": true, "the": true, "to": true, "with": true,
		"from": true, "how": true, "its": true, "was": true, "what": true, "when": true, "where": true,
		"which": true, "why": true,
	}
)

// words are s's words, lowercase: camelCase and snake_case split.
func words(s string) []string {
	var out []string
	var w []rune
	flush := func() {
		if len(w) > 0 {
			out = append(out, strings.ToLower(string(w)))
			w = w[:0]
		}
	}
	runes := []rune(s)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			continue
		case i > 0 && unicode.IsUpper(r) && unicode.IsLower(runes[i-1]),
			i > 0 && unicode.IsDigit(r) != unicode.IsDigit(runes[i-1]):
			flush()
		}
		w = append(w, r)
	}
	flush()
	return out
}

// terms are the words of a name, label or description as Plan compares
// them, each once, in order.
func terms(s string) []string {
	var out []string
	for _, w := range words(s) {
		if stopWords[w] {
			continue
		}
		if a, ok := abbreviations[w]; ok {
			w = a
		}
		if s, ok := synonyms[w]; ok {
			out = append(out, s)
			continue
		}
		switch {
		case len(w) > 4 && strings.HasSuffix(w, "ed"):
			w = w[:len(w)-2]
		case len(w) > 3 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss") && !strings.HasSuffix(w, "us"):
			w = w[:len(w)-1]
		}
		if s, ok := synonyms[w]; ok {
			w = s
		}
		out = append(out, w)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func minus(a, b []string) []string {
	var out []string
	for _, t := range a {
		if !slices.Contains(b, t) {
			out = append(out, t)
		}
	}
	return out
}

// without is a without b's terms, unless that leaves none: a field's name
// less its model's, so ord_status in fct_orders reads as status.
func without(a, b []string) []string {
	if out := minus(a, b); len(out) > 0 {
		return out
	}
	return a
}

func intersect(a, b []string) []string {
	var out []string
	for _, t := range a {
		if slices.Contains(b, t) {
			out = append(out, t)
		}
	}
	return out
}

func jaccard(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	shared := len(intersect(a, b))
	return float64(shared) / float64(len(a)+len(b)-shared)
}

// valueTerms are a value's or a meaning's words, stemmed: completed and
// complete both read as complet.
func valueTerms(s string) []string {
	var out []string
	for _, w := range words(s) {
		if stopWords[w] {
			continue
		}
		for _, suffix := range []string{"ing", "ed", "es", "s"} {
			if len(w)-len(suffix) >= 3 && strings.HasSuffix(w, suffix) {
				w = w[:len(w)-len(suffix)]
				break
			}
		}
		if len(w) > 3 && strings.HasSuffix(w, "e") {
			w = w[:len(w)-1]
		}
		out = append(out, w)
	}
	return out
}

// matchValue is the user's value, among values, for a literal whose author
// says it means meaning. A match must be the only best one: a literal is
// never guessed.
func matchValue(literal, meaning string, values []string) ValuePlan {
	lt, mt := valueTerms(literal), valueTerms(meaning)
	type level struct {
		rank   int
		reason string
	}
	levelOf := func(v string) level {
		vt := valueTerms(v)
		switch {
		case strings.EqualFold(literal, v):
			return level{4, "same value"}
		case len(lt) > 0 && slices.Equal(lt, vt):
			return level{3, "similar value"}
		case len(lt) > 0 && len(vt) > 0 && (contains(vt, lt) || contains(lt, vt)):
			return level{2, "similar value"}
		case len(intersect(mt, vt)) > 0:
			return level{1, "meaning match: " + meaning}
		}
		return level{}
	}
	var top level
	var matches []string
	for _, v := range values {
		switch l := levelOf(v); {
		case l.rank == 0 || l.rank < top.rank:
		case l.rank > top.rank:
			top, matches = l, []string{v}
		default:
			matches = append(matches, v)
		}
	}
	switch len(matches) {
	case 0:
		return ValuePlan{Literal: literal, Reason: "no value matches"}
	case 1:
		return ValuePlan{Literal: literal, Match: matches[0], Reason: top.reason}
	}
	return ValuePlan{Literal: literal, Reason: "several values match: " + strings.Join(matches, ", ")}
}

func contains(a, b []string) bool {
	for _, t := range b {
		if !slices.Contains(a, t) {
			return false
		}
	}
	return true
}
