package docs

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/command"
	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/docs"
	"github.com/holistics/anfra/internal/errcode"
	"github.com/holistics/anfra/shared/apikit"
	"github.com/holistics/anfra/shared/apperr"
)

// TestMain points the docs at an asset of a few pages, which docs.Load reads
// on the first command.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "anfra-docs-test")
	if err != nil {
		panic(err)
	}
	code := func() int {
		defer os.RemoveAll(dir)
		file := filepath.Join(dir, "docs.gob.gz")
		if err := writeTestAsset(file); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		os.Setenv("ANFRA_DOCS_ASSET", file)
		return m.Run()
	}()
	os.Exit(code)
}

func writeTestAsset(file string) error {
	page := func(id, title, url, text string, webAnchors ...string) docs.Page {
		return docs.Page{ID: id, Title: title, Description: "About " + title + ".", URL: url, WebAnchors: webAnchors, Text: text, Chunks: docs.Chunks(text)}
	}
	c := docs.Corpus{
		Versions: []docs.Version{
			{Bundle: "amql-guides", Source: "amql", Commit: "25fad81859910794bdea50a0e7be04d077012914"},
			{Bundle: "anfra-docs", Source: "anfra", Tag: "docs-2026.12.06", Commit: "1209272"},
		},
		Folders: []docs.Folder{{ID: "amql:/aql/cookbook/"}, {ID: "anfra:/data-apps/"}},
		Pages: []docs.Page{
			page("amql:/aql/cookbook/rank", "Ranking", "https://amql.org/docs/aql/cookbook/rank",
				"Rank products by revenue.\n\n## Top products\n\nKeep the top 10 products by revenue.\n"),
			page("amql:/reference/aql/functions/time/running_total", "running_total", "https://amql.org/docs/reference/aql/functions/time/running_total",
				"Sums a metric over time, as a running total.\n\n## Syntax\n\n```aql\nrunning_total(measure)\n```\n", "syntax"),
			page("anfra:/data-apps/interactions", "Add interactions", "https://anfra.ai/docs/data-apps/interactions",
				"Make charts interact.\n\n## 4. Add a cross-filter\n\n### Wire the click\n\nA click filters the other chart.\n\n### Clear the filter\n\nA second click clears it.\n"),
		},
		Names: []docs.Name{
			{Name: "rank", Kind: docs.NameFunction, ID: "amql:/aql/cookbook/rank"},
			{Name: "Rank", Kind: docs.NameType, ID: "anfra:/data-apps/interactions#4-add-a-cross-filter"},
			{Name: "Rank.label", Kind: docs.NameField, ID: "anfra:/data-apps/interactions#4-add-a-cross-filter", About: "The rank's label."},
			{Name: "running_total", Kind: docs.NameFunction, ID: "amql:/reference/aql/functions/time/running_total"},
			{Name: "Total.label", Kind: docs.NameField, ID: "amql:/reference/aql/functions/time/running_total#syntax"},
		},
	}
	var b bytes.Buffer
	if err := docs.WriteAsset(&b, c); err != nil {
		return err
	}
	return os.WriteFile(file, b.Bytes(), 0o600)
}

// invoke runs a docs command as its op, in strict mode, which fails an
// answer that its schema doesn't describe. It returns the answer as
// markdown, at the CLI and over MCP, and its verdict.
func invoke(t *testing.T, c command.Command, input string) (cli, mcp string, valid bool) {
	t.Helper()
	reg := apikit.NewRegistry(apikit.RegistryConfig[command.CommandContext, command.CommandContext]{Namespace: errcode.NS})
	reg.Group("core", "The core commands.")
	c.Register(reg)
	rt := apikit.NewRuntime()
	rt.Strict, rt.Implied = true, command.HostMistakes
	o, _ := reg.Lookup(command.OpName(c.Name()))
	out, err := o.Invoke(context.Background(), rt, command.CommandContext{DataPerms: dataperm.Ungoverned()}, []byte(input))
	if err != nil {
		t.Fatalf("%s %s: %v", c.Name(), input, err)
	}
	if valid, err = c.Valid(out); err != nil {
		t.Fatal(err)
	}
	md := out.(apikit.MarkdownOutput)
	return md.Markdown(apikit.SurfaceCLI), md.Markdown(apikit.SurfaceMCP), valid
}

func TestOutline(t *testing.T) {
	tests := []struct {
		name, input, want string
		valid             bool
	}{
		{
			name:  "every folder",
			input: `{}`,
			want:  "amql:/aql/cookbook/: rank (Ranking)\namql:/reference/aql/functions/time/: running_total\nanfra:/data-apps/: interactions (Add interactions)\n",
			valid: true,
		},
		{
			name:  "a folder, a page by its name, and an id that isn't found",
			input: `{"ids": ["amql:/aql/cookbook", "running_total", "anfra:/data-apps/interactions", "amql:/nowhere"]}`,
			want: "amql:/aql/cookbook/: rank (Ranking)\n\n" +
				"# running_total (amql:/reference/aql/functions/time/running_total)\n- #syntax: Syntax\n\n" +
				"# Add interactions (anfra:/data-apps/interactions)\n- #4-add-a-cross-filter: 4. Add a cross-filter\n    h3: Wire the click, Clear the filter\n\n" +
				"amql:/nowhere wasn't found. This anfra's docs have no such page. If a skill linked it, the skill may be newer than this anfra, so ask the user to run `anfra update`.\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, valid := invoke(t, Outline, tt.input)
			if got != tt.want || valid != tt.valid {
				t.Errorf("got (valid %v):\n%s\nwant (valid %v):\n%s", valid, got, tt.valid, tt.want)
			}
		})
	}
}

