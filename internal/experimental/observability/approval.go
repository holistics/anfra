package observability

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/holistics/anfra/internal/fileperm"
	"github.com/holistics/anfra/internal/repo"
	"github.com/holistics/anfra/internal/robustio"
	"github.com/holistics/anfra/shared/jsonkit"
	"github.com/holistics/anfra/shared/telemetry"
)

// Request is a settings file asking to send the user's traces to another
// machine. Others write config.yml, and an agent can write either file, so the
// endpoint may not be the user's choice: nothing goes there until they allow it
// (Decide).
type Request struct {
	// Endpoint is the endpoint asked for.
	Endpoint string
	// Data is whether the traces would hold the user's data.
	Data bool
	// Source is the setting that asks.
	Source Source
	// Refused is whether the user has said no to it.
	Refused bool
}

// Host is the machine the traces would go to: what the URL reaches, never
// the user name before an @, which can look like a host.
func (r Request) Host() string {
	endpoint, err := url.Parse(r.Endpoint)
	if err != nil {
		return r.Endpoint
	}
	return endpoint.Host
}

// Requested is what the settings files of the repo at dir ask, decided or not;
// ok is false when they ask nothing: neither sets an endpoint, or it is on this
// machine.
func Requested(dir string) (request Request, ok bool, err error) {
	found, err := read(dir)
	if err != nil {
		return Request{}, false, err
	}
	request, ok = requestIn(found)
	return request, ok, nil
}

// requestIn is Requested, for the settings found.
func requestIn(found []parsed) (Request, bool) {
	endpoint, ok := firstOf(found, endpointVar)
	if !ok {
		return Request{}, false
	}
	if parsedURL, err := url.Parse(endpoint.value); err == nil && IsLoopback(parsedURL.Hostname()) {
		return Request{}, false
	}
	data := true // the default
	if value, set := os.LookupEnv(telemetry.DataVar); set {
		data = value != "0"
	} else if setting, ok := firstOf(found, telemetry.DataVar); ok {
		data = setting.value != "0"
	}
	return Request{Endpoint: endpoint.value, Data: data, Source: endpoint.Source}, true
}

// decision is what the user said to a request.
type decision struct {
	Endpoint string `json:"endpoint"`
	// Data is whether the traces were to hold the user's data. Allowing a
	// request without it doesn't allow one with it.
	Data    bool `json:"data"`
	Allowed bool `json:"allowed"`
}

// decisionPath is where the decision on the repo at dir is kept: in anfra's
// home, never the repo, so a repo can't bring its own approval.
func decisionPath(dir string) string {
	return filepath.Join(repo.Resolve(dir).DataDir, "observability", "decision.json")
}

// decided is what the user said to request; both are false when they haven't been
// asked, or it has changed since. A decision that can't be read is none.
func decided(dir string, request Request) (allowed, refused bool) {
	raw, err := os.ReadFile(decisionPath(dir))
	if err != nil {
		return false, false
	}
	var said decision
	if err := jsonkit.Unmarshal(raw, &said); err != nil || said.Endpoint != request.Endpoint {
		return false, false
	}
	if !said.Allowed {
		return false, true
	}
	return said.Data || !request.Data, false
}

// Decide records what the user said to request, the one of the repo at dir, in
// place of what they said before.
func Decide(dir string, request Request, allowed bool) error {
	raw, err := jsonkit.Marshal(decision{Endpoint: request.Endpoint, Data: request.Data, Allowed: allowed})
	if err != nil {
		return err
	}
	path := decisionPath(dir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "decision.*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	err = fileperm.Created(tmp) // only its owner reads it: the endpoint can hold a key
	if err == nil {
		_, err = tmp.Write(raw)
	}
	if err := errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	return robustio.Rename(tmp.Name(), path)
}

// IsLoopback reports whether host is this machine: localhost, or a loopback
// address.
func IsLoopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// AllowCommand is the command that asks the user to decide, before the address
// it takes.
const AllowCommand = "anfra experimental observability allow"

// AllowCommand is the command that asks the user to decide on r.
func (r Request) AllowCommand() string { return AllowCommand + " " + r.Host() }

// Names reports whether addr, as the user typed it, is the endpoint r asks for:
// its host, with its port, or its whole URL.
func (r Request) Names(addr string) bool {
	return strings.EqualFold(addr, r.Host()) || strings.TrimSuffix(addr, "/") == strings.TrimSuffix(r.Endpoint, "/")
}

// Notice is what to tell the user about r, which they haven't allowed.
func (r Request) Notice() string {
	if r.Refused {
		return fmt.Sprintf("You refused to send this repo's traces to %s, which %s sets, so none are sent. To change that, run `%s` in a terminal.",
			r.Host(), r.Source.File, r.AllowCommand())
	}
	what := "They would leave your data out."
	if r.Data {
		what = "They would hold your data, such as filter values and SQL."
	}
	return fmt.Sprintf("%s line %d sets this repo's traces to go to %s, which is not on this machine. %s Nothing is sent until you allow it. "+
		"To allow or refuse it, run `%s` in a terminal. That is the user's to answer, not an agent's. To send them elsewhere, set %s in %s.",
		r.Source.File, r.Source.Line, r.Host(), what, r.AllowCommand(), r.Source.Key, File)
}
