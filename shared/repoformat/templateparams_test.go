package repoformat

import (
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/jsonkit"
)

// paramsCase is a definition and what reading its template params block answers. The SDK's test
// runs the same cases through Anfra.templateParams() (web/sdk/src/app/templateParams.test.ts), so
// the two readers can't drift apart.
type paramsCase struct {
	Name string `json:"name"`
	// HTML is the definition's lines, or Script those of the one template params block it holds.
	HTML   []string `json:"html"`
	Script []string `json:"script"`
	CRLF   bool     `json:"crlf"`
	// Want is "none", "error" or "params", and Line the line an error names.
	Want   string         `json:"want"`
	Line   int            `json:"line"`
	Params TemplateParams `json:"params"`
}

func (c paramsCase) definition() []byte {
	lines := c.HTML
	if c.Script != nil {
		lines = slices.Concat([]string{`<script type="application/anfra-template-params">`}, c.Script, []string{"</script>"})
	}
	newline := "\n"
	if c.CRLF {
		newline = "\r\n"
	}
	return []byte(strings.Join(lines, newline))
}

func TestReadsTemplateParams(t *testing.T) {
	b, err := os.ReadFile("testdata/templateparams.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []paramsCase
	if err := jsonkit.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			got, issues := ReadTemplateParams(c.definition())
			for _, issue := range issues {
				t.Log(issue)
			}
			switch c.Want {
			case "none":
				if got != nil || len(issues) != 0 {
					t.Errorf("got %+v, %v: want no template params block", got, issues)
				}
			case "error":
				if got != nil || len(issues) != 1 || issues[0].Line != c.Line {
					t.Errorf("got %+v, %v: want one error on line %d", got, issues, c.Line)
				}
			case "params":
				if got == nil || len(issues) != 0 {
					t.Fatalf("got %+v, %v: want a template params block", got, issues)
				}
				if !maps.Equal(got.Datasets, c.Params.Datasets) || !maps.Equal(got.Models, c.Params.Models) ||
					!maps.Equal(got.Fields, c.Params.Fields) || !maps.Equal(got.Values, c.Params.Values) {
					t.Errorf("got %+v\nwant %+v", got, c.Params)
				}
			default:
				t.Fatalf("want %q", c.Want)
			}
		})
	}
}

// Of many mistakes in one block, the first 20 are told, and that there are more.
func TestTemplateParamsTellAllTheirMistakesAtOnce(t *testing.T) {
	models := make([]string, 30)
	for i := range models {
		models[i] = fmt.Sprintf("\n\"m%d\": \"\"", i)
	}
	_, issues := ReadTemplateParams([]byte(`<script type="application/anfra-template-params">{ "models": {` + strings.Join(models, ",") + "} }</script>"))
	if len(issues) != 21 || !strings.Contains(issues[20].Message, "more mistakes than these") {
		t.Errorf("got %d issues: %v", len(issues), issues)
	}
}
