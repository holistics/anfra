package repoconfig

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/holistics/anfra/shared/repoconfig"
)

const initFile = `# This repo's anfra settings: committed, and free of credentials.
query:
  # What a query gets when it sets none of its own.
  default:
    input:
      timezone: Etc/UTC
      weekStartDay: monday
    cache:
      # duration: 10m   # cache each query's result
  # Defaults a query can't change.
  locked_defaults: []
  cache:
    enabled: true
    max_duration: 168h
`

const origins = "apps:\n  allow_origins:\n    # charts\n    - https://a.example.com # ours\n    # maps\n    - https://b.example.com\n  plugins:\n    export:\n      enabled: false\n"

// An edit changes the setting's own lines and nothing else: comments, order,
// other settings, and quoting survive. What anfra won't guess at is refused.
func TestEdit(t *testing.T) {
	const url = "https://bi.example.com/o/acme"
	replaced := func(in, old, new string) string {
		if !strings.Contains(in, old) {
			t.Fatalf("%q isn't in %q", old, in)
		}
		return strings.Replace(in, old, new, 1)
	}
	for name, tc := range map[string]struct {
		in    string
		key   repoconfig.Key
		value any    // nil removes the setting
		want  string // "" for a refusal
	}{
		"no file":          {"", "org.url", url, "# This repo's anfra settings: committed, and free of credentials.\norg:\n  url: " + url + "\n"},
		"comments only":    {"# mine\n", "org.url", url, "# mine\norg:\n  url: " + url + "\n"},
		"no section":       {"apps:\n    dir: dash # four spaces\n", "org.url", url, "apps:\n    dir: dash # four spaces\norg:\n  url: " + url + "\n"},
		"no final newline": {"apps:\n  dir: dash", "org.url", url, "apps:\n  dir: dash\norg:\n  url: " + url + "\n"},
		"plain": {"# top\norg:\n  url: https://old.example.com/o/x # where\nother: 1\n", "org.url", url,
			"# top\norg:\n  url: " + url + " # where\nother: 1\n"},
		"double quoted":                    {"org:\n    url: \"https://old.example.com/o/x\\u0020\" # q\n", "org.url", url, "org:\n    url: " + url + " # q\n"},
		"single quotes":                    {"org:\n  url: 'https://o.example.com/o/it''s'\n  more: x\n", "org.url", url, "org:\n  url: " + url + "\n  more: x\n"},
		"after unicode":                    {"# café\norg:\n  url: https://old.example.com/o/x\n", "org.url", url, "# café\norg:\n  url: " + url + "\n"},
		"crlf":                             {"org:\r\n  url: https://old.example.com/o/x\r\n", "org.url", url, "org:\r\n  url: " + url + "\r\n"},
		"no key":                           {"org:\n  other: 1\n", "org.url", url, "org:\n  url: " + url + "\n  other: 1\n"},
		"no value":                         {"org:\n  url: # to do\n", "org.url", url, "org:\n  url: " + url + " # to do\n"},
		"empty section":                    {initFile, "query.default.cache.duration", "10m", replaced(initFile, "    cache:\n", "    cache:\n      duration: 10m\n")},
		"nested section":                   {"query:\n    cache:\n        enabled: true\n", "query.default.input.timezone", "Etc/UTC", "query:\n    default:\n      input:\n        timezone: Etc/UTC\n    cache:\n        enabled: true\n"},
		"a boolean":                        {initFile, "query.cache.enabled", false, replaced(initFile, "enabled: true", "enabled: false")},
		"a text that looks like a boolean": {"org:\n  url: x\n", "org.url", "true", "org:\n  url: \"true\"\n"},
		"a list on one line": {initFile, "query.locked_defaults", []string{"input.timezone", "input.weekStartDay"},
			replaced(initFile, "locked_defaults: []", "locked_defaults: [input.timezone, input.weekStartDay]")},
		"an item added to a list": {origins, "apps.allow_origins", []string{"https://a.example.com", "https://b.example.com", "https://c.example.com"},
			replaced(origins, "https://b.example.com\n", "https://b.example.com\n    - https://c.example.com\n")},
		"an item removed from a list": {origins, "apps.allow_origins", []string{"https://b.example.com"},
			replaced(origins, "    - https://a.example.com # ours\n", "")},
		"a list in another order": {"apps:\n  allow_origins:\n    - https://a.example.com\n    - https://b.example.com\n", "apps.allow_origins", []string{"https://b.example.com", "https://a.example.com"},
			"apps:\n  allow_origins: ['https://b.example.com', 'https://a.example.com']\n"},
		"unset":               {initFile, "query.default.input.timezone", nil, replaced(initFile, "      timezone: Etc/UTC\n", "")},
		"unset a list":        {"apps:\n  allow_origins:\n    - https://a.example.com\n    - https://b.example.com\n", "apps.allow_origins", nil, "apps:\n"},
		"unset, never set":    {initFile, "org.url", nil, initFile},
		"flow section":        {"org: {url: x}\n", "org.url", url, ""},
		"multi-line":          {"org:\n  url: >\n    https://old\n", "org.url", url, ""},
		"unset, multi-line":   {"org:\n  url: >\n    https://old\n", "org.url", nil, ""},
		"a list over lines":   {"apps:\n  allow_origins: [\n    https://a.example.com,\n  ]\n", "apps.allow_origins", nil, ""},
		"flow top level":      {"{org: {url: x}}\n", "org.url", url, ""},
		"not a mapping":       {"- a\n", "org.url", url, ""},
		"a value over a list": {origins, "apps.allow_origins", "x", ""},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := edit([]byte(tc.in), tc.key, tc.value)
			if tc.want == "" {
				if err == nil {
					t.Errorf("edited to %q, want a refusal", got)
				}
				return
			}
			if err != nil || string(got) != tc.want {
				t.Errorf("got %q, %v\nwant %q", got, err, tc.want)
			}
		})
	}
}

