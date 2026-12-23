package usagestats

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/usagestats/samples"
)

var testEnv = Environment{AnfraVersion: "0.27.0", OS: "linux", Arch: "amd64"}

// A string field with no list of values can't be defined: it could hold a name
// or a path.
func TestDefineRefuses(t *testing.T) {
	type freeText struct {
		Path string `json:"path" doc:"a path"`
	}
	type freeTexts struct {
		Names []string `json:"names" doc:"names"`
	}
	type undocumented struct {
		OK bool `json:"ok"`
	}
	type noSuchList struct {
		X string `json:"x" list:"nope" doc:"x"`
	}
	type nested struct {
		X struct{ Y string } `json:"x" doc:"x"`
	}
	type anything struct {
		X any `json:"x" doc:"x"`
	}
	refuses := func(name string, define func()) {
		t.Helper()
		defer func() {
			if recover() == nil {
				t.Errorf("%s: defined", name)
			}
		}()
		define()
	}
	refuses("free text", func() { Define[freeText]("test.free", 1, "x") })
	refuses("a list of free text", func() { Define[freeTexts]("test.frees", 1, "x") })
	refuses("no doc", func() { Define[undocumented]("test.undocumented", 1, "x") })
	refuses("an unknown list", func() { Define[noSuchList]("test.list", 1, "x") })
	refuses("a struct", func() { Define[nested]("test.nested", 1, "x") })
	refuses("any", func() { Define[anything]("test.any", 1, "x") })
	refuses("a bad name", func() { Define[AppOpenedFields]("Opened", 1, "x") })
	refuses("a duplicate", func() { Define[AppOpenedFields]("app.opened", 1, "x") })
}

func TestNewKeepsOnlyListedValues(t *testing.T) {
	env := testEnv
	env.Agent, env.OS = "acme-internal-agent", "plan9"
	e, err := New(RepoDescribed, time.Now(), env, RepoDescribedFields{SourceTypes: []string{"postgresql", "acme_db", "postgresql", "other_db"}})
	if err != nil {
		t.Fatal(err)
	}
	line, err := e.Line()
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(line), "acme") || strings.Contains(string(line), "plan9") {
		t.Errorf("an unlisted value was kept: %s", line)
	}
	if got := string(e.Fields); got != `{"source_types":["other","postgresql"],"data_apps":0}` {
		t.Errorf("fields = %s", got)
	}
	if _, err := Parse(line); err != nil {
		t.Errorf("its own line is refused: %v", err)
	}
	// A value anfra chooses itself is a bug when it isn't listed, not Other.
	if _, err := New(CommandRan, time.Now(), testEnv, CommandRanFields{Command: "query", Door: "window", Outcome: "ok"}); err == nil {
		t.Error("an unlisted door was taken")
	}
}

func TestSamples(t *testing.T) {
	all := samples.Events()
	for _, d := range Definitions() {
		name := fmt.Sprintf("%s.v%d.json", d.Name, d.Version)
		raw, ok := all[name]
		if !ok {
			t.Errorf("no sample %s", name)
			continue
		}
		delete(all, name)
		e, err := Parse(raw)
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if e.Name != d.Name || e.Version != d.Version {
			t.Errorf("%s holds %s version %d", name, e.Name, e.Version)
		}
	}
	for name := range all {
		t.Errorf("sample %s is of no event", name)
	}
}

func TestParseRefuses(t *testing.T) {
	good := string(samples.Events()["command.ran.v1.json"])
	for name, r := range map[string][2]string{
		"an unknown event":            {`"command.ran"`, `"command.typed"`},
		"an unknown version":          {`"version": 1`, `"version": 9`},
		"an unknown field":            {`"door": "cli"`, `"door": "cli", "sql": "select 1"`},
		"an unknown envelope field":   {`"ci": false`, `"ci": false, "host": "x"`},
		"an unlisted value":           {`"validate"`, `"orders"`},
		"an unlisted agent":           {`"claude_code"`, `"my-agent"`},
		"a version that is something": {`"0.27.0"`, `"/Users/x"`},
		"a missing number":            {`, "duration_ms": 840`, ``},
		"a null number":               {`"duration_ms": 840`, `"duration_ms": null`},
		"a missing boolean":           {`"ci": false,`, ``},
		"a null boolean":              {`"ci": false`, `"ci": null`},
		"an id that isn't one":        {`"0b7e4d2c-9a31-4f6e-8c55-2d1f0e9a7b64"`, `"orders"`},
	} {
		bad := strings.Replace(good, r[0], r[1], 1)
		if bad == good {
			t.Fatalf("%s: nothing replaced", name)
		}
		if _, err := Parse([]byte(bad)); err == nil {
			t.Errorf("%s: taken", name)
		}
	}
}

// An event with no required field is no reason to take null for its fields.
func TestParseRefusesNullFields(t *testing.T) {
	good := string(samples.Events()["app.opened.v1.json"])
	bad := strings.Replace(good, `"fields": {}`, `"fields": null`, 1)
	if bad == good {
		t.Fatal("nothing replaced")
	}
	if _, err := Parse([]byte(bad)); err == nil {
		t.Error("taken")
	}
}

func TestBatchShape(t *testing.T) {
	b, err := jsonkit.Marshal(Batch{InstallID: "i", BatchSeq: 42})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); got != `{"install_id":"i","batch_seq":42,"dropped_since_last":0,"events":[]}` {
		t.Errorf("batch = %s", got)
	}
}
