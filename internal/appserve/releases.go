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
)

// ReleaseNotes reads anfra's releases for the page's What's new: every one up
// to the newest this install knows of, newest first.
type ReleaseNotes func(ctx context.Context) ([]update.Notes, error)

type Release struct {
	Version string   `json:"version"`
	Date    string   `json:"date,omitempty"`
	URL     string   `json:"url"`
	Changes []Change `json:"changes"`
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

func (s *Server) releases(w http.ResponseWriter, r *http.Request) {
	notes, err := s.opts.ReleaseNotes(r.Context())
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	out := make([]Release, 0, len(notes))
	for _, n := range notes {
		out = append(out, releaseOf(n))
	}
	writeJSON(w, out)
}

// readingBodyLimit bounds a mark: a few versions, as the page opens them.
const readingBodyLimit = 4 << 10

func (s *Server) markRead(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Read []string `json:"read"`
	}
	if err := jsonkit.UnmarshalRead(http.MaxBytesReader(w, r.Body, readingBodyLimit), &body); err != nil {
		httpkit.WriteError(w, r, apperr.Encapsulate(err, apperr.InvalidRequest, `Send the releases read as JSON, such as {"read": ["0.24.0"]}.`))
		return
	}
	for _, v := range body.Read {
		if !update.IsReleaseVersion(v) {
			httpkit.WriteError(w, r, apperr.New(apperr.InvalidRequest, fmt.Sprintf("%q is not a release's version, such as 0.24.0.", v)))
			return
		}
	}
	reading, err := update.MarkRead(body.Read)
	if err != nil {
		httpkit.WriteError(w, r, err)
		return
	}
	writeJSON(w, reading)
}
