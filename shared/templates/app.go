package templates

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// The app handler: an app's references are its dataset handles, and the
// fields and literals of its tagged AQL fragments. Mapping one rewrites each
// in place, so everything around them keeps its bytes.

// edit is a span of an app's HTML and the text that takes its place.
type edit struct {
	span anfranode.Span
	text string
}

// mapApps rewrites the apps, by name, with mapping, each listing the user's
// datasets its handles became. With check, it then checks
// every target the rewrite used, and reads each rewritten app again. It
// answers the apps and the part of mapping they used.
func (m Mapper) mapApps(ctx context.Context, t Template, apps []string, mapping Mapping, check bool) (map[string][]byte, Mapping, error) {
	out := map[string][]byte{}
	used := map[string]bool{}
	applied := Mapping{Datasets: map[string]string{}, Fields: map[string]string{}, Values: map[string]map[string]string{}}
	for _, a := range apps {
		html := string(t.Files[appsDir+a])
		edits, datasets, err := m.rewrites(ctx, appsDir+a, html, mapping, used, applied)
		if err != nil {
			return nil, Mapping{}, err
		}
		out[a] = listDatasets(splice(html, edits), datasets)
	}
	var missing []string
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if _, ok := mapping.Fields[key]; !ok {
			missing = append(missing, key)
		}
	}
	if len(missing) > 0 {
		return nil, Mapping{}, fmt.Errorf("the mapping gives no target for the fields %s, which the apps use", strings.Join(missing, ", "))
	}
	if !check {
		return out, applied, nil
	}
	for _, key := range slices.Sorted(maps.Keys(used)) {
		if err := m.checkTarget(ctx, t, key, mapping); err != nil {
			return nil, Mapping{}, err
		}
	}
	for _, a := range apps {
		if _, _, err := m.read(ctx, appsDir+a, string(out[a])); err != nil {
			return nil, Mapping{}, fmt.Errorf("after the rewrite, %w", err)
		}
	}
	return out, applied, nil
}

// fragment is a tagged literal of an app with its references, their spans in
// the app's HTML.
type fragment struct {
	anfranode.ExtractedFragment
	refs anfranode.AQLReferencesResult
}

// read extracts the app at p and lists each fragment's references. Any
// problem fails it: what can't be read could hide a name to map.
func (m Mapper) read(ctx context.Context, p, html string) (anfranode.AppExtractResult, []fragment, error) {
	ex, err := m.Parser.AppExtract(ctx, html)
	if err != nil {
		return ex, nil, fmt.Errorf("read %s: %w", p, err)
	}
	if len(ex.Problems) > 0 {
		pr := ex.Problems[0]
		return ex, nil, fmt.Errorf("%s line %d: %s", p, pr.Line, pr.Message)
	}
	frags := make([]fragment, 0, len(ex.Fragments))
	for _, f := range ex.Fragments {
		text := f.Span.Of(html)
		refs, err := m.Parser.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{
			AQL: text, Holes: f.HoleSpans(), Options: anfranode.AQLReferencesOptions{UseV2Compiler: m.UseV2Compiler},
		})
		if err != nil {
			return ex, nil, fmt.Errorf("read %s line %d: %w", p, f.Line, err)
		}
		if len(refs.Problems) > 0 {
			return ex, nil, fmt.Errorf("%s line %d: the fragment `%s` doesn't read: %s", p, f.Line, text, refs.Problems[0].Message)
		}
		for i := range refs.Fields {
			refs.Fields[i].Span = refs.Fields[i].Span.Shifted(f.Span.Start)
		}
		for i := range refs.Literals {
			refs.Literals[i].Span = refs.Literals[i].Span.Shifted(f.Span.Start)
		}
		frags = append(frags, fragment{f, refs})
	}
	return ex, frags, nil
}

