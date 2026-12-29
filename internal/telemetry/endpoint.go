package telemetry

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/holistics/anfra/internal/experimental/observability"
	"github.com/holistics/anfra/shared/repoconfig"
	sharedtelemetry "github.com/holistics/anfra/shared/telemetry"
)

// Destination is where this process's traces go, and what set it.
type Destination struct {
	// URL is the endpoint; "" when nothing is exported.
	URL string
	// From names what set it, as something a person can unset: an OTEL_*
	// variable, or the repo's setting (observability.Settings.Describe).
	From string
	// source is the repo's setting that set the endpoint: zero when the
	// environment set it.
	source observability.Source
}

// Current is where traces go with settings, or nowhere: while observability is
// off (sharedtelemetry.EnabledVar), and with OTEL_SDK_DISABLED=true. A running process
// asks Installed instead.
func Current(settings observability.Settings) Destination {
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return Destination{From: "OTEL_SDK_DISABLED"}
	}
	if settings.Getenv(sharedtelemetry.EnabledVar) != "1" {
		return Destination{}
	}
	for _, name := range []string{"OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "OTEL_EXPORTER_OTLP_ENDPOINT"} {
		if endpoint := settings.Getenv(name); endpoint != "" {
			source, _ := settings.Origin(name)
			return Destination{URL: endpoint, From: settings.Describe(name), source: source}
		}
	}
	return Destination{}
}

// Redacted is the URL to show a person, in status, a hint or a log: its
// password and query values replaced with xxxxx, since a backend may take its
// key there.
func (d Destination) Redacted() string {
	endpoint, err := url.Parse(d.URL)
	if err != nil {
		return d.URL
	}
	if endpoint.RawQuery != "" {
		query := endpoint.Query()
		for key := range query {
			query[key] = []string{"xxxxx"}
		}
		endpoint.RawQuery = query.Encode()
	}
	return endpoint.Redacted()
}

// Disabled reports whether OTEL_SDK_DISABLED turned observability off.
func (d Destination) Disabled() bool { return d.URL == "" && d.From != "" }

// installed is where Setup sent this process's traces, as Current was then.
var installed Destination

// Installed is where this process's traces go, as Setup decided when it
// started: for a server, which keeps the endpoint it started with.
func Installed() Destination { return installed }