// A refused edit names the value to set, and changes nothing. A held lock
// refuses, as git's does.
func TestSetRefusesSafely(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yml")
	const flow = "org: {url: x}\n"
	if err := os.WriteFile(path, []byte(flow), 0o600); err != nil {
		t.Fatal(err)
	}
	err := Set(path, "org.url", "https://bi.example.com/o/acme")
	if err == nil || !strings.Contains(err.Error(), "Set org.url to https://bi.example.com/o/acme yourself") {
		t.Errorf("err = %v, want the value to set by hand", err)
	}
	if err := Unset(path, "org.url"); err == nil || !strings.Contains(err.Error(), "Remove org.url yourself") {
		t.Errorf("err = %v, want the setting to remove by hand", err)
	}
	if b, _ := os.ReadFile(path); string(b) != flow {
		t.Errorf("a refused edit changed the file: %q", b)
	}

	if err := os.WriteFile(path+".lock", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("x: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Set(path, "org.url", "https://bi.example.com/o/acme"); err == nil || !strings.Contains(err.Error(), "it's locked") {
		t.Errorf("err = %v, want the held lock refused", err)
	}
}

// A block added to a file saved on Windows (CRLF) is CRLF too: the file keeps
// its line ending, as an editor does; an LF file stays LF.
func TestEditKeepsLineEnding(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("config.yml keeps CRLF on Windows only")
	}
	for _, eol := range []string{"\r\n", "\n"} {
		in := "# Our settings" + eol + "query:" + eol + "  cache:" + eol + "    enabled: true" + eol
		got, err := edit([]byte(in), "org.url", "https://x/o/a")
		if err != nil {
			t.Fatal(err)
		}
		if want := in + "org:" + eol + "  url: https://x/o/a" + eol; string(got) != want {
			t.Errorf("%q: got %q, want %q", eol, got, want)
		}
	}
}
