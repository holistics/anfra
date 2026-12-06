package main

import (
	"cmp"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/docs"
)

// The names table maps each function, error code, AML type and field to the
// page or section that defines it, so that `anfra docs read running_total`
// finds it. holistics-core is to publish these names, in amql-builtins.json.
// Until it does, the build takes them from the docs' structure, and the AML
// types from amlTypes:
//
//   - Each page under functionsFolder whose title starts with a function's
//     name is that function, and each h3 of an inline function page is one.
//   - Each "ERR-<n>" or "WARN-<n>" heading of errorReference is an error.
//   - Each AML type in amlTypes is a type, and each row of the parameter table
//     in its page or section is one of its fields, named with the type:
//     Dataset.models.
const (
	functionsFolder      = "amql:/reference/aql/functions/"
	inlineFunctionFolder = functionsFolder + "inline/"
	errorReference       = "amql:/reference/aql/error-reference"
)

// amlTypes are the AML types, from holistics-core's aml-std, and the page or
// section that defines each. No folder of the docs holds only the AML types,
// so they can't be taken from the docs' structure.
var amlTypes = []struct{ name, id string }{
	{"Dataset", "amql:/reference/aml/objects/dataset"},
	{"Model", "amql:/reference/aml/objects/model"},
	{"TableModel", "amql:/reference/aml/objects/model/table-model"},
	{"QueryModel", "amql:/reference/aml/objects/model/query-model"},
	{"Dimension", "amql:/reference/aml/objects/model/field#dimension"},
	{"Measure", "amql:/reference/aml/objects/model/field#measure"},
	{"Metric", "amql:/reference/aml/objects/metric"},
	{"Relationship", "amql:/reference/aml/objects/dataset/relationship"},
	{"PartialDataset", "amql:/reference/aml/language/partial"},
	{"PartialModel", "amql:/reference/aml/language/partial"},
	{"DateFormat", "amql:/reference/aml/formats/date-format"},
	{"SimpleNumberFormat", "amql:/reference/aml/formats/number-format"},
	{"FullNumberFormat", "amql:/reference/aml/formats/number-format"},
	{"AqlFunction", "amql:/aql/user-defined-functions"},
}

var (
	// functionName is a function's name, as a function page's title starts
	// with it. running_total! is a function too.
	functionName = regexp.MustCompile(`^[a-z_][a-z0-9_]*!?$`)
	// formerName is a function's old name, in its page's title:
	// "dimensionalize (previously exact_grains)".
	formerName = regexp.MustCompile(`\(previously ([a-z_][a-z0-9_]*)\)`)
	// inlineFunction is an inline function page's h3: a function's name, such
	// as "case when", and its aliases: "average (alias: avg)".
	inlineFunction = regexp.MustCompile(`^([a-z_][a-z0-9_ ]*?)\s*(?:\(alias(?:es)?:\s*(.+)\))?$`)
	errorHeading   = regexp.MustCompile(`^((?:ERR|WARN)-\d+)\b`)
	// fieldName is a field's name, in the first column of a type's parameter table.
	fieldName = regexp.MustCompile(`^[a-z_][a-z0-9_]*$`)
	// inlineLink is a markdown link, whose text is the field's name in a
	// parameter table: "[models](amql:/reference/aml/objects/model)".
	inlineLink = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
)

