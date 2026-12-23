// Package observability reads the observability settings of a repo: the
// experimental.observability section of .anfra/config.local.yml and .anfra/config.yml, such
// as where the repo's traces go (docs/designs/observability.md, settings).
//
// Each setting stands for a variable: endpoint for OTEL_EXPORTER_OTLP_ENDPOINT.
// The environment's variable wins over the setting. ReadSettings reads them as a
// value, for whatever needs one to be passed, and never sets a variable: anfra's
// environment is shared by the whole process, and by every program it starts.
//
// Whoever writes config.yml could so choose where the traces of everyone who
// clones the repo go, and an agent can write either file. An endpoint on another
// machine is left out until the user allows it (Request).
package observability

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/holistics/anfra/shared/repoconfig"
	"github.com/holistics/anfra/shared/telemetry"
)

// File is the member's own settings file, relative to the repo's root: where
// hints say to write a setting.
const File = repoconfig.LocalFilePath

// files are the files the settings are in, in the order they win.
var files = []string{File, repoconfig.FilePath}

const (
	endpointVar       = "OTEL_EXPORTER_OTLP_ENDPOINT"
	tracesEndpointVar = "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"
	headersVar        = "OTEL_EXPORTER_OTLP_HEADERS"
)

// setting is one key of the section: the variable it stands for, and how its
// value is written there. Its error follows the key: "must be true or false".
type setting struct {
	key      string
	variable string
	value    func(*yaml.Node) (string, error)
}

// knownSettings are the section's keys.
var knownSettings = []setting{
	{"enabled", telemetry.EnabledVar, switchValue},
	{"endpoint", endpointVar, endpointValue},
	{"headers", headersVar, headersValue},
	{"data", telemetry.DataVar, switchValue},
	{"agent_tracing", telemetry.AgentTracingVar, switchValue},
	{"payload_limit", telemetry.PayloadLimitVar, payloadLimitValue},
	{"baggage_include", telemetry.BaggageIncludeVar, baggageIncludeValue},
}

// Settings are a repo's observability settings: the environment's variables, and
// below them what the settings files set. They are what spans record
// (telemetry.Settings), with where the traces go. ReadSettings and
// EnvironmentSettings make them; the zero Settings looks variables up in the
// environment, but records none of the user's data, whatever it says.
type Settings struct {
	telemetry.Settings

	// Unapproved is the request to send traces to another machine that the user
	// hasn't allowed, so its endpoint isn't among the settings; nil for none, or
	// with observability off.
	Unapproved *Request
	// HeadersSkipped is whether File's headers were left out: the endpoint is
	// config.yml's, and they can hold a key for another.
	HeadersSkipped bool

	fromFiles map[string]origin // by the variable each stands for
}

// Source is a setting in a file, and where it is.
type Source struct {
	Key  string // experimental.observability.endpoint
	File string // relative to the repo's root
	Line int
}

// origin is a setting in a file, and its value as its variable would hold it.
type origin struct {
	Source
	value string
}

// ReadSettings reads the settings of the repo at dir: a setting in File wins over
// config.yml's. One that is wrong, in either, is an error naming its file and
// line. A file that isn't YAML sets nothing: whatever reads the repo's settings
// refuses it.
func ReadSettings(dir string) (Settings, error) {
	found, err := read(dir)
	if err != nil {
		return Settings{}, err
	}
	settings := Settings{fromFiles: map[string]origin{}}
	// Headers can hold a key for the endpoint they are beside, so they never
	// go to one that the environment or the other file sets.
	endpointFile, blocked, on := "", false, enabledIn(found)
	if endpoint, ok := firstOf(found, endpointVar); ok && !isSet(endpointVar) {
		if request, asks := requestIn(found); asks {
			var allowed bool
			allowed, request.Refused = decided(dir, request)
			if blocked = !allowed; blocked && on && !isSet(tracesEndpointVar) {
				settings.Unapproved = &request
			}
		}
		if !blocked && !isSet(tracesEndpointVar) {
			endpointFile = endpoint.File
		}
	}
	for _, setting := range found {
		if _, won := settings.fromFiles[setting.variable]; won || isSet(setting.variable) || setting.variable == endpointVar && blocked {
			continue
		}
		if setting.variable == headersVar && setting.File != endpointFile {
			settings.HeadersSkipped = settings.HeadersSkipped || on && setting.File == File && endpointFile != ""
			continue
		}
		settings.fromFiles[setting.variable] = setting.origin
	}
	return settings.resolved(), nil
}

