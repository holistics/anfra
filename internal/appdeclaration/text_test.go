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