// rewrites are the edits that map the app at p, and the user's datasets its
// handles become, sorted, each once. The fields it uses are added to used,
// those with no target in mapping too, and the entries of mapping it applies
// to applied.
func (m Mapper) rewrites(ctx context.Context, p, html string, mapping Mapping, used map[string]bool, applied Mapping) ([]edit, []string, error) {
	ex, frags, err := m.read(ctx, p, html)
	if err != nil {
		return nil, nil, err
	}
	var edits []edit
	var datasets []string
	for _, d := range ex.Datasets {
		user, ok := mapping.Datasets[d.Value]
		if !ok {
			return nil, nil, fmt.Errorf("%s line %d uses the template dataset %s, which the mapping gives no dataset", p, d.Line, d.Value)
		}
		text, ok := quotable(html[d.Span.Start-1], user)
		if !ok {
			return nil, nil, fmt.Errorf("the template dataset %s maps to %q, which isn't a dataset name", d.Value, user)
		}
		edits = append(edits, edit{d.Span, text[1 : len(text)-1]})
		datasets = append(datasets, user)
		applied.Datasets[d.Value] = user
	}
	for _, f := range frags {
		for _, ref := range f.refs.Fields {
			key := fieldKey(ref)
			used[key] = true
			target, ok := mapping.Fields[key]
			if !ok {
				continue
			}
			text, err := targetText(key, target)
			if err != nil {
				return nil, nil, err
			}
			edits = append(edits, edit{ref.Span, text})
			applied.Fields[key] = target
		}
		for _, lit := range f.refs.Literals {
			value, ok := mapping.Values[lit.Field][lit.Value]
			if !ok {
				continue
			}
			text, ok := quotable(html[lit.Span.Start], value)
			if !ok {
				return nil, nil, fmt.Errorf("the value %q of the field %s maps to %q, which can't be written in its literal: it holds a quote, a backslash, a backtick, ${ or a line break", lit.Value, lit.Field, value)
			}
			edits = append(edits, edit{lit.Span, text})
			if applied.Values[lit.Field] == nil {
				applied.Values[lit.Field] = map[string]string{}
			}
			applied.Values[lit.Field][lit.Value] = value
		}
	}
	slices.Sort(datasets)
	return edits, slices.Compact(datasets), nil
}

// fieldKey is the key a reference names its field by: model.field, or a
// bare dataset-level name.
func fieldKey(ref anfranode.FieldReference) string {
	if ref.Model == "" {
		return ref.Name
	}
	return ref.Model + "." + ref.Name
}

var bareField = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)

// targetText is target as it replaces a reference to the field key: a bare
// field as it is, anything else in parentheses. It must be writable as it is
// inside a JS template literal, which the SDK reads raw.
func targetText(key, target string) (string, error) {
	target = strings.TrimSpace(target)
	if target == "" || strings.ContainsAny(target, "\\`") || strings.Contains(target, "${") {
		return "", fmt.Errorf("the field %s maps to %q. A target is AQL with no backslash, backtick or ${", key, target)
	}
	if bareField.MatchString(target) {
		return target, nil
	}
	return "(" + target + ")", nil
}

// quotable is s between quote q, when it can be written there with no
// escape: escapes in a tagged literal reach AQL raw, and extraction refuses
// them.
func quotable(q byte, s string) (string, bool) {
	if strings.ContainsAny(s, string(q)+"\\`\n\r\u2028\u2029") || strings.Contains(s, "${") {
		return "", false
	}
	return string(q) + s + string(q), true
}

// checkTarget checks the target of the field key in every user dataset that
// a template dataset using the field maps to: it must read there, with the
// field's kind and type.
func (m Mapper) checkTarget(ctx context.Context, t Template, key string, mapping Mapping) error {
	want, ok := t.Fields[key]
	if !ok {
		return fmt.Errorf("the template's index doesn't describe the field %s, so its target can't be checked", key)
	}
	target := mapping.Fields[key]
	var users []string
	for _, d := range want.Datasets {
		if u, ok := mapping.Datasets[d]; ok {
			users = append(users, u)
		}
	}
	slices.Sort(users)
	for _, u := range slices.Compact(users) {
		got, err := m.Datasets.Field(ctx, u, target)
		if err != nil {
			return fmt.Errorf("the field %s maps to %s, which doesn't validate in the dataset %s: %w", key, target, u, err)
		}
		if !want.accepts(got) {
			return fmt.Errorf("the field %s is a %s %s, and maps to %s, which is a %s %s in the dataset %s", key, want.Type, want.Kind, target, got.Type, got.Kind, u)
		}
	}
	return nil
}

// splice is html with each edit made. Edits never overlap: a fragment's
// references never cover its holes, and a nested fragment is a hole.
func splice(html string, edits []edit) []byte {
	slices.SortFunc(edits, func(a, b edit) int { return cmp.Compare(a.span.Start, b.span.Start) })
	var out strings.Builder
	at := 0
	for _, e := range edits {
		out.WriteString(html[at:e.span.Start])
		out.WriteString(e.text)
		at = e.span.End
	}
	out.WriteString(html[at:])
	return []byte(out.String())
}
