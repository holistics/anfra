package publish

import (
	"fmt"
	"strings"

	"github.com/holistics/anfra/internal/cloudapi"
)

// warnOfSharesRemoved says which shared datasets, Data Apps and folders the
// publish removed, and the shares that went with them, a line each: a rename
// removes them, and nothing else tells the person that their shares are gone. A
// folder goes when the publish leaves no file in it.
func warnOfSharesRemoved(t *told, removed []cloudapi.RemovedShares) {
	if len(removed) == 0 {
		return
	}
	shares, lines := 0, make([]string, 0, len(removed))
	for _, r := range removed {
		shares += r.Count
		lines = append(lines, removedLine(r))
	}
	var message string
	if len(removed) == 1 {
		message = fmt.Sprintf("The publish removed a shared item, and %s with it:", countOf(shares, "its share", "its %d shares"))
	} else {
		message = fmt.Sprintf("The publish removed %d shared items, and %s with them:", len(removed), countOf(shares, "their share", "their %d shares"))
	}
	t.WarnList("shares_removed", message, lines)
}

// removedLine is r as the warning lists it: what it was, then whom it was
// shared with, or how many shares went when the publisher may not manage them.
func removedLine(r cloudapi.RemovedShares) string {
	name := r.Kind + " " + r.ID
	switch r.Kind {
	case "data_app":
		name = "Data App " + r.ID
	case "dataset":
		name = "dataset " + r.ID
	case "folder":
		name = "folder " + r.ID + " (now empty)"
	}
	if len(r.Shares) == 0 {
		// The server lists them only to a publisher who may manage access to it.
		return name + ": " + countOf(r.Count, "1 share (but you don't have permission to manage that share)",
			"%d shares (but you don't have permission to manage those shares)")
	}
	var readers, others []string
	for _, s := range r.Shares {
		who := fmt.Sprintf("%s (%s)", s.Recipient.Name, s.Recipient.Kind)
		if _, action, _ := strings.Cut(s.Action, "."); action == "read" {
			readers = append(readers, who)
		} else {
			others = append(others, who+": "+s.Action)
		}
	}
	var parts []string
	if len(readers) > 0 {
		parts = append(parts, andList(readers)+" could read it")
	}
	parts = append(parts, others...)
	return name + ": " + strings.Join(parts, ", ")
}

// countOf is one when n is 1, else many with n.
func countOf(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return fmt.Sprintf(many, n)
}

// andList joins items as a sentence lists them: "a", "a and b", "a, b, and c".
func andList(items []string) string {
	switch len(items) {
	case 1:
		return items[0]
	case 2:
		return items[0] + " and " + items[1]
	}
	return strings.Join(items[:len(items)-1], ", ") + ", and " + items[len(items)-1]
}
