package query

import (
	"context"
	"testing"

	"github.com/holistics/anfra/internal/dataperm"
	"github.com/holistics/anfra/internal/datasource"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/shared/jsonkit"
)

func TestExtractLimit(t *testing.T) {
	braceAQL := "explore {\n  dimensions {\n    products.name\n  }\n}"

	tests := []struct {
		name    string
		in      string
		wantAQL string
		wantLim int
		wantErr bool
	}{
		{
			name:    "no directive",
			in:      "products | select(products.name)",
			wantAQL: "products | select(products.name)",
			wantLim: NoLimit,
		},
		{
			name:    "brace-form with limit on its own line",
			in:      braceAQL + "\nlimit: 5\n",
			wantAQL: braceAQL + "\n", // brace kept, directive gone
			wantLim: 5,
		},
		{
			name:    "limit at end of input, no trailing newline",
			in:      braceAQL + "\nlimit: 100",
			wantAQL: braceAQL,
			wantLim: 100,
		},
		{
			name:    "extra spaces around value",
			in:      braceAQL + "  limit:   42  \n",
			wantAQL: braceAQL + "\n", // trailing newline after the directive is preserved
			wantLim: 42,
		},
		{
			name:    "limit zero is allowed",
			in:      braceAQL + " limit: 0",
			wantAQL: braceAQL,
			wantLim: 0,
		},
		{
			name:    "non-integer limit errors",
			in:      braceAQL + " limit: ten",
			wantErr: true,
		},
		{
			name:    "empty limit errors",
			in:      braceAQL + " limit:\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotAQL, gotLim, err := ExtractLimit(tt.in)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (aql=%q lim=%d)", gotAQL, gotLim)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotAQL != tt.wantAQL {
				t.Errorf("aql:\n got  %q\n want %q", gotAQL, tt.wantAQL)
			}
			if gotLim != tt.wantLim {
				t.Errorf("limit: got %d, want %d", gotLim, tt.wantLim)
			}
		})
	}
}

// The sidecar keys its compile cache by RepoID. One sidecar can serve several
// repos — and, when shared, several tenants — so the ID has to travel on the
// request; without it the sidecar falls back to a process-wide identity and
// distinct repos collide on one cache entry. A local repo sends its directory;
// a managed repo its revision; never both.
func TestCompileRequestCarriesTheRepo(t *testing.T) {
	sources := datasource.Set{"demo": {Name: "demo", DBType: "postgresql"}}
	dir := t.TempDir()
	local := repo.Local{Dir: dir, ID: "sales-1a2b3c4d"}.Repo()
	revision, err := repo.Managed("0b6f1c2e-8d4a-4f3b-9a1e-2c3d4e5f6a7b",
		"0b6f1c2e-8d4a-4f3b-9a1e-2c3d4e5f6a7b@0123456789abcdef0123456789abcdef01234567")
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		r    repo.Repo
		want map[string]any
	}{
		"local": {local, map[string]any{"repoId": "sales-1a2b3c4d", "repoPath": dir}},
		"revision": {revision, map[string]any{"repoId": "0b6f1c2e-8d4a-4f3b-9a1e-2c3d4e5f6a7b",
			"revision": "0b6f1c2e-8d4a-4f3b-9a1e-2c3d4e5f6a7b@0123456789abcdef0123456789abcdef01234567"}},
	} {
		req, err := CompileRequest(context.Background(), Source{Repo: tc.r, DataSources: sources}, "ecommerce", "products | select(products.name)")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		raw, err := jsonkit.Marshal(req)
		if err != nil {
			t.Fatalf("%s: marshal: %v", name, err)
		}
		var wire map[string]any
		if err := jsonkit.Unmarshal(raw, &wire); err != nil {
			t.Fatalf("%s: unmarshal: %v", name, err)
		}
		for _, key := range []string{"repoId", "repoPath", "revision"} {
			if got, want := wire[key], tc.want[key]; got != want {
				t.Errorf("%s: wire %s = %v, want %v", name, key, got, want)
			}
		}
		if files, sent := wire["files"].([]any); sent != (name == "local") || len(files) != 0 {
			t.Errorf("%s: wire files = %v, want an empty list for a local repo, none for a revision", name, wire["files"])
		}
		if ds, ok := wire["dataSources"].(map[string]any)["demo"].(map[string]any); !ok || ds["dbtype"] != "postgresql" {
			t.Errorf("%s: wire dataSources = %v", name, wire["dataSources"])
		}
	}
}

// The compiler choice travels on every request, both ways: anfra-node defaults
// to v2, so a source that says legacy must still say so on the wire.
func TestCompileRequestCarriesTheCompiler(t *testing.T) {
	sources := datasource.Set{"demo": {Name: "demo", DBType: "postgresql"}}
	dir := t.TempDir()
	local := repo.Local{Dir: dir, ID: "sales-1a2b3c4d"}.Repo()
	for _, v2 := range []bool{false, true} {
		req, err := CompileRequest(context.Background(), Source{Repo: local, DataSources: sources, UseV2Compiler: v2}, "ecommerce", "products | select(products.name)")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := jsonkit.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			Options map[string]any `json:"options"`
		}
		if err := jsonkit.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if got, ok := wire.Options["useV2Compiler"]; !ok || got != v2 {
			t.Errorf("v2=%v: wire options.useV2Compiler = %v (present %v)", v2, got, ok)
		}
	}
}

// A governed caller's query may call no SQL passthrough function of its own: no
// rule applies to the SQL it passes through. It is sent both ways, since
// anfra-node allows them when told nothing.
func TestCompileRequestAllowsPassthroughOnlyUngoverned(t *testing.T) {
	sources := datasource.Set{"demo": {Name: "demo", DBType: "postgresql"}}
	dir := t.TempDir()
	local := repo.Local{Dir: dir, ID: "sales-1a2b3c4d"}.Repo()
	for name, tc := range map[string]struct {
		perms dataperm.Set
		allow bool
	}{
		"ungoverned":                {dataperm.Ungoverned(), true},
		"governed":                  {dataperm.Governed(nil), false},
		"governed, with attributes": {dataperm.Governed(dataperm.Attributes{"region": "EU"}), false},
	} {
		req, err := CompileRequest(context.Background(), Source{Repo: local, DataSources: sources, DataPerms: tc.perms}, "ecommerce", "products | select(products.name)")
		if err != nil {
			t.Fatal(err)
		}
		raw, err := jsonkit.Marshal(req)
		if err != nil {
			t.Fatal(err)
		}
		var wire struct {
			Options map[string]any `json:"options"`
		}
		if err := jsonkit.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if got, ok := wire.Options["allowAdhocSqlPassthroughFunctions"]; !ok || got != tc.allow {
			t.Errorf("%s: wire options.allowAdhocSqlPassthroughFunctions = %v (present %v), want %v", name, got, ok, tc.allow)
		}
	}
}

func TestEngineTimezone(t *testing.T) {
	for in, want := range map[string]string{
		"UTC": "Etc/UTC", "utc": "Etc/UTC", "GMT": "Etc/UTC", "gmt": "Etc/UTC",
		"Etc/UTC": "Etc/UTC", "Etc/GMT": "Etc/GMT", "Asia/Ho_Chi_Minh": "Asia/Ho_Chi_Minh",
	} {
		if got := engineTimezone(in); got != want {
			t.Errorf("engineTimezone(%q) = %q, want %q", in, got, want)
		}
	}
}