// names makes the names table from the pages, which anchors has every anchor
// of. It warns of the AML types that aren't where amlTypes says.
func names(pages map[string]sourcePage, anchors map[string]map[string]bool) (out []docs.Name, warning string) {
	seen := map[string]bool{}
	add := func(name, kind, id string) {
		key := strings.ToLower(name) + " " + id
		if !seen[key] {
			seen[key] = true
			out = append(out, docs.Name{Name: name, Kind: kind, ID: id})
		}
	}

	for _, id := range slices.Sorted(maps.Keys(pages)) {
		p := pages[id]
		switch {
		case strings.HasPrefix(id, inlineFunctionFolder):
			for _, h := range docs.Headings(p.text) {
				m := inlineFunction.FindStringSubmatch(h.Text)
				if h.Level != 3 || m == nil {
					continue
				}
				add(m[1], docs.NameFunction, id+"#"+h.Anchor)
				for _, alias := range strings.Split(m[2], ",") {
					if alias = strings.TrimSpace(alias); functionName.MatchString(alias) {
						add(alias, docs.NameFunction, id+"#"+h.Anchor)
					}
				}
			}
		case strings.HasPrefix(id, functionsFolder):
			first, rest, _ := strings.Cut(p.frontmatter.Title, " ")
			if functionName.MatchString(first) {
				add(first, docs.NameFunction, id)
				if m := formerName.FindStringSubmatch(rest); m != nil {
					add(m[1], docs.NameFunction, id)
				}
			}
		case id == errorReference:
			for _, h := range docs.Headings(p.text) {
				if m := errorHeading.FindStringSubmatch(h.Text); h.Level == 2 && m != nil {
					add(m[1], docs.NameError, id+"#"+h.Anchor)
				}
			}
		}
	}

	var missing []string
	for _, t := range amlTypes {
		pageID, anchor, _ := strings.Cut(t.id, "#")
		p, ok := pages[pageID]
		if !ok || anchor != "" && !anchors[pageID][anchor] {
			missing = append(missing, fmt.Sprintf("%s (%s)", t.name, t.id))
			continue
		}
		add(t.name, docs.NameType, t.id)
		for _, f := range typeFields(p.text, anchor) {
			add(t.name+"."+f.name, docs.NameField, pageID+f.anchor)
		}
	}

	slices.SortFunc(out, func(a, b docs.Name) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	if len(missing) > 0 {
		warning = fmt.Sprintf("%s: amlTypes names pages or sections that aren't in the docs, so `anfra docs read` won't find these AML types: %s. Update amlTypes.",
			"scripts/docs-corpus/names.go", strings.Join(missing, ", "))
	}
	return out, warning
}

// typeField is a field of an AML type, and the anchor of the heading its
// row is under, as "#<anchor>", or "" if no heading is above it.
type typeField struct{ name, anchor string }

// typeFields returns the fields in the first parameter table of a type's
// page, or of the section with the anchor: the table whose first column is
// "Parameter name".
func typeFields(text, anchor string) []typeField {
	headings := docs.Headings(text)
	start, end := 0, len(text)
	if anchor != "" {
		i := slices.IndexFunc(headings, func(h docs.Heading) bool { return h.Anchor == anchor })
		start = headings[i].Start
		for _, h := range headings[i+1:] {
			if h.Level <= headings[i].Level {
				end = h.Start
				break
			}
		}
	}

	var fields []typeField
	inFence, inTable := false, false
	offset := start
	for _, line := range strings.SplitAfter(text[start:end], "\n") {
		lineStart := offset
		offset += len(line)
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
		}
		if inFence {
			continue
		}
		cell, isRow := firstCell(trimmed)
		switch {
		case !inTable && isRow && strings.EqualFold(cell, "parameter name"):
			inTable = true
		case inTable && !isRow:
			return fields
		case inTable && fieldName.MatchString(cell):
			heading := ""
			for _, h := range headings {
				if h.Start < lineStart {
					heading = "#" + h.Anchor
				}
			}
			fields = append(fields, typeField{name: cell, anchor: heading})
		}
	}
	return fields
}

// firstCell returns the text of the first cell of a table row, without its
// links' targets and its code spans' backquotes, and whether the line is a
// table row.
func firstCell(line string) (string, bool) {
	rest, ok := strings.CutPrefix(line, "|")
	if !ok {
		return "", false
	}
	cell, _, _ := strings.Cut(rest, "|")
	cell = inlineLink.ReplaceAllString(cell, "$1")
	return strings.TrimSpace(strings.NewReplacer("`", "", "*", "").Replace(cell)), true
}
