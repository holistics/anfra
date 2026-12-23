package main

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/holistics/anfra/internal/envflag"
	"github.com/holistics/anfra/internal/usagestats"
	"github.com/holistics/anfra/shared/jsonkit"
	catalog "github.com/holistics/anfra/shared/usagestats"
)

// usageStatsResult is what usage-stats, and a choice of mode, write.
type usageStatsResult struct {
	Message   string              `json:"message" doc:"the mode, and what set it, in a sentence"`
	Mode      string              `json:"mode" enum:"on,local,off" doc:"what anfra does with usage stats. \"on\": it records them and sends them to Holistics. \"local\": it records them on this machine only. \"off\": it does neither."`
	SetBy     string              `json:"set_by" enum:"machine,no_stats,do_not_track,choice,ci,source_build,default" doc:"what set the mode. \"machine\": the machine's file, /etc/anfra/usage-stats, or %ProgramData%\\anfra\\usage-stats on Windows. \"no_stats\": ANFRA_NO_USAGE_STATS=1. \"do_not_track\": DO_NOT_TRACK. \"choice\": anfra usage-stats on, off or local. \"ci\": it's off in CI by default. \"source_build\": it's off by default in an anfra built from source. \"default\": nothing did."`
	Waiting   int                 `json:"waiting" doc:"when the mode is \"on\", how many events wait to be sent, without those recorded before sending was turned on, which are never sent. Otherwise, how many are recorded on this machine."`
	LastError *usagestats.Failure `json:"last_error,omitempty" doc:"why sending last failed. Absent when the last run succeeded."`
	Hints     []string            `json:"hints,omitempty" doc:"what to do next, if any"`
}

// sentBatch is a batch that was sent, its events read.
type sentBatch struct {
	InstallID        string          `json:"install_id" doc:"the ID of this install of anfra when it was sent"`
	BatchSeq         int64           `json:"batch_seq" doc:"the batch's place among those sent, from 1"`
	DroppedSinceLast int64           `json:"dropped_since_last" doc:"about how many events were deleted unsent since the batch before"`
	Events           []catalog.Event `json:"events" doc:"the events in it"`
}

type usageStatsShowResult struct {
	Waiting []catalog.Event `json:"waiting" doc:"the events recorded and not sent, oldest first. Those recorded before sending was turned on are never sent."`
	Sent    []sentBatch     `json:"sent" doc:"the batches sent to Holistics that are still kept on this machine, oldest first"`
}

type usageStatsEventsResult struct {
	Events []eventDoc `json:"events" doc:"every event this anfra can record"`
	Common []fieldDoc `json:"common" doc:"the fields every event carries, beside its id, name, version, time and anfra_version"`
}

type eventDoc struct {
	Name        string     `json:"name"`
	Version     int        `json:"version" doc:"the version of its fields"`
	Description string     `json:"description"`
	Fields      []fieldDoc `json:"fields"`
}

type fieldDoc struct {
	Name        string   `json:"name"`
	Type        string   `json:"type" doc:"what it holds. \"strings\" is a list of strings."`
	Optional    bool     `json:"optional,omitzero" doc:"whether an event may leave it out"`
	Description string   `json:"description"`
	Values      []string `json:"values,omitempty" doc:"every value it can hold, for a string or a list of strings"`
}

type usageStatsIDResult struct {
	Message   string `json:"message,omitempty"`
	InstallID string `json:"install_id,omitempty" doc:"the random ID of this install of anfra. Absent when it has none yet."`
}

