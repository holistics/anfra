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

// namesCase is a definition and what reading its names block answers. The SDK's test runs the same
// cases through Anfra.names() (web/sdk/src/app/names.test.ts), so the two readers can't drift apart.
type namesCase struct {
	Name string `json:"name"`
	// HTML is the definition's lines, or Script those of the one names block it holds.
	HTML   []string `json:"html"`
	Script []string `json:"script"`
	CRLF   bool     `json:"crlf"`
	// Want is "none", "error" or "names", and Line the line an error names.
	Want  string     `json:"want"`
	Line  int        `json:"line"`
	Names NamesBlock `json:"names"`
}

func (c namesCase) definition() []byte {
	lines := c.HTML
	if c.Script != nil {
		lines = slices.Concat([]string{`<script type="application/anfra-names">`}, c.Script, []string{"</script>"})
	}
	newline := "\n"
	if c.CRLF {
		newline = "\r\n"
	}
	return []byte(strings.Join(lines, newline))
}

func TestReadsANamesBlock(t *testing.T) {
	b, err := os.ReadFile("testdata/names.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []namesCase
	if err := jsonkit.Unmarshal(b, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			got, issues := ReadNamesBlock(c.definition())
			for _, issue := range issues {
				t.Log(issue)
			}
			switch c.Want {
			case "none":
				if got != nil || len(issues) != 0 {
					t.Errorf("got %+v, %v: want no names block", got, issues)
				}
			case "error":
				if got != nil || len(issues) != 1 || issues[0].Line != c.Line {
					t.Errorf("got %+v, %v: want one error on line %d", got, issues, c.Line)
				}
			case "names":
				if got == nil || len(issues) != 0 {
					t.Fatalf("got %+v, %v: want a names block", got, issues)
				}
				if !maps.Equal(got.Datasets, c.Names.Datasets) || !maps.Equal(got.Models, c.Names.Models) ||
					!maps.Equal(got.Fields, c.Names.Fields) || !maps.Equal(got.Values, c.Names.Values) {
					t.Errorf("got %+v\nwant %+v", got, c.Names)
				}
			default:
				t.Fatalf("want %q", c.Want)
			}
		})
	}
}

// Of many mistakes in one block, the first 20 are told, and that there are more.
func TestANamesBlockTellsItsMistakesAtOnce(t *testing.T) {
	models := make([]string, 30)
	for i := range models {
		models[i] = fmt.Sprintf("\n\"m%d\": \"\"", i)
	}
	_, issues := ReadNamesBlock([]byte(`<script type="application/anfra-names">{ "models": {` + strings.Join(models, ",") + "} }</script>"))
	if len(issues) != 21 || !strings.Contains(issues[20].Message, "more mistakes than these") {
		t.Errorf("got %d issues: %v", len(issues), issues)
	}
}