// EnvironmentSettings are the environment's alone, for a process in no repo.
func EnvironmentSettings() Settings { return Settings{}.resolved() }

// resolved is s with what spans record resolved from its variables. The files'
// values were checked as they were read, so only the environment's can be
// refused, which envflag.Validate reports: here it leaves the user's data off,
// the safe value.
func (s Settings) resolved() Settings {
	recorded, err := telemetry.Resolve(s.Getenv)
	if err != nil {
		recorded = telemetry.Defaults()
	}
	s.Settings = recorded
	return s
}

// read is the settings in the files of the repo at dir, in the order they win.
func read(dir string) ([]parsed, error) {
	var found []parsed
	for _, file := range files {
		in, err := parse(file, content(filepath.Join(dir, filepath.FromSlash(file))))
		if err != nil {
			return nil, err
		}
		found = append(found, in...)
	}
	return found, nil
}

// firstOf is the setting in found that wins for variable.
func firstOf(found []parsed, variable string) (parsed, bool) {
	at := slices.IndexFunc(found, func(setting parsed) bool { return setting.variable == variable })
	if at < 0 {
		return parsed{}, false
	}
	return found[at], true
}

// enabledIn is whether observability is on: not with OTEL_SDK_DISABLED=true, and
// otherwise by the environment or else found.
func enabledIn(found []parsed) bool {
	if os.Getenv("OTEL_SDK_DISABLED") == "true" {
		return false
	}
	if value, set := os.LookupEnv(telemetry.EnabledVar); set {
		return value == "1"
	}
	enabled, _ := firstOf(found, telemetry.EnabledVar)
	return enabled.value == "1"
}

func isSet(name string) bool {
	_, set := os.LookupEnv(name)
	return set
}

// Getenv is os.Getenv, and for a variable the environment doesn't set, the
// setting in a file that stands for it.
func (s Settings) Getenv(name string) string {
	if isSet(name) {
		return os.Getenv(name)
	}
	return s.fromFiles[name].value
}

// Origin is the setting in a file that Getenv gives for the variable name; ok is
// false when the environment sets it, or nothing does.
func (s Settings) Origin(name string) (source Source, ok bool) {
	setting, ok := s.fromFiles[name]
	if !ok || isSet(name) {
		return Source{}, false
	}
	return setting.Source, true
}

// Describe is what set the variable name, as something a person can unset:
// "experimental.observability.endpoint in .anfra/config.local.yml" when a file did, or
// else name.
func (s Settings) Describe(name string) string {
	if source, ok := s.Origin(name); ok {
		return source.Key + " in " + source.File
	}
	return name
}

// maxSize is the most of a settings file that is read.
const maxSize = 1 << 20

// content is what the settings file at path holds: nothing when there's no such
// file, or it can't be read, which whatever reads the repo's settings refuses.
func content(path string) []byte {
	settingsFile, err := os.Open(path) //nolint:gosec // G304: a settings file of the repo anfra runs in
	if err != nil {
		return nil
	}
	defer settingsFile.Close()
	if info, err := settingsFile.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(settingsFile, maxSize))
	if err != nil {
		return nil
	}
	return raw
}

// parsed is a setting the section sets.
type parsed struct {
	origin
	variable string
}