func TestSearch(t *testing.T) {
	cli, mcp, _ := invoke(t, Search, `{"queries": ["running total"]}`)
	hits := "## amql\n- amql:/reference/aql/functions/time/running_total#syntax: running_total › Syntax\n  Sums a metric over time, as a running total.\n\n"
	if want := hits + "Read any hit with: anfra docs read <id>...\n"; cli != want {
		t.Errorf("at the CLI:\n%s\nwant:\n%s", cli, want)
	}
	if want := hits + "Read any hit with the core.docs.read tool.\n"; mcp != want {
		t.Errorf("over MCP:\n%s\nwant:\n%s", mcp, want)
	}

	cli, _, _ = invoke(t, Search, `{"queries": ["warehouse"]}`)
	if want := "No docs matched. Try other words, a function's name, or fewer words.\nOr list the docs' folders and their pages with `anfra docs outline`.\n"; cli != want {
		t.Errorf("nothing matched:\n%s\nwant:\n%s", cli, want)
	}
}

func TestSearchRefusesAQueryWithoutWords(t *testing.T) {
	err := Search.Check([]byte(`{"queries": ["running", "-rank"]}`))
	if apperr.From(err).Code != apperr.ValidationFailed.Code() {
		t.Errorf("a query that only excludes words gave %v, want validation_failed", err)
	}
}

func TestMCPInstructions(t *testing.T) {
	got := MCPInstructions()
	for _, want := range []string{
		"core.docs.search", "core.docs.read", "core.docs.outline",
		"- amql: the AML and AQL docs (amql-guides at 25fad81)\n",
		"- anfra: the anfra docs (anfra-docs at docs-2026.12.06)\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the instructions don't contain %q:\n%s", want, got)
		}
	}
}

func TestRead(t *testing.T) {
	got, _, valid := invoke(t, Read, `{"ids": ["amql:/reference/aql/functions/time/running_total#syntax", "amql:/aql/rank", "amql:/aql/moving_median"]}`)
	want := "<doc id=\"amql:/reference/aql/functions/time/running_total#syntax\" title=\"running_total\" url=\"https://amql.org/docs/reference/aql/functions/time/running_total#syntax\">\n" +
		"Sums a metric over time, as a running total.\n\n## Syntax\n\n```aql\nrunning_total(measure)\n```\n</doc>\n\n" +
		"amql:/aql/rank isn't a page. It may mean one of these candidates. Read the one you need with: anfra docs read <id>...\n- amql:/aql/cookbook/rank: Ranking\n\n" +
		"amql:/aql/moving_median wasn't found. This anfra's docs have no such page. If a skill linked it, the skill may be newer than this anfra, so ask the user to run `anfra update`.\n"
	if got != want || valid {
		t.Errorf("got (valid %v):\n%s\nwant (valid false):\n%s", valid, got, want)
	}
}

func TestASharedNameListsWhatItMayMean(t *testing.T) {
	const (
		// The two names differ only in case, so only their ids tell them apart.
		rank = "\n- rank (function, amql:/aql/cookbook/rank): About Ranking.\n" +
			"- Rank (type, anfra:/data-apps/interactions#4-add-a-cross-filter): Add interactions › 4. Add a cross-filter\n"
		label = "\n- Rank.label (field, anfra:/data-apps/interactions#4-add-a-cross-filter): The rank's label.\n" +
			"- Total.label (field, amql:/reference/aql/functions/time/running_total#syntax): running_total › Syntax\n"
	)
	tests := []struct {
		command              command.Command
		name, cli, mcp, list string
	}{
		{Read, "rank", "Read the one you need with: anfra docs read <id>...", "Read the one you need with the core.docs.read tool.", rank},
		{Read, "label", "Read the one you need with: anfra docs read <id or name>...", "Read the one you need with the core.docs.read tool.", label},
		{Outline, "label", "Outline the one you need with: anfra docs outline <id or name>...", "Outline the one you need with the core.docs.outline tool.", label},
	}
	for _, tt := range tests {
		cli, mcp, valid := invoke(t, tt.command, `{"ids": ["`+tt.name+`"]}`)
		if want := tt.name + " names 2 things. " + tt.cli + tt.list; cli != want {
			t.Errorf("%s at the CLI:\n%s\nwant:\n%s", tt.command.Name(), cli, want)
		}
		if want := tt.name + " names 2 things. " + tt.mcp + tt.list; mcp != want {
			t.Errorf("%s over MCP:\n%s\nwant:\n%s", tt.command.Name(), mcp, want)
		}
		if !valid {
			t.Errorf("%s: invalid, want valid", tt.command.Name())
		}
	}
}
