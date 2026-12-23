// Package usagestats is what anfra may record about how it's used: every
// event, its fields and the values each may hold, defined once.
// The CLI writes events with these types, and
// the server that receives them checks them, and makes its tables, from the
// same ones.
//
// No field takes free text. Define refuses a string with no list of values, so
// a name, a path or a query has nowhere to go:
//
//	var ServeStarted = Define[ServeStartedFields]("serve.started", 1, "anfra serve began listening.")
//
//	fields, err := ServeStarted.Encode(ServeStartedFields{MCP: true})
package usagestats

import (
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/holistics/anfra/shared/jsonkit"
)

// Event is one event as it's kept on the user's machine and sent: what every
// event carries, then the fields of its kind.
type Event struct {
	EventID string    `json:"event_id" doc:"a random UUID"`
	Name    string    `json:"name" doc:"the event's name, such as command.ran"`
	Version int       `json:"version" doc:"the version of the event's fields"`
	Time    time.Time `json:"time" doc:"when it was recorded, in UTC"`
	Environment
	Fields jsontext.Value `json:"fields" doc:"the event's own fields"`
}

// Environment is where an event was recorded: the anfra, the machine, and what
// ran it.
type Environment struct {
	AnfraVersion string `json:"anfra_version" doc:"the version of anfra that recorded it"`
	OS           string `json:"os" enum:"darwin,linux,windows,other" doc:"the operating system"`
	Arch         string `json:"arch" enum:"amd64,arm64,other" doc:"the processor architecture"`
	Agent        string `json:"agent,omitempty" list:"agents" doc:"the coding agent that ran the command. Absent when it isn't known."`
	Trigger      string `json:"trigger,omitempty" enum:"user,hook" doc:"what ran the command. \"hook\": the anfra skills' hooks. \"user\": anything else. Absent for what a server records about its callers."`
	CI           bool   `json:"ci" doc:"whether it ran in CI"`
	Container    bool   `json:"container" doc:"whether it ran in Docker or Kubernetes"`
	Internal     bool   `json:"internal" doc:"whether it's Holistics' own use"`
}

// environmentFields are Environment's, but for its version, which is no list's:
// its form is checked instead (versionForm).
var environmentFields = mustFields[Environment]("the environment", "AnfraVersion")

// EnvironmentFields are the fields every event carries about where it was
// recorded, beside anfra's version.
func EnvironmentFields() []Field { return slices.Clone(environmentFields) }

// versionForm is an anfra version: a release, a release candidate, or a build
// from source with its commit.
var versionForm = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]{1,64})?(\+[0-9A-Za-z.-]{1,64})?$`)

// Batch is what the CLI sends at once: some of one install's events.
type Batch struct {
	InstallID        string           `json:"install_id" doc:"this install of anfra, a random UUID"`
	BatchSeq         int64            `json:"batch_seq" doc:"the batch's place among those this install has had accepted, from 1"`
	DroppedSinceLast int64            `json:"dropped_since_last" doc:"about how many events this install dropped, unsent, since its last accepted batch"`
	Events           []jsontext.Value `json:"events" doc:"the events, each as it was recorded"`
}

// Parse reads an event as it was recorded, and refuses one the catalog doesn't
// allow: a kind, a field or a value it doesn't list, or a required field that's
// missing.
func Parse(raw []byte) (Event, error) {
	var e Event
	if err := strict(raw, &e); err != nil {
		return Event{}, err
	}
	k, ok := Lookup(e.Name, e.Version)
	if !ok {
		return Event{}, fmt.Errorf("no event has the name %q at version %d", e.Name, e.Version)
	}
	if _, err := uuid.Parse(e.EventID); err != nil {
		return Event{}, fmt.Errorf("event_id isn't a UUID: %w", err)
	}
	if e.Time.IsZero() {
		return Event{}, fmt.Errorf("the event has no time")
	}
	if err := checkPresent(environmentFields, raw); err != nil {
		return Event{}, err
	}
	if err := e.Environment.check(); err != nil {
		return Event{}, err
	}
	if e.Fields.Kind() != '{' { // null would pass as an event with no fields
		return Event{}, fmt.Errorf("fields isn't an object")
	}
	if err := k.check(e.Fields); err != nil {
		return Event{}, err
	}
	return e, nil
}

func (env Environment) check() error {
	if !versionForm.MatchString(env.AnfraVersion) {
		return fmt.Errorf("anfra_version isn't a version")
	}
	return checkValues(environmentFields, env)
}

// New is an event of kind k recorded at t in env, with a new id. A value taken
// from outside that its list doesn't have, such as an agent's name, becomes
// Other. Anything else the catalog doesn't allow is an error.
func New[F any](k Kind[F], t time.Time, env Environment, fields F) (Event, error) {
	raw, err := k.Encode(fields)
	if err != nil {
		return Event{}, err
	}
	env = listed(environmentFields, env)
	if err := env.check(); err != nil {
		return Event{}, err
	}
	return Event{EventID: uuid.NewString(), Name: k.d.Name, Version: k.d.Version, Time: t.UTC(), Environment: env, Fields: raw}, nil
}

// Line is the event as a line of a file: its JSON, and a newline.
func (e Event) Line() ([]byte, error) {
	b, err := jsonkit.Marshal(e)
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}
