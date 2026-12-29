package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/internal/experimental/observability/stack"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/shared/apperr"
)

// runObservabilityInit runs `anfra experimental observability init`, answering its result.
func runObservabilityInit(t *testing.T) (observabilityInitResult, error) {
	t.Helper()
	t.Cleanup(resetOutput)
	cmd := newRootCmd()
	cmd.SetArgs([]string{"experimental", "observability", "init", "--yaml"})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&bytes.Buffer{})
	if err := cmd.Execute(); err != nil {
		return observabilityInitResult{}, err
	}
	var r observabilityInitResult
	if err := yaml.Unmarshal(out.Bytes(), &r); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return r, nil
}

// inRepo runs the test in a new repo, with an ANFRA_HOME of its own and no
// endpoint set, and is the repo.
func inRepo(t *testing.T) repo.Local {
	t.Helper()
	t.Setenv("ANFRA_HOME", t.TempDir())
	for _, k := range []string{"ANFRA_EXPERIMENTAL_OBSERVABILITY", "OTEL_SDK_DISABLED", "OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
		t.Setenv(k, "")
		_ = os.Unsetenv(k)
	}
	dir := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(dir, repo.ConfigDirName), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	return repo.Resolve(dir)
}

// init writes the repo's compose file into its state folder, named for the
// repo, and says what to do next, changing no setting: the endpoint is the
// user's to set, in .anfra/config.local.yml.
func TestObservabilityInitWritesTheComposeFile(t *testing.T) {
	r := inRepo(t)
	res, err := runObservabilityInit(t)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(r.DataDir, "observability", "compose.yaml")
	if len(res.Files) != 1 || res.Files[0].Path != want || res.Files[0].Change != "created" {
		t.Fatalf("files %+v, want %s created", res.Files, want)
	}
	b, _ := os.ReadFile(want)
	if !strings.Contains(string(b), "name: "+stack.Name(r.ID)+"\n") {
		t.Errorf("the compose file isn't named for the repo:\n%s", b)
	}
	ports, _ := stack.PortsIn(want)
	hints := strings.Join(res.Hints, "\n")
	for _, s := range []string{"docker compose -f " + want + " up -d", "experimental: {observability: {enabled: true, endpoint: " + ports.Endpoint() + "}}", ".anfra/config.local.yml", "anfra status"} {
		if !strings.Contains(hints, s) {
			t.Errorf("hints lack %q:\n%s", s, hints)
		}
	}
	if _, err := os.Stat(filepath.Join(r.Dir, ".anfra", "config.local.yml")); !os.IsNotExist(err) {
		t.Errorf("init wrote config.local.yml: %v", err)
	}

	if res, err = runObservabilityInit(t); err != nil || res.Files[0].Change != "unchanged" {
		t.Errorf("again: %+v, %v; want unchanged", res.Files, err)
	}
}

// A second repo's stack takes other ports than the first's, even while the
// first is stopped, so both can run.
func TestObservabilityInitGivesEachRepoItsOwnPorts(t *testing.T) {
	first := inRepo(t)
	if _, err := runObservabilityInit(t); err != nil {
		t.Fatal(err)
	}
	second := filepath.Join(t.TempDir(), "shop")
	if err := os.MkdirAll(filepath.Join(second, repo.ConfigDirName), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Chdir(second)
	res, err := runObservabilityInit(t)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := stack.PortsIn(filepath.Join(first.DataDir, "observability", "compose.yaml"))
	b, _ := stack.PortsIn(res.Files[0].Path)
	for _, p := range b.List() {
		if slices.Contains(a.List(), p) {
			t.Errorf("both stacks publish port %d: %+v, %+v", p, a, b)
		}
	}
}

// Outside a repo, init refuses: each repo has its own stack.
func TestObservabilityInitNeedsARepo(t *testing.T) {
	t.Setenv("ANFRA_HOME", t.TempDir())
	t.Chdir(t.TempDir())
	_, err := runObservabilityInit(t)
	if got := apperr.From(err).Code; got != clierr.PreconditionFailed.Code() || !strings.Contains(err.Error(), "isn't an anfra repo") {
		t.Errorf("err %v (%s), want a precondition", err, got)
	}
}

// A compose.yaml anfra didn't write is refused, and left as it was.
func TestObservabilityInitLeavesSomeoneElsesFile(t *testing.T) {
	r := inRepo(t)
	dir := filepath.Join(r.DataDir, "observability")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	theirs := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(theirs, []byte("services: {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := runObservabilityInit(t)
	if got := apperr.From(err).Code; got != clierr.PreconditionFailed.Code() || !strings.Contains(err.Error(), "didn't write") {
		t.Errorf("err %v (%s), want a precondition naming the file", err, got)
	}
	if b, _ := os.ReadFile(theirs); string(b) != "services: {}\n" {
		t.Errorf("their file changed: %q", b)
	}
}

// allow refuses an address that isn't the endpoint the files set, and when nobody is at a terminal, since the answer is the
// user's, not an agent's, and records what a user answers.
func TestObservabilityAllowAsksTheUser(t *testing.T) {
	r := inRepo(t)
	if err := os.WriteFile(filepath.Join(r.ConfigDir, "config.yml"), []byte("experimental: {observability: {endpoint: \"https://otel.example.com\"}}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(resetOutput)
	for _, tc := range []struct {
		addr []string
		want string
	}{
		{nil, "Name the endpoint to allow"},
		{[]string{"other.example.com"}, "Name the endpoint to allow"},
		{[]string{"otel.example.com"}, "Only the user can allow"},
	} {
		cmd := newRootCmd()
		cmd.SetArgs(append([]string{"experimental", "observability", "allow"}, tc.addr...))
		cmd.SetIn(strings.NewReader("yes\n"))
		cmd.SetOut(&bytes.Buffer{})
		cmd.SetErr(&bytes.Buffer{})
		if err := cmd.Execute(); apperr.From(err).Code != clierr.PreconditionFailed.Code() || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("allow %v without a terminal: %v, want %q", tc.addr, err, tc.want)
		}
	}
	req, asks, err := observability.Requested(r.Dir)
	if err != nil || !asks {
		t.Fatalf("Requested = %v, %v", asks, err)
	}
	for choice, allowed := range []bool{true, false} {
		res, err := decideRequest(t.Context(), r.Dir, req, func(question string, _ ...string) (int, bool) {
			if !strings.Contains(question, "otel.example.com") || !strings.Contains(question, "hold your data") {
				t.Errorf("question = %q, want the host and what is sent", question)
			}
			return choice, true
		})
		if err != nil || res.Allowed != allowed {
			t.Errorf("answer %d: %+v, %v", choice, res, err)
		}
	}
}