// Answering reports whether something listens at the destination's host and
// port, within timeout: a stopped observability stack doesn't.
func (d Destination) Answering(timeout time.Duration) bool {
	endpoint, err := url.Parse(d.URL)
	if err != nil || endpoint.Host == "" {
		return false
	}
	port := endpoint.Port()
	switch {
	case port != "":
	case endpoint.Scheme == "https":
		port = "443"
	default:
		port = "80"
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(endpoint.Hostname(), port), timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// ProtocolWarning says why OTEL_EXPORTER_OTLP_PROTOCOL can't be honoured, when
// it asks for gRPC: anfra exports over HTTP only. "" when there is nothing to
// say.
func ProtocolWarning() string {
	for _, name := range []string{"OTEL_EXPORTER_OTLP_TRACES_PROTOCOL", "OTEL_EXPORTER_OTLP_PROTOCOL"} {
		if protocol := os.Getenv(name); protocol != "" {
			if protocol == "grpc" {
				return fmt.Sprintf("%s=grpc is set, but anfra sends traces over HTTP only (http/protobuf), so it sends them over HTTP. "+
					"Point the endpoint at your collector's HTTP port (usually 4318), or run a collector that forwards to your gRPC backend.", name)
			}
			return ""
		}
	}
	return ""
}

// Warning is something about where traces go that the user should know.
type Warning struct {
	Code    string
	Message string
}

// NoEndpointWarning says that observability is on with nowhere to send traces,
// so the user who turned it on knows nothing is recorded. "" when there is
// nothing to say.
func NoEndpointWarning(dest Destination, settings observability.Settings) string {
	if !settings.Enabled() || dest.URL != "" || dest.Disabled() {
		return ""
	}
	return fmt.Sprintf("Observability is on, set by %s, but no endpoint is set, so nothing is recorded. "+
		"Set OTEL_EXPORTER_OTLP_ENDPOINT in the environment, or %s.endpoint in %s, to your collector's URL. "+
		"To set up a local one, run `anfra experimental observability init`.",
		settings.Describe(settings.SetBy(sharedtelemetry.EnabledVar)), repoconfig.ObservabilityKey, observability.File)
}

// GuardWarnings are what the CLI warns of on every command, so the user's data
// goes to another machine only as they chose (docs/designs/observability.md,
// settings). An endpoint a settings file sets is one they allowed, its data with
// it (observability.Request), so the data warnings are for the environment's.
//
//   - data_by_default: data is on because nothing set it, and traces leave
//     this machine. Setting it, to 0 or 1, is the user's choice, and stops
//     the warning.
//   - data_from_config: config.yml, which others write, turns data on for the
//     environment's endpoint.
//   - observability_unencrypted: traces go over plain http:// to a machine named
//     on the internet. A name without a dot, such as the observability stack's
//     collector on its Docker network (stack.CollectorInNetwork), or a
//     private address, is the user's own network.
func GuardWarnings(dest Destination, settings observability.Settings) []Warning {
	if dest.URL == "" {
		return nil
	}
	endpoint, err := url.Parse(dest.URL)
	if err != nil || observability.IsLoopback(endpoint.Hostname()) {
		return nil
	}
	var warnings []Warning
	allowed := dest.source.File != ""
	if settings.RecordsData() && settings.SetBy(sharedtelemetry.DataVar) == "" && !allowed {
		warnings = append(warnings, Warning{Code: "data_by_default", Message: fmt.Sprintf(
			"Traces record your data, such as filter values and SQL, and go to %s, which is not on this machine (set by %s). "+
				"Set %s.data in %s to false to keep your data out of them, or to true to send it. Either stops this warning, and so does %s=0 or 1 in the environment.",
			endpoint.Host, dest.From, repoconfig.ObservabilityKey, observability.File, sharedtelemetry.DataVar)})
	}
	if source, inFile := settings.Origin(settings.SetBy(sharedtelemetry.DataVar)); inFile && source.File == repoconfig.FilePath && settings.RecordsData() && !allowed {
		warnings = append(warnings, Warning{Code: "data_from_config", Message: fmt.Sprintf(
			"%s sets %s to true on line %d, so your data goes to %s, which is not on this machine (set by %s). "+
				"If you don't want that, set %s in %s to false.",
			source.File, source.Key, source.Line, endpoint.Host, dest.From, source.Key, observability.File)})
	}
	if endpoint.Scheme == "http" && !isLocalNetwork(endpoint.Hostname()) {
		warnings = append(warnings, Warning{Code: "observability_unencrypted", Message: fmt.Sprintf(
			"Traces go to %s over http://, unencrypted, to another machine. Use https:// unless the network is your own (set by %s).",
			endpoint.Host, dest.From)})
	}
	return warnings
}

// StatusHints are what status says to check when traces leave this machine,
// whatever set what: status, not every command, since a hosted backend is a
// setup the docs recommend (docs/designs/observability.md, settings).
//
//   - A settings file set the endpoint: a cloned repo or an agent can send
//     traces elsewhere with it, and even the defaults send the repo's id and each
//     step's name and timing.
//   - The user's data is on, set in the environment or a file.
func (d Destination) StatusHints(settings observability.Settings) []string {
	if d.URL == "" {
		return nil
	}
	endpoint, err := url.Parse(d.URL)
	if err != nil || observability.IsLoopback(endpoint.Hostname()) {
		return nil
	}
	var hints []string
	if d.source.Key != "" {
		hints = append(hints, fmt.Sprintf("Traces go to %s, which is not on this machine, because %s sets %s on line %d. "+
			"If you don't want that, set %s in %s to an endpoint of your own, or set %s=0 in the environment to send none.",
			endpoint.Host, d.source.File, d.source.Key, d.source.Line, d.source.Key, observability.File, sharedtelemetry.EnabledVar))
	}
	if settings.RecordsData() {
		hints = append(hints, fmt.Sprintf("Traces record your data, turned on by %s, and go to %s, which is not on this machine. "+
			"Unless you run that endpoint yourself, turn it off there.", settings.Describe(settings.SetBy(sharedtelemetry.DataVar)), endpoint.Host))
	}
	return hints
}

// isLocalNetwork reports whether host is on the user's own network: a name
// without a dot, which only local names resolve (a Docker network's, a LAN's),
// or a private or link-local address.
func isLocalNetwork(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		// A number is an address some resolvers read, 3627732462 or
		// 0xd83ad5ae, not a name.
		if _, err := strconv.ParseUint(host, 0, 32); err == nil {
			return false
		}
		return !strings.Contains(host, ".") && !strings.Contains(host, ":")
	}
	return ip.IsPrivate() || ip.IsLinkLocalUnicast()
}
