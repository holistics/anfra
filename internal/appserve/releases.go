package appserve

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/apperr"
	"github.com/holistics/anfra/shared/httpkit"
	"github.com/holistics/anfra/shared/jsonkit"
	"golang.org/x/mod/semver"
)

type Releases struct {
	Running string
	// Latest is a newer release the background check found, or "". It must
	// never ask GitHub: every page asks for the status as it loads.
	Latest func() string
	Notes  ReleaseNotes
}

// ReleaseNotes reads every release in the changelog that holds the running
// version's history, newest first.
type ReleaseNotes func(ctx context.Context) ([]update.Notes, error)

type Release struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	URL     string   `json:"url"`
	Changes []Change `json:"changes"`
	// New is a release the last update brought, whether read or not: the
	// status says whether its notes are read.
	New bool `json:"new"`
	// Running is the release a reader with nothing new is shown: the one
	// running, or the one a build from source comes after.
	Running bool `json:"running"`
}

// ReleaseStatus never asks GitHub: the page asks for it on every load.
type ReleaseStatus struct {
	Running      string       `json:"running"`
	Latest       *ReleaseLink `json:"latest,omitempty"`
	ChangelogURL string       `json:"changelogUrl"`
	// Updated is the update that brought the running version, while its
	// notes are unread.
	Updated *VersionChange `json:"updated,omitempty"`
}

type ReleaseLink struct {
	Version string `json:"version"`
	URL     string `json:"url"`
}

type VersionChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Change is one change a release made. Text keeps the changelog's inline
// code and links, as markdown.
type Change struct {
	Kind  ChangeKind `json:"kind"`
	Scope string     `json:"scope,omitempty"`
	Text  string     `json:"text"`
}

type ChangeKind string

const (
	ChangeBreaking ChangeKind = "breaking"
	ChangeNew      ChangeKind = "new"
	ChangeImproved ChangeKind = "improved"
	ChangeFixed    ChangeKind = "fixed"
	ChangeSecurity ChangeKind = "security"
	ChangeOther    ChangeKind = "other"
)

// changeKindOf sorts a changelog's heading into a kind: "⚠ BREAKING CHANGES",
// "Features", "Performance Improvements", "Bug Fixes", "Security"; the rest,
// such as "Build", are other.
func changeKindOf(heading string) ChangeKind {
	h := strings.ToLower(heading)
	switch {
	case strings.Contains(h, "breaking"):
		return ChangeBreaking
	case strings.Contains(h, "feature"):
		return ChangeNew
	case strings.Contains(h, "security"):
		return ChangeSecurity
	case strings.Contains(h, "fix"):
		return ChangeFixed
	case strings.Contains(h, "improve"), strings.Contains(h, "perf"):
		return ChangeImproved
	default:
		return ChangeOther
	}
}

func releaseOf(n update.Notes) Release {
	rel := Release{Version: n.Version, Date: n.Date, URL: n.URL, Changes: []Change{}}
	kind := ChangeOther
	for _, l := range n.Changelog {
		if l.Heading {
			kind = changeKindOf(l.Text)
			continue
		}
		rel.Changes = append(rel.Changes, Change{Kind: kind, Scope: l.Scope, Text: l.Text})
	}
	return rel
}

// compareVersions orders versions as releases are ordered: a build's metadata
// counts for nothing, so a build from source sorts with the release it comes
// after.
func compareVersions(a, b string) int {
	return semver.Compare("v"+a, "v"+b)
}

func (s *Server) releaseStatus(reading update.Reading) ReleaseStatus {
	rs := s.opts.Releases
	st := ReleaseStatus{Running: rs.Running, ChangelogURL: update.ReleasesURL}
	if rs.Latest != nil {
		if v := rs.Latest(); v != "" {
			st.Latest = &ReleaseLink{Version: v, URL: update.ReleaseURL(v)}
		}
	}
	if updatedFromUnread(rs.Running, reading) {
		st.Updated = &VersionChange{From: reading.Previous, To: rs.Running}
	}
	return st
}

// updatedFromUnread reports whether an update brought running and its notes
// are still unread. A prerelease or a build from source was never updated to,
// and after a downgrade the previous isn't older.
func updatedFromUnread(running string, r update.Reading) bool {
	if !update.IsReleaseVersion(running) || r.Previous == "" || compareVersions(r.Previous, running) >= 0 {
		return false
	}
	return r.ReadThrough == "" || compareVersions(r.ReadThrough, running) < 0
}

// releasesThrough keeps the releases up to running: a build from source reads
// the newest release's changelog, which can hold releases after the one it
// comes after. With none up to it, as for a build without its base (0.0.0),
// it keeps them all.
func releasesThrough(notes []update.Notes, running string) []update.Notes {
	for i, n := range notes {
		if compareVersions(n.Version, running) <= 0 {
			return notes[i:]
		}
	}
	return notes
}

func (s *Server) releases(w http.ResponseWriter, r *http.Request) {
	rs := s.opts.Releases
	notes, err := rs.Notes(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	previous := update.CurrentReading().Previous
	brought := update.IsReleaseVersion(rs.Running) && previous != ""
	listed := releasesThrough(notes, rs.Running)
	out := make([]Release, 0, len(listed))
	for i, n := range listed {
		rel := releaseOf(n)
		rel.Running = i == 0
		rel.New = brought && compareVersions(n.Version, previous) > 0
		out = append(out, rel)
	}
	writeJSON(w, out)
}

// markReadBodyLimit bounds a mark: one version.
const markReadBodyLimit = 1 << 10

func (s *Server) markRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version string `json:"version"`
	}
	if err := jsonkit.UnmarshalRead(http.MaxBytesReader(w, r.Body, markReadBodyLimit), &body); err != nil {
		httpkit.WriteError(w, r, apperr.Encapsulate(err, apperr.InvalidRequest, `Send the version read through as JSON, such as {"version": "0.24.0"}.`))
		return
	}
	if !update.IsReleaseVersion(body.Version) {
		httpkit.WriteError(w, r, apperr.New(apperr.InvalidRequest, fmt.Sprintf("%q is not a release's version, such as 0.24.0.", body.Version)))
		return
	}
	reading, err := update.MarkReadThrough(r.Context(), body.Version)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	writeJSON(w, s.releaseStatus(reading))
}
