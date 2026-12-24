package publish

import (
	"fmt"
	"time"

	"github.com/holistics/anfra/internal/cloudapi"
)

// CheckResult is `publish check`'s result: what would be published, and where
// (docs/designs/commands-and-api.md#cli-output).
type CheckResult struct {
	Message string   `json:"message" doc:"the outcome, in a sentence"`
	Org     *OrgRef  `json:"org" doc:"where it would be published. Null when no org is configured."`
	Files   []string `json:"files" doc:"the files it would send" pretty:",tree"`
	Hints   []string `json:"hints,omitempty" doc:"what to do next, if any"`
}

// Result is a publish's result: the revision it published, and what came of
// it.
type Result struct {
	Message            string                   `json:"message" doc:"the outcome, in a sentence"`
	Org                OrgRef                   `json:"org" doc:"where it was published"`
	Revision           string                   `json:"revision" doc:"the revision published"`
	Changed            bool                     `json:"changed" doc:"false when these files were what the org had published"`
	Replaced           *cloudapi.Replaced       `json:"replaced,omitempty" doc:"the revision it replaced"`
	Files              int                      `json:"files" doc:"how many files it published"`
	SharesRemoved      []cloudapi.RemovedShares `json:"shares_removed" doc:"the shared datasets, Data Apps and folders the publish removed, each with the shares that were removed with it. A folder is removed when the publish leaves no file in it. Sharing a renamed one again under its new name gives those people access again. Empty when no shares were removed." pretty:"-"`
	DataSourcesCreated []string                 `json:"data_sources_created" doc:"the data sources it added to the org"`
	Pulled             *Pulled                  `json:"pulled,omitempty" doc:"with --pull: the changes pulled into this folder before publishing. Absent when there were none."`
	Hints              []string                 `json:"hints,omitempty" doc:"what to do next, if any"`
}

// Pulled is what publish --pull merged into the folder before publishing.
type Pulled struct {
	Revision    string       `json:"revision" doc:"the org's revision pulled"`
	PublishedBy string       `json:"published_by,omitempty" doc:"who published it. Absent for the org's starting files."`
	PublishedAt *time.Time   `json:"published_at,omitempty" doc:"when it was published" pretty:",moment"`
	Changes     []FileChange `json:"changes" doc:"the files the pull wrote or deleted"`
}

// OrgRef is an org a publish goes to: its address, and its name when the
// login knows it.
type OrgRef struct {
	URL  string `json:"url" doc:"the org's address"`
	Name string `json:"name,omitempty" doc:"the org's name, from its saved login. Absent when it isn't known."`
}

// told is what a publish says beside its result: its warnings, each with a
// code, as it goes (Env.Warn), and its hints and the data sources it created,
// for its result.
type told struct {
	warn    func(code, message string, details ...string)
	hints   []string
	created []string
}

func (t *told) Warn(code, format string, args ...any) {
	if t.warn != nil {
		t.warn(code, fmt.Sprintf(format, args...))
	}
}

// WarnList warns with message, which introduces lines, a line each.
func (t *told) WarnList(code, message string, lines []string) {
	if t.warn != nil {
		t.warn(code, message, lines...)
	}
}

func (t *told) Hint(format string, args ...any) {
	t.hints = append(t.hints, fmt.Sprintf(format, args...))
}
