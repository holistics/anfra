package appdeclaration_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/appdeclaration"
	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/internal/sidecar/anfranode/anfranodetest"
)

// What app.extract refuses of the Data App SDK's calls is anfra-node's copy of the SDK's signatures.
// These tests hold the two together: a fixture app that passes every literal extract refuses runs
// against the SDK as it is built here, and is read by extract, so a signature the SDK changes, or
// one extract keeps, fails the one that moved.

// sdkHasTemplateCalls is whether the SDK has Anfra.aql, aql.join, aql.raw, Anfra.dataset and strict
// mode (#85). It does not yet, so only extract reads that fixture. When #85 lands,
// TestTemplateCallsAreNotInTheSDKYet fails and says to set this: from then the SDK runs the fixture too.
const sdkHasTemplateCalls = false

func fixture(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "sdk", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func TestEveryCallExtractReadsRunsAgainstTheSDK(t *testing.T) {
	res, err := reader(t).Read(context.Background(), []byte(fixture(t, "sdk-calls.html")), sales)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Problems) != 0 {
		t.Fatalf("the SDK refuses a call extract recognizes: %+v", res.Problems)
	}
	app := res.Apps[0]
	for key, want := range map[string]int{"queries": 2, "filters": 2, "dateDrills": 2, "mappings": 2} {
		got := 0
		switch v := app[key].(type) {
		case map[string]any:
			got = len(v)
		case []any:
			got = len(v)
		}
		if got != want {
			t.Errorf("the app declares %d %s, want %d: %+v", got, key, want, app[key])
		}
	}
}

// extract reads no call of the SDK, only the literals a strict template must not pass: the dataset
// and aql of createQuery, the field and dataset of createFilter, the field of mapControl's options.
// The fixture passes each of them as a literal, and the SDK accepts them above, so extract reports
// each, on the line that passes it. A signature the SDK moves, or a key extract stops recognizing,
// changes this list.
func TestEveryLiteralArgumentExtractRefusesIsReported(t *testing.T) {
	html := fixture(t, "sdk-calls.html")
	res, err := anfranodetest.Start(t).AppExtract(context.Background(), html)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(html, "\n")
	lineOf := func(prefix string) int {
		for i, l := range lines {
			if strings.Contains(l, prefix) {
				return i + 1
			}
		}
		t.Fatalf("no fixture line has %q", prefix)
		return 0
	}
	want := []int{
		lineOf("app.createQuery('revenue'"), lineOf("app.createQuery('revenue'"),
		lineOf("app.createQuery('detail'"), lineOf("app.createQuery('detail'"),
		lineOf("app.createFilter('status'"), lineOf("app.createFilter('status'"),
		lineOf("app.mapControl("),
	}
	var got []int
	for _, p := range res.Problems {
		if p.Code != anfranode.ProblemLiteralArgument {
			t.Errorf("problem %+v, want only %s", p, anfranode.ProblemLiteralArgument)
		}
		got = append(got, p.Line)
	}
	if !slices.Equal(got, want) {
		t.Errorf("literal_argument lines = %v, want %v: %+v", got, want, res.Problems)
	}
}

// The calls #85 adds to the SDK, read by extract: every reference, and no problem at all, since a
// strict app builds its queries and filters from handles and fragments.
func TestTemplateCallsAreRead(t *testing.T) {
	html := fixture(t, "sdk-template-calls.html")
	res, err := anfranodetest.Start(t).AppExtract(context.Background(), html)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Strict {
		t.Error("createApp({ strict: true }) is not read as strict")
	}
	var handles []string
	for _, d := range res.Datasets {
		handles = append(handles, d.Span.Of(html))
	}
	if !slices.Equal(handles, []string{"sales"}) {
		t.Errorf("dataset handles = %v", handles)
	}
	var texts []string
	for _, f := range res.Fragments {
		texts = append(texts, f.Span.Of(html))
	}
	wantTexts := []string{
		"sum(orders.amount)",
		"count(orders.id)",
		"orders.status == ${'completed'}",
		"orders.amount > ${Anfra.aql.raw('100')}",
		"orders | select(${columns})",
		"orders.status",
	}
	if !slices.Equal(texts, wantTexts) {
		t.Errorf("fragments = %q, want %q", texts, wantTexts)
	}
	if len(res.Raws) != 1 || res.Raws[0].Span.Of(html) != "Anfra.aql.raw('100')" {
		t.Errorf("raws = %+v", res.Raws)
	}
	if len(res.Problems) != 0 {
		t.Errorf("problems = %+v", res.Problems)
	}
}

// The SDK has none of the template calls until #85. This holds that fact, so that #85 can't land
// without the fixture starting to run against it.
func TestTemplateCallsAreNotInTheSDKYet(t *testing.T) {
	res, err := reader(t).Read(context.Background(), []byte(fixture(t, "sdk-template-calls.html")), sales)
	if err != nil {
		t.Fatal(err)
	}
	if sdkHasTemplateCalls {
		if len(res.Problems) != 0 {
			t.Errorf("the SDK refuses a call a strict template writes: %+v", res.Problems)
		}
		return
	}
	html := fixture(t, "sdk-template-calls.html")
	at := strings.Index(html, "Anfra.dataset(")
	if at < 0 {
		t.Fatal("the fixture has no Anfra.dataset call")
	}
	line := 1 + strings.Count(html[:at], "\n")
	want := []appdeclaration.Problem{{Kind: appdeclaration.ScriptError, Message: "TypeError: not a function", Line: line}}
	if !slices.Equal(res.Problems, want) {
		t.Errorf("the SDK fails the template calls differently than by lacking Anfra.dataset, or now runs them (#85: then set sdkHasTemplateCalls to true, so this fixture is checked against it): %+v, want %+v", res.Problems, want)
	}
}
