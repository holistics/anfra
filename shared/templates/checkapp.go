package templates

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/html"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
)

// appRead is an app as check and index read it: its extraction, and each
// fragment's references under both AQL compilers.
type appRead struct {
	ex    anfranode.AppExtractResult
	frags []readFragment
}

type readFragment struct {
	anfranode.ExtractedFragment
	// v2 and v1 are the fragment's references, their spans in the fragment's
	// text, as each compiler scopes them.
	v2, v1 anfranode.AQLReferencesResult
}

// separator is a fragment that only separates the fragments aql.join
// joins, aql` + `: it names no field, so it needn't parse on its own.
var separator = regexp.MustCompile(`^\s*(?:[-+*/%,]|and|or)\s*$`)

func (c Checker) readApp(ctx context.Context, html string) (appRead, error) {
	ex, err := c.Parser.AppExtract(ctx, html)
	if err != nil {
		return appRead{}, err
	}
	r := appRead{ex: ex}
	v1, v2 := false, true
	for _, f := range ex.Fragments {
		read := readFragment{ExtractedFragment: f}
		for _, at := range []struct {
			v2  *bool
			out *anfranode.AQLReferencesResult
		}{{&v2, &read.v2}, {&v1, &read.v1}} {
			*at.out, err = c.Parser.AQLFragmentReferences(ctx, anfranode.AQLFragmentRequest{
				AQL: f.Span.Of(html), Holes: f.HoleSpans(), Options: anfranode.AQLReferencesOptions{UseV2Compiler: at.v2},
			})
			if err != nil {
				return appRead{}, err
			}
			if len(f.Holes) == 0 && separator.MatchString(f.Span.Of(html)) {
				at.out.Problems = slices.DeleteFunc(at.out.Problems, func(p anfranode.Problem[anfranode.AQLReferencesProblemCode]) bool {
					return p.Code == anfranode.ProblemUnparsableFragment
				})
			}
		}
		r.frags = append(r.frags, read)
	}
	return r, nil
}

// fields are the keys of the fields the app's fragments use.
func (r appRead) fields() map[string]bool {
	used := map[string]bool{}
	for _, f := range r.frags {
		for _, ref := range f.v2.Fields {
			used[fieldKey(ref)] = true
		}
	}
	return used
}

// strictFindings are the rules an app of a template with modeling breaks:
// every problem, no literal strict: true, aql.raw, a literal hole, and a
// fragment that reads differently under the two compilers.
func (r appRead) strictFindings(p, html string) []Finding {
	var out []Finding
	for _, pr := range r.ex.Problems {
		out = append(out, Finding{File: p, Line: pr.Line, Message: pr.Message})
	}
	if !r.ex.Strict {
		line := 0
		if i := strings.Index(html, "createApp("); i >= 0 {
			line = lineAt(html, i)
		}
		out = append(out, Finding{File: p, Line: line, Message: "the app doesn't call Anfra.createApp({ strict: true }) with strict: true written as a literal: a template with modeling runs in strict mode, so every name the mapper rewrites can be found"})
	}
	for _, raw := range r.ex.Raws {
		out = append(out, Finding{File: p, Line: lineAt(html, raw.Span.Start), Message: fmt.Sprintf(
			"%s: aql.raw hides names from the mapper. Write the AQL in an aql`…` fragment", raw.Span.Of(html))})
	}
	for _, f := range r.frags {
		for _, h := range f.Holes {
			if h.Kind == anfranode.HoleStringLiteral || h.Kind == anfranode.HoleConstString {
				out = append(out, Finding{File: p, Line: lineAt(html, h.Span.Start), Message: fmt.Sprintf(
					"the hole %s is a string written in the code, which the mapper would never map. Write the value in the AQL text instead", h.Span.Of(html))})
			}
		}
		out = append(out, f.problems(p, html)...)
		if len(f.v2.Problems) == 0 && len(f.v1.Problems) == 0 && !sameReferences(f.v1, f.v2) {
			out = append(out, Finding{File: p, Line: f.Line, Message: fmt.Sprintf(
				"the fragment `%s` reads other fields under the v1 and v2 AQL compilers, so it would install differently in a repo on each. Give each name the query defines a name no field of the dataset has", f.Span.Of(html))})
		}
	}
	return out
}

