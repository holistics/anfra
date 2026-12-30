package main

import (
	"bytes"
	"os"
	"strings"
	"testing"

	"github.com/holistics/anfra/internal/repoconfig"
	"github.com/holistics/anfra/shared/jsonkit"
)

// runConfig runs `anfra config` with args in the current folder, and decodes
// its JSON result into out.
func runConfig(t *testing.T, out any, args ...string) error {
	t.Helper()
	cmd := newRootCmd()
	var stdout bytes.Buffer
	cmd.SetArgs(append([]string{"config", "--json"}, args...))
	cmd.SetIn(strings.NewReader(""))
	cmd.SetOut(&stdout)
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil {
		return err
	}
	if err := jsonkit.Unmarshal(stdout.Bytes(), out); err != nil {
		t.Fatalf("%v: %s", err, stdout.String())
	}
	return nil
}

func writeSettings(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// show gives each setting's value as the repo runs with it, and what set it.
func TestConfigShow(t *testing.T) {
	dir := inRepo(t).Dir
	writeSettings(t, repoconfig.Path(dir), "query:\n  default:\n    input:\n      timezone: Asia/Tokyo\n  cache:\n    enabled: false\n")
	writeSettings(t, repoconfig.LocalPath(dir), "query:\n  cache:\n    enabled: true\n")
	var got configShowResult
	if err := runConfig(t, &got, "show"); err != nil {
		t.Fatal(err)
	}
	if got.Schema != nil {
		t.Error("the schema is given without --with-schema")
	}
	settings := map[string]configSetting{}
	for _, s := range got.Settings {
		settings[s.Key] = s
	}
	for key, want := range map[string]configSetting{
		"query.default.input.timezone":     {Value: "Asia/Tokyo", SetBy: ".anfra/config.yml"},
		"query.cache.enabled":              {Value: true, SetBy: ".anfra/config.local.yml"},
		"query.default.input.weekStartDay": {Value: "monday", SetBy: "default"},
		"query.default.cache.duration":     {Value: nil, SetBy: "default"},
	} {
		if s := settings[key]; s.Value != want.Value || s.SetBy != want.SetBy {
			t.Errorf("%s = %+v, want %+v", key, s, want)
		}
	}

	if err := runConfig(t, &got, "show", "--with-schema"); err != nil || got.Schema["properties"] == nil {
		t.Errorf("schema = %v, %v", got.Schema, err)
	}
}

// set and unset change config.yml, and answer with the setting as it is now.
func TestConfigSetAndUnset(t *testing.T) {
	dir := inRepo(t).Dir
	for _, tc := range []struct {
		args         []string
		value        any
		needsRestart bool
	}{
		{[]string{"set", "query.default.input.timezone", "Asia/Tokyo"}, "Asia/Tokyo", true},
		{[]string{"set", "query.cache.enabled", "false"}, false, true},
		{[]string{"set", "aql.compiler.version", "v2"}, "v2", false},
		{[]string{"set", "org.url", "https://bi.example.com/o/acme/"}, "https://bi.example.com/o/acme", false},
		{[]string{"unset", "query.cache.enabled"}, true, true},
	} {
		var got configChangeResult
		if err := runConfig(t, &got, tc.args...); err != nil {
			t.Fatalf("%v: %v", tc.args, err)
		}
		if got.Value != tc.value || got.NeedsRestart != tc.needsRestart || got.Key != tc.args[1] {
			t.Errorf("%v = %+v, want %v, restart %v", tc.args, got, tc.value, tc.needsRestart)
		}
	}
	var got configChangeResult
	if err := runConfig(t, &got, "set", "apps.allow_origins", "https://a.example.com", "https://b.example.com"); err != nil {
		t.Fatal(err)
	}
	c, err := repoconfig.Read(dir)
	if err != nil || strings.Join(c.AllowedOrigins(), " ") != "https://a.example.com https://b.example.com" || !c.QueryCacheEnabled() ||
		c.Org.URL != "https://bi.example.com/o/acme" {
		t.Errorf("settings = %+v, %v", c, err)
	}
}

// A setting that this machine's own file sets too keeps that value here, which
// the answer says.
func TestConfigSetUnderALocalSetting(t *testing.T) {
	dir := inRepo(t).Dir
	writeSettings(t, repoconfig.LocalPath(dir), "aql:\n  compiler:\n    version: v2\n")
	var got configChangeResult
	if err := runConfig(t, &got, "set", "aql.compiler.version", "v1"); err != nil {
		t.Fatal(err)
	}
	if got.Value != "v2" || got.SetBy != ".anfra/config.local.yml" || len(got.Hints) != 1 || !strings.Contains(got.Hints[0], ".anfra/config.local.yml") {
		t.Errorf("got %+v", got)
	}
}

// A change that would leave settings anfra can't run with is refused, and the
// file stays as it is.
func TestConfigSetRefuses(t *testing.T) {
	dir := inRepo(t).Dir
	const before = "query:\n  cache:\n    max_duration: 1h\n"
	writeSettings(t, repoconfig.Path(dir), before)
	for want, args := range map[string][]string{
		"Did you mean max_duration?":         {"set", "query.cache.max_duratoin", "1h"},
		"isn't an IANA time zone":            {"set", "query.default.input.timezone", "Mars/Olympus"},
		"more than query.cache.max_duration": {"set", "query.default.cache.duration", "2h"},
		"to true or false":                   {"set", "query.cache.enabled", "yes"},
		"takes one value":                    {"set", "aql.compiler.version", "v1", "v2"},
		"isn't an organization URL":          {"set", "org.url", "https://bi.example.com"},
		"holds settings, not a value":        {"unset", "query.cache"},
	} {
		if err := runConfig(t, nil, args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: err = %v, want one containing %q", args, err, want)
		}
	}
	if b, _ := os.ReadFile(repoconfig.Path(dir)); string(b) != before {
		t.Errorf("the file changed: %q", b)
	}
	t.Chdir(t.TempDir())
	if err := runConfig(t, nil, "show"); err == nil || !strings.Contains(err.Error(), "isn't an anfra repo") {
		t.Errorf("outside a repo: %v", err)
	}
}