// newUsageStatsCmd is how a user reads and controls usage stats.
func newUsageStatsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "usage-stats",
		Short: "Show whether anfra records and sends usage stats, and change it",
		Long: "Show whether anfra records and sends usage stats, and what set that.\n\n" +
			"Usage stats say how anfra is used, such as which commands run and which errors they end with.\n" +
			"They never hold your queries, data, file paths, or the names of anything in your repo.\n" +
			"By default anfra records them and sends them to Holistics. To stop that, run\n" +
			"`anfra usage-stats off`, or `anfra usage-stats local` to keep them on this machine only.\n\n" +
			"To see exactly what is recorded, run `anfra usage-stats show`. To see everything that can be,\n" +
			"run `anfra usage-stats events`.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return writeResult(cmd, usageStatsStatus(usageStats()))
		},
	}
	markPrettyOutput(cmd)
	resultIs[usageStatsResult](cmd)

	choose := func(mode usagestats.Mode, short, long string) *cobra.Command {
		c := &cobra.Command{Use: string(mode), Short: short, Long: long, Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				s := usageStats()
				if err := s.Choose(mode); err != nil {
					return fmt.Errorf("save the choice in anfra's folder (ANFRA_HOME): %w", err)
				}
				return writeResult(cmd, chosen(s, mode))
			}}
		resultIs[usageStatsResult](c)
		return c
	}
	show := &cobra.Command{
		Use: "show", Short: "Print the recorded usage events, and those already sent",
		Long: "Print the usage events that are recorded on this machine and not sent, and the batches already\n" +
			"sent, exactly as they were. anfra keeps up to 7 days and 1 MB of each.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return writeResult(cmd, shownUsage(usageStats())) },
	}
	resultIs[usageStatsShowResult](show)
	events := &cobra.Command{
		Use: "events", Short: "Print every usage event anfra can record, with its fields and their values",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return writeResult(cmd, usageCatalog()) },
	}
	resultIs[usageStatsEventsResult](events)
	id := &cobra.Command{
		Use: "id", Short: "Print this install's ID, to ask for its data to be deleted",
		Long: "Print the random ID that this install of anfra sends its usage stats under. To have the data sent\n" +
			"under it deleted, email the ID to support@holistics.io.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res := usageStatsIDResult{InstallID: usageStats().InstallID()}
			if res.InstallID == "" {
				res.Message = "This install has no ID yet. anfra makes one with the first event it records."
			}
			return writeResult(cmd, res)
		},
	}
	resultIs[usageStatsIDResult](id)
	reset := &cobra.Command{
		Use: "reset", Short: "Make a new install ID, and delete the usage events on this machine",
		Long: "Make a new install ID, and delete the usage events on this machine, waiting or sent, so nothing\n" +
			"links the new ID to the old one. It doesn't delete what was already sent to Holistics. For that,\n" +
			"email the old ID (`anfra usage-stats id`) to support@holistics.io before you reset it.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			newID, err := usageStats().Reset()
			if err != nil {
				return fmt.Errorf("reset usage stats in anfra's folder (ANFRA_HOME): %w", err)
			}
			return writeResult(cmd, usageStatsIDResult{Message: "Made a new install ID, and deleted the usage events on this machine.", InstallID: newID})
		},
	}
	resultIs[usageStatsIDResult](reset)
	cmd.AddCommand(
		choose(usagestats.On, "Record usage stats, and send them to Holistics",
			"Record usage stats, and send them to Holistics. Only what is recorded from the next hour on is sent,\nnever what was recorded before."),
		choose(usagestats.Local, "Record usage stats on this machine only", ""),
		choose(usagestats.Off, "Stop recording usage stats, and delete those on this machine", ""),
		show, events, id, reset)
	for _, c := range cmd.Commands() {
		// These two hold values nested in lists, which a table would show without
		// their names.
		if c == show || c == events {
			markStructuredOutput(c)
		} else {
			markPrettyOutput(c)
		}
	}
	return cmd
}

// modeDoes is what anfra does in each mode.
var modeDoes = map[usagestats.Mode]string{
	usagestats.On:    "anfra records usage stats and sends them to Holistics",
	usagestats.Local: "anfra records usage stats on this machine only, and doesn't send them",
	usagestats.Off:   "anfra doesn't record or send usage stats",
}

// becauseOf is why the mode is what it is, ending modeDoes' sentence.
var becauseOf = map[usagestats.Source]string{
	usagestats.SourceMachine:    ", because this machine's " + usagestats.MachineFile() + " says so",
	usagestats.SourceNoStats:    ", because " + envflag.NoUsageStats + "=1 is set",
	usagestats.SourceDoNotTrack: ", because DO_NOT_TRACK is set",
	usagestats.SourceChoice:     ", as you chose",
	usagestats.SourceCI:         ", because it's running in CI",
	usagestats.SourceBuild:      ", because it was built from source",
	usagestats.SourceDefault:    ", which is the default",
}

func usageStatsStatus(s *usagestats.Store) usageStatsResult {
	st := s.Status()
	res := usageStatsResult{Message: modeDoes[st.Mode] + becauseOf[st.Source] + ".", Mode: string(st.Mode), SetBy: string(st.Source), Waiting: st.Waiting, LastError: st.LastError}
	switch {
	case !s.Available():
		res.Message = "This build of anfra has no address to send usage stats to, so it doesn't record any."
	case st.Stopped:
		res.Message = "Holistics no longer takes usage stats from this version of anfra, so it doesn't record any."
	case st.Source == usagestats.SourceDefault:
		res.Hints = []string{"Run `anfra usage-stats off` to stop this, or `anfra usage-stats local` to keep them on this machine only."}
	}
	return res
}

// chosen is a saved choice's result: it says so when something above the choice
// decides instead.
func chosen(s *usagestats.Store, mode usagestats.Mode) usageStatsResult {
	res := usageStatsStatus(s)
	if usagestats.Source(res.SetBy) != usagestats.SourceChoice {
		res.Message = fmt.Sprintf("Saved %q, but it has no effect for now: %s", mode, res.Message)
	}
	return res
}

func shownUsage(s *usagestats.Store) usageStatsShowResult {
	res := usageStatsShowResult{Waiting: []catalog.Event{}, Sent: []sentBatch{}}
	for _, l := range s.Waiting() {
		var e catalog.Event
		if jsonkit.Unmarshal([]byte(l), &e) == nil { // else cut short by a crash
			res.Waiting = append(res.Waiting, e)
		}
	}
	for _, b := range s.Sent() {
		var batch sentBatch
		if jsonkit.Unmarshal([]byte(b), &batch) == nil {
			res.Sent = append(res.Sent, batch)
		}
	}
	return res
}

func usageCatalog() usageStatsEventsResult {
	docs := func(fields []catalog.Field) []fieldDoc {
		out := make([]fieldDoc, len(fields))
		for i, f := range fields {
			out[i] = fieldDoc{Name: f.Name, Type: string(f.Type), Optional: f.Optional, Description: f.Doc, Values: f.Values}
		}
		return out
	}
	res := usageStatsEventsResult{Common: docs(catalog.EnvironmentFields())}
	for _, d := range catalog.Definitions() {
		res.Events = append(res.Events, eventDoc{Name: d.Name, Version: d.Version, Description: d.Doc, Fields: docs(d.Fields)})
	}
	return res
}