// dynamicFindings are the rules an app of a template without modeling
// breaks: anything that names a dataset or a field nothing would satisfy, and
// what couldn't be read, since it could hold one.
func (r appRead) dynamicFindings(p, html string) []Finding {
	var out []Finding
	for _, pr := range r.ex.Problems {
		if pr.Code != anfranode.ProblemDynamicDataset {
			out = append(out, Finding{File: p, Line: pr.Line, Message: pr.Message})
		}
	}
	for _, d := range r.ex.Datasets {
		out = append(out, Finding{File: p, Line: d.Line, Message: fmt.Sprintf(
			"Anfra.dataset('%s') names a dataset, and the template ships no modeling to have it: an apps-only template builds its queries from the reader's datasets at runtime", d.Value)})
	}
	for _, f := range r.frags {
		out = append(out, f.problems(p, html)...)
		if len(f.v2.Fields) > 0 {
			names := make([]string, 0, len(f.v2.Fields))
			for _, ref := range f.v2.Fields {
				names = append(names, fieldKey(ref))
			}
			out = append(out, Finding{File: p, Line: f.Line, Message: fmt.Sprintf(
				"the fragment `%s` references %s, and the template ships no modeling to have it: an apps-only template builds its queries from the reader's datasets at runtime",
				f.Span.Of(html), strings.Join(slices.Compact(names), ", "))})
		}
	}
	return out
}

// problems are the fragment's own problems, at their lines in html.
func (f readFragment) problems(p, html string) []Finding {
	var out []Finding
	start := lineAt(html, f.Span.Start)
	for _, pr := range f.v2.Problems {
		out = append(out, Finding{File: p, Line: start + max(pr.Line, 1) - 1, Message: fmt.Sprintf("the fragment `%s`: %s", f.Span.Of(html), pr.Message)})
	}
	return out
}

func sameReferences(a, b anfranode.AQLReferencesResult) bool {
	return slices.Equal(a.Fields, b.Fields) && slices.Equal(a.Literals, b.Literals)
}

// sdkName is the SDK's global, or its tag, as a word.
var sdkName = regexp.MustCompile(`\b(Anfra|aql)\b`)

// scanHTML finds what app.extract skips and the mapper would miss, in any
// template: a <script src> to a file of the template, whose code isn't read,
// and an inline event handler whose code uses the SDK.
func scanHTML(p, src string) []Finding {
	var out []Finding
	z := html.NewTokenizer(strings.NewReader(src))
	offset := 0
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			if !errors.Is(z.Err(), io.EOF) {
				out = append(out, Finding{File: p, Line: lineAt(src, offset), Message: fmt.Sprintf("the HTML doesn't read: %v", z.Err())})
			}
			return out
		}
		line := lineAt(src, offset)
		offset += len(z.Raw())
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		name, more := z.TagName()
		for more {
			var key, val []byte
			key, val, more = z.TagAttr()
			k, v := string(key), string(val)
			switch {
			case string(name) == "script" && k == "src" && !external(v):
				out = append(out, Finding{File: p, Line: line, Message: fmt.Sprintf(
					"<script src=%q> loads a file of the template, whose code extraction doesn't read, so a name the mapper must rewrite there would be missed. Put the code in an inline <script>", v)})
			case string(name) == "meta" && k == "name" && strings.EqualFold(strings.TrimSpace(v), "anfra-template"):
				out = append(out, Finding{File: p, Line: line, Message: "<meta name=\"anfra-template\"> marks an app installed from a template, and add writes its own. Remove it"})
			case strings.HasPrefix(k, "on") && sdkName.MatchString(v):
				out = append(out, Finding{File: p, Line: line, Message: fmt.Sprintf(
					"the %s attribute uses the SDK, in code extraction doesn't read. Add the handler from an inline <script> with addEventListener", k)})
			}
		}
	}
}

// external reports whether a script's src is another origin's, a library
// from a CDN, rather than a file of the template.
func external(src string) bool {
	s := strings.ToLower(strings.TrimSpace(src))
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://") || strings.HasPrefix(s, "//")
}
