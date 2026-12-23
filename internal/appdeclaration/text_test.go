package appdeclaration_test

import (
	"cmp"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/shared/jsonkit"
)

// textCase is a definition and what reading its app declaration as text answers. The SDK's test
// runs the same cases through Anfra.loadApp() (web/sdk/src/app/loadApp.test.ts), so the two readers
// can't drift apart.
type textCase struct {
	Name string `json:"name"`
	// HTML is the definition's lines, or Script those of the one app declaration it holds.
	HTML   []string `json:"html"`
	Script []string `json:"script"`
	CRLF   bool     `json:"crlf"`
	// Want is "none", "error" or "app", and Line the line an error names.
	Want string             `json:"want"`
	Line int                `json:"line"`
	App  appdeclaration.App `json:"app"`
}

func (c textCase) definition() []byte {
	lines := c.HTML
	if c.Script != nil {
		lines = slices.Concat([]string{`<script type="application/anfra-app">`}, c.Script, []string{"</script>"})
	}
	newline := "\n"
	if c.CRLF {
		newline = "\r\n"
	}
	return []byte(strings.Join(lines, newline))
}

// sorted is a with its mappings by id: their order means nothing, and the readers' differ.
func sorted(a appdeclaration.App) appdeclaration.App {
	a.Mappings = slices.SortedFunc(slices.Values(a.Mappings), func(x, y appdeclaration.Mapping) int { return cmp.Compare(x.ID, y.ID) })
	return a
}

func TestReadsAnAppDeclarationAsText(t *testing.T) {
	b, err := os.ReadFile("testdata/text.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []textCase
	if err := jsonkit.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			app, errs := appdeclaration.ReadText(c.definition())
			for _, e := range errs {
				t.Log(e)
			}
			switch c.Want {
			case "none":
				if app != nil || len(errs) != 0 {
					t.Errorf("got %+v, %v: want no app declaration", app, errs)
				}
			case "error":
				if app != nil || len(errs) != 1 || errs[0].Line != c.Line {
					t.Errorf("got %+v, %v: want one error on line %d", app, errs, c.Line)
				}
			case "app":
				if app == nil || len(errs) != 0 {
					t.Fatalf("got %+v, %v: want an app", app, errs)
				}
				if got, want := asJSON(t, sorted(*app)), asJSON(t, sorted(c.App)); got != want {
					t.Errorf("app:\n got %s\nwant %s", got, want)
				}
			default:
				t.Fatalf("want %q", c.Want)
			}
		})
	}
}

// Two of the recorded apps, rewritten with an app declaration: read from the text, and by running
// the page, each declares what the original does. The SDK's test loads the same two.
func TestAnAppDeclarationDeclaresWhatTheOriginalDoes(t *testing.T) {
	datasets := shownDatasets(t)
	for _, name := range []string{"sales-dashboard", "balance-room"} {
		t.Run(name, func(t *testing.T) {
			definition, err := os.ReadFile("testdata/declared/" + name + ".html")
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile("testdata/apps/" + name + ".json")
			if err != nil {
				t.Fatal(err)
			}
			var original []appdeclaration.App
			if err := jsonkit.Unmarshal(raw, &original); err != nil {
				t.Fatal(err)
			}
			want := asJSON(t, sorted(original[0]))

			app, issues := appdeclaration.ReadText(definition)
			if app == nil {
				t.Fatalf("reading the text: %v", issues)
			}
			if got := asJSON(t, sorted(*app)); got != want {
				t.Errorf("from the text:\n got %s\nwant %s", got, want)
			}

			res, err := reader(t).Read(t.Context(), definition, datasets)
			if err != nil {
				t.Fatal(err)
			}
			if len(res.Problems) != 0 || len(res.Apps) != 1 {
				t.Fatalf("running the page: %d apps, problems %+v", len(res.Apps), res.Problems)
			}
			sortMappings := func(app map[string]any) string {
				mappings, _ := app["mappings"].([]any)
				slices.SortFunc(mappings, func(a, b any) int { return cmp.Compare(asJSON(t, a), asJSON(t, b)) })
				return asJSON(t, app)
			}
			var recorded []map[string]any
			if err := jsonkit.Unmarshal(raw, &recorded); err != nil {
				t.Fatal(err)
			}
			if got, want := sortMappings(res.Apps[0]), sortMappings(recorded[0]); got != want {
				t.Errorf("from running the page:\n got %s\nwant %s", got, want)
			}
		})
	}
}

// A script loads the app declared above it, as in a browser, and not one below it.
func TestAScriptLoadsTheAppDeclaredAboveIt(t *testing.T) {
	const declared = `<script type="application/anfra-app">{ "queries": { "q": { "dataset": "sales", "aql": ` + "`x`" + ` } } }</script>`
	const load = "\n<script>\nAnfra.loadApp();</script>\n"

	if res := read(t, declared+load); !res.Complete() || asJSON(t, res.Apps[0]["queries"]) != `{"q":{"aql":"x","dataset":"sales"}}` {
		t.Errorf("declared above: %s", asJSON(t, res))
	}
	res := read(t, load+declared)
	if len(res.Apps) != 0 || len(res.Problems) != 1 || res.Problems[0].Line != 3 || !strings.Contains(res.Problems[0].Message, "above the script that calls it") {
		t.Errorf("declared below: %s", asJSON(t, res))
	}
}
