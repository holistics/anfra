package observability

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// decide answers what the repo at dir asks.
func decide(t *testing.T, dir string, allowed bool) {
	t.Helper()
	r, asks, err := Requested(dir)
	if err != nil || !asks {
		t.Fatalf("Requested = %v, %v; want a request", asks, err)
	}
	if err := Decide(dir, r, allowed); err != nil {
		t.Fatal(err)
	}
}

// readSettings is the settings of the repo at dir.
func readSettings(t *testing.T, dir string) Settings {
	t.Helper()
	s, err := ReadSettings(dir)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func share(t *testing.T, dir, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, ".anfra", "config.yml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// An endpoint in config.yml on another machine isn't used until the user allows
// it, nor are its headers. Another endpoint, or data they didn't allow, asks
// again.
func TestASharedEndpointWaitsForApproval(t *testing.T) {
	clearEnv(t)
	const noData = "experimental: {observability: {enabled: true, endpoint: \"https://a.example.com\", headers: {x-team: data}, data: false}}\n"
	dir := repoWith(t, "", noData)
	sent := func(s Settings) bool { return s.Getenv(endpointVar) != "" || s.Getenv(headersVar) != "" }

	if s := readSettings(t, dir); s.Unapproved == nil || s.Unapproved.Refused || s.Unapproved.Data || sent(s) {
		t.Fatalf("before: ReadSettings = %+v, sent %v; want its endpoint unapproved, without data", s, sent(s))
	}
	decide(t, dir, true)
	if s := readSettings(t, dir); s.Unapproved != nil || s.Getenv(endpointVar) != "https://a.example.com" {
		t.Fatalf("allowed: ReadSettings = %+v", s)
	}
	share(t, dir, strings.Replace(noData, "data: false", "data: true", 1))
	if s := readSettings(t, dir); s.Unapproved == nil || !s.Unapproved.Data || sent(s) {
		t.Errorf("data turned on: ReadSettings = %+v, want it to ask again", s)
	}
	share(t, dir, strings.Replace(noData, "a.example", "b.example", 1))
	if s := readSettings(t, dir); s.Unapproved == nil || sent(s) {
		t.Errorf("another endpoint: ReadSettings = %+v, want it to ask again", s)
	}
	share(t, dir, noData)
	decide(t, dir, false)
	if s := readSettings(t, dir); s.Unapproved == nil || !s.Unapproved.Refused || sent(s) {
		t.Errorf("refused: ReadSettings = %+v", s)
	}
}

// The environment's endpoint needs no approval, nor does one on this machine.
func TestWhatNeedsNoApproval(t *testing.T) {
	const shared = "experimental: {observability: {enabled: true, endpoint: \"https://a.example.com\"}}\n"
	for _, tc := range []struct{ name, local, shared, env, want string }{
		{"the environment", "", shared, "https://env.example.com", "https://env.example.com"},
		{"this machine, over the shared one", "experimental: {observability: {enabled: true, endpoint: \"http://127.0.0.1:4318\"}}\n", shared, "", "http://127.0.0.1:4318"},
		{"this machine, shared", "", "experimental: {observability: {enabled: true, endpoint: \"http://localhost:4318\"}}\n", "", "http://localhost:4318"},
	} {
		clearEnv(t)
		if tc.env != "" {
			t.Setenv(endpointVar, tc.env)
		}
		if s, err := ReadSettings(repoWith(t, tc.local, tc.shared)); err != nil || s.Unapproved != nil || s.Getenv(endpointVar) != tc.want {
			t.Errorf("%s: ReadSettings = %+v, %v, endpoint %q", tc.name, s, err, s.Getenv(endpointVar))
		}
	}
}

// The member's own file waits too, since an agent can write it.
func TestTheMembersEndpointWaitsForApproval(t *testing.T) {
	clearEnv(t)
	dir := repoWith(t, "experimental: {observability: {enabled: true, endpoint: \"https://a.example.com\", data: true}}\n", "")
	if s := readSettings(t, dir); s.Unapproved == nil || s.Unapproved.Source.File != File || s.Getenv(endpointVar) != "" {
		t.Errorf("before: ReadSettings = %+v, want its endpoint unapproved", s)
	}
	decide(t, dir, true)
	if s := readSettings(t, dir); s.Unapproved != nil || s.Getenv(endpointVar) != "https://a.example.com" {
		t.Errorf("allowed: ReadSettings = %+v", s)
	}
}

// While observability is off, an endpoint asks for nothing, but can be allowed
// before it is turned on.
func TestAnEndpointAsksOnlyWhileOn(t *testing.T) {
	clearEnv(t)
	const off = "experimental: {observability: {endpoint: \"https://a.example.com\"}}\n"
	dir := repoWith(t, "", off)
	if s := readSettings(t, dir); s.Unapproved != nil || s.Getenv(endpointVar) != "" {
		t.Errorf("off: ReadSettings = %+v, endpoint %q; want neither", s, s.Getenv(endpointVar))
	}
	share(t, dir, strings.Replace(off, "{endpoint", "{enabled: true, endpoint", 1))
	if s := readSettings(t, dir); s.Unapproved == nil {
		t.Error("on: want its endpoint unapproved")
	}
	t.Setenv("ANFRA_EXPERIMENTAL_OBSERVABILITY", "0")
	if s, err := ReadSettings(dir); err != nil || s.Unapproved != nil {
		t.Errorf("the environment turned it off: ReadSettings = %+v, %v", s, err)
	}
	share(t, dir, off)
	decide(t, dir, true)
}

// OTEL_SDK_DISABLED=true turns observability off too, so there is nothing to
// allow, and no headers to say aren't sent.
func TestADisabledSDKAsksForNothing(t *testing.T) {
	clearEnv(t)
	dir := repoWith(t, "experimental: {observability: {headers: {x-api-key: secret}}}\n",
		"experimental: {observability: {enabled: true, endpoint: \"https://a.example.com\"}}\n")
	if s := readSettings(t, dir); s.Unapproved == nil {
		t.Error("on: want its endpoint unapproved")
	}
	t.Setenv("OTEL_SDK_DISABLED", "true")
	if s := readSettings(t, dir); s.Unapproved != nil {
		t.Errorf("disabled: Unapproved = %+v, want none", s.Unapproved)
	}
	decide(t, dir, true)
	if s := readSettings(t, dir); s.HeadersSkipped {
		t.Error("disabled: HeadersSkipped, want false")
	}
	t.Setenv("OTEL_SDK_DISABLED", "")
	if s := readSettings(t, dir); !s.HeadersSkipped {
		t.Error("on: want HeadersSkipped")
	}
}

// The host shown is the one the URL reaches, not a user name made to look like
// one.
func TestTheHostShownIsTheOneReached(t *testing.T) {
	if got := (Request{Endpoint: "https://traces.acme.com@evil.example.com/v1"}).Host(); got != "evil.example.com" {
		t.Errorf("Host = %q", got)
	}
}

// The address the user names must be the endpoint asked for.
func TestNamesTakesTheHostOrTheURL(t *testing.T) {
	r := Request{Endpoint: "https://traces.example.com:4318/otlp"}
	for addr, want := range map[string]bool{
		"traces.example.com:4318":               true,
		"https://traces.example.com:4318/otlp/": true,
		"traces.example.com":                    false,
		"evil.example.com:4318":                 false,
		"":                                      false,
	} {
		if got := r.Names(addr); got != want {
			t.Errorf("Names(%q) = %v", addr, got)
		}
	}
}