// parse is what the section in file's content sets, each value checked.
func parse(file string, content []byte) ([]parsed, error) {
	names := make([]string, len(knownSettings))
	for i, known := range knownSettings {
		names[i] = known.key
	}
	raw, err := repoconfig.ParseSection(file, content, repoconfig.ObservabilityKey, names)
	if err != nil {
		return nil, err
	}
	found := make([]parsed, len(raw))
	for i, setting := range raw {
		key := setting.Key.String()
		known := knownSettings[slices.Index(names, strings.TrimPrefix(key, repoconfig.ObservabilityKey+"."))]
		value, err := known.value(setting.Value)
		if err != nil {
			return nil, fmt.Errorf("%s line %d: %s %w", file, setting.Line, key, err)
		}
		found[i] = parsed{origin{Source{Key: key, File: file, Line: setting.Line}, value}, known.variable}
	}
	return found, nil
}

// endpointHost is the host an endpoint may have, with its port: a name or an
// address. A URL's host can hold more, such as ; and $(), which a message that
// has the user run Request.AllowCommand must not carry into their shell.
var endpointHost = regexp.MustCompile(`^([A-Za-z0-9_][A-Za-z0-9._-]*|\[[0-9A-Fa-f:.]+\])(:[0-9]+)?$`)

func endpointValue(node *yaml.Node) (string, error) {
	var endpoint string
	if err := node.Decode(&endpoint); err == nil {
		if parsedURL, err := url.Parse(endpoint); err == nil && (parsedURL.Scheme == "http" || parsedURL.Scheme == "https") && endpointHost.MatchString(parsedURL.Host) {
			return endpoint, nil
		}
	}
	return "", errors.New("must be an http:// or https:// URL, such as http://localhost:4318")
}

// headerName is an HTTP header's name (RFC 9110, a token).
var headerName = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")

// headersValue is node's headers as OTEL_EXPORTER_OTLP_HEADERS holds them,
// name=value pairs with the values percent-encoded. Its error doesn't show a
// value, which may be a key.
func headersValue(node *yaml.Node) (string, error) {
	if node.Kind != yaml.MappingNode {
		return "", errors.New("must be headers, one `name: value` per line")
	}
	var pairs []string
	for i := 0; i+1 < len(node.Content); i += 2 {
		name, value := node.Content[i].Value, node.Content[i+1]
		if !headerName.MatchString(name) {
			return "", fmt.Errorf("has %q, which isn't a header's name", name)
		}
		if value.Kind != yaml.ScalarNode || value.Tag == "!!null" || strings.ContainsAny(value.Value, "\r\n") {
			return "", fmt.Errorf("needs a one-line value for %s", name)
		}
		pairs = append(pairs, name+"="+url.PathEscape(value.Value))
	}
	return strings.Join(pairs, ","), nil
}

// switchValue is node's true or false, as an on/off variable holds it: 1 or 0.
func switchValue(node *yaml.Node) (string, error) {
	var on bool
	if err := node.Decode(&on); err != nil {
		return "", errors.New("must be true or false")
	}
	if on {
		return "1", nil
	}
	return "0", nil
}

func payloadLimitValue(node *yaml.Node) (string, error) {
	var bytes int
	if err := node.Decode(&bytes); err != nil || bytes <= 0 {
		return "", errors.New("must be a number of bytes, more than 0")
	}
	return strconv.Itoa(bytes), nil
}

// baggageIncludeValue is node's keys and patterns as telemetry.BaggageIncludeVar
// holds them: an empty list lets none in.
func baggageIncludeValue(node *yaml.Node) (string, error) {
	var patterns []string
	if node.Kind != yaml.SequenceNode || node.Decode(&patterns) != nil {
		return "", errors.New("must be a list of baggage keys, such as [tenant.id, user.*]")
	}
	value := telemetry.NoBaggage
	if len(patterns) > 0 {
		value = strings.Join(patterns, ",")
	}
	_, err := telemetry.Resolve(func(name string) string {
		if name == telemetry.BaggageIncludeVar {
			return value
		}
		return ""
	})
	if refused, ok := errors.AsType[*telemetry.InvalidSettingError](err); ok {
		return "", fmt.Errorf("must be a list of baggage keys, such as [tenant.id, user.*], not %q", refused.Value)
	}
	return value, err
}
