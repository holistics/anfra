package usagestats

// The events. A new field is optional (omitempty), and a field whose type
// changes is a new version of its event: the server keeps a table per version.

// CommandRanFields are command.ran's.
type CommandRanFields struct {
	Command    string `json:"command" list:"commands" doc:"the command, such as query.compile, or help.query.compile when it printed its help"`
	Door       string `json:"door" enum:"cli,http,mcp" doc:"how the command was called"`
	Outcome    string `json:"outcome" enum:"ok,invalid,error" doc:"how it ended. \"invalid\": it ran, and judged what it checked to be invalid."`
	ErrorCode  string `json:"error_code,omitempty" list:"error_codes" doc:"the error's public code"`
	ErrorScope string `json:"error_scope,omitempty" enum:"user,client,server" doc:"who can fix the error"`
	DurationMS int64  `json:"duration_ms" doc:"how long it ran, in milliseconds"`
}

// RepoDescribedFields are repo.described's.
type RepoDescribedFields struct {
	SourceTypes []string `json:"source_types,omitempty" list:"source_types" doc:"the database types of the repo's data sources, each once"`
	DataApps    int64    `json:"data_apps" doc:"how many Data Apps the repo has"`
}

// ServeStartedFields are serve.started's.
type ServeStartedFields struct {
	MCP        bool   `json:"mcp" doc:"whether it serves MCP"`
	Apps       bool   `json:"apps" doc:"whether it serves the repo's Data Apps"`
	Watch      bool   `json:"watch" doc:"whether Data Apps reload when their files change"`
	Loopback   bool   `json:"loopback" doc:"whether only this machine can reach it"`
	RestrictTo string `json:"restrict_to,omitempty" enum:"using-datasets,using-data-app-datasets" doc:"what it limits its callers to (--restrict-to). Absent when it doesn't."`
}

// AppOpenedFields are app.opened's: none, so it doesn't say which Data App.
type AppOpenedFields struct{}

var (
	CommandRan    = Define[CommandRanFields]("command.ran", 1, "A command finished, whatever its outcome.")
	RepoDescribed = Define[RepoDescribedFields]("repo.described", 1, "What a repo holds, at most once a day for each repo. It doesn't say which repo.")
	ServeStarted  = Define[ServeStartedFields]("serve.started", 1, "anfra serve began listening.")
	AppOpened     = Define[AppOpenedFields]("app.opened", 1, "Someone opened a Data App under anfra serve. It doesn't say which Data App.")
)
