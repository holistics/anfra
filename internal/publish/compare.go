package publish

import (
	"context"
	"maps"
	"slices"

	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/publish/syncstate"
	"github.com/holistics/anfra/internal/publish/workdir"
	"github.com/holistics/anfra/shared/treemerge"
)

// comparison is the three versions pull, publish and publish status compare,
// by blob id: the base (what this folder last pulled or published), the
// folder, and the org's published revision (docs/designs/publish.md).
type comparison struct {
	status cloudapi.StatusOut
	// base is the revision compared from: "" when there's none, or the org
	// no longer has it, so everything is compared from nothing.
	base string
	// baseTree is the base as the folder was given it. baseReadable is the
	// base's blobs that the server still gives the member.
	baseTree     treemerge.Tree
	baseReadable map[string]bool
	live         treemerge.Tree
	// view is the part of the published revision that live is: what the member
	// may read now. copied is live as the sync state keeps it.
	view   syncstate.View
	copied *syncstate.Copy
	local  workdir.Tree
	paths  []treemerge.PathResult // the classification, by path
	// baseUnknown says that what the folder held of the base can't be known:
	// an older anfra recorded it without its files, and the server lists only
	// some of them to this member now.
	baseUnknown bool
}

// lastSync is what a folder last had from an org: a revision, and what it
// holds of it, nil when that wasn't recorded.
type lastSync struct {
	revision string
	copied   *syncstate.Copy
}

// lastOf is what the folder last had from the org whose state s is.
func lastOf(s *syncstate.Org) lastSync {
	if s == nil {
		return lastSync{}
	}
	return lastSync{s.Base, s.Copy}
}

// compare classifies every path, the settings file among them when the org's
// server takes it (orgSettings.scope), from live, what the server gives of the
// published revision. It lists the base too when the base differs, to learn
// whether the org still has it, and what of it the server still gives.
func compare(ctx context.Context, client *cloudapi.Client, settings orgSettings, live syncstate.Copy, last lastSync, local workdir.Tree) (comparison, error) {
	status := settings.status
	c := comparison{status: status, base: last.revision, live: live.Files, view: live.View, copied: settings.record(live), local: settings.scope(local)}
	base := live
	if c.base != "" && c.base != status.Revision {
		var err error
		if base, err = settings.list(ctx, client, c.base); err != nil {
			if !cloudapi.IsCode(err, "not_found") {
				return comparison{}, err
			}
			c.base = ""
		}
	}
	switch {
	case c.base == "":
		c.baseTree = treemerge.Tree{}
	case last.copied != nil:
		c.baseTree = last.copied.Files
	default:
		c.baseTree = base.Files
		c.baseUnknown = !base.View.Covers("")
	}
	c.baseReadable = map[string]bool{}
	for _, oid := range base.Files {
		c.baseReadable[oid] = true
	}
	// A file that the folder ignores and the org doesn't give any more leaves the
	// base, so that a merge keeps the folder's copy rather than deletes it: whoever
	// ignores a file means it to be gone from the org only. It doesn't matter why
	// it's gone, since a removed folder can look the same as one the member can no
	// longer read. A file the org gives is merged as any other.
	c.baseTree = maps.Clone(c.baseTree)
	maps.DeleteFunc(c.baseTree, func(p, _ string) bool { return c.live[p] == "" && c.local.Ignored(p) })
	c.local = c.local.WithIgnored(slices.Collect(maps.Keys(union(c.baseTree, c.live))))
	c.baseTree, c.live = asLocal(c.baseTree, c.local), asLocal(c.live, c.local)
	c.paths = treemerge.Classify(c.baseTree, c.local.Files(), c.live)
	return c, nil
}

// asLocal is tree with each file the org stores as the folder's text with CRLF
// line breaks named by the folder's own blob id. On Windows, the folder hashes
// its files with LF line breaks (workdir.ReadsCRLFAsLF), so such a file would
// otherwise read as changed on one side, and conflict on every line once the
// other side changed it too. Elsewhere, tree as it is.
func asLocal(tree treemerge.Tree, local workdir.Tree) treemerge.Tree {
	if !workdir.ReadsCRLFAsLF {
		return tree
	}
	var out treemerge.Tree
	for p, id := range tree {
		mine := local.Files()[p]
		if mine == "" || mine == id || !local.SameText(p, id) {
			continue
		}
		if out == nil {
			out = maps.Clone(tree)
		}
		out[p] = mine
	}
	if out == nil {
		return tree
	}
	return out
}

// refusal is why these versions can't be compared safely, if they can't.
func (c comparison) refusal(v verb, org cloudapi.Org) error {
	if c.baseUnknown {
		return clierr.Precondition("%s, because you can now read only part of the repo on %s, and this folder has no record of the files it got from there before, so anfra can't tell which ones you changed. Pull into a new folder: run `anfra init` there, then `anfra pull --set-org %s`. Then copy your changes into it.", v.not, org, org)
	}
	return c.unselected(v)
}

// noAccess says whether the org's version of the file at p is absent because
// the member can't read it, though this folder was given it before.
func (c comparison) noAccess(p string) bool {
	return c.baseTree[p] != "" && !c.view.Covers(p)
}

// unselected refuses a file on disk at a path the base or the org has, that
// the folder's selection leaves out: a merge would read it as deleted, and a
// publish would delete it from the org (workdir.Tree.Unselected).
func (c comparison) unselected(v verb) error {
	odd := c.local.Unselected(slices.Sorted(maps.Keys(union(c.baseTree, c.live))))
	if len(odd) == 0 {
		return nil
	}
	n := len(odd)
	return clierr.Precondition("%s, because %s %s in this folder, but anfra doesn't publish %s (a symlink, or a file anfra no longer publishes), and the org has a file at that path. Replace %s with a regular file, or remove %s, then %s.",
		v.not, joinPaths(odd), isAre(n), itThem(n), itThem(n), itThem(n), v.again)
}

// pullWouldChange says whether a pull would change the folder: any path it
// would take, merge, or mark as a conflict.
func (c comparison) pullWouldChange() bool {
	return slices.ContainsFunc(c.paths, func(r treemerge.PathResult) bool {
		return r.Outcome != treemerge.Unchanged && r.Outcome != treemerge.Ours
	})
}

// incoming is what the org changed since the base, as a pull would bring it:
// each path's change to the folder.
func (c comparison) incoming() []FileChange {
	var out []FileChange
	for _, r := range c.paths {
		switch r.Outcome {
		case treemerge.Theirs:
			out = append(out, FileChange{Path: r.Path, Change: sideChange(r.Ours, r.Theirs)})
		case treemerge.NeedsMerge:
			out = append(out, FileChange{Path: r.Path, Change: "merged"})
		case treemerge.Conflict:
			out = append(out, FileChange{Path: r.Path, Change: "conflict"})
		}
	}
	return out
}

// outgoing is what the folder changed since the base, that the org doesn't
// have: what publishing would send.
func (c comparison) outgoing() []FileChange {
	var out []FileChange
	for _, r := range c.paths {
		if c.local.Ignored(r.Path) { // a publish leaves it out
			if r.Theirs != "" {
				out = append(out, FileChange{Path: r.Path, Change: "deleted"})
			}
			continue
		}
		if r.Ours != r.Base && r.Ours != r.Theirs {
			out = append(out, FileChange{Path: r.Path, Change: sideChange(r.Base, r.Ours)})
		}
	}
	return out
}

// sideChange names the change from one blob id to another: "added",
// "deleted", or "updated".
func sideChange(from, to string) string {
	switch {
	case from == "":
		return "added"
	case to == "":
		return "deleted"
	}
	return "updated"
}
