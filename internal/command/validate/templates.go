package validate

import (
	"fmt"
	"slices"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// templateReports are what setting the repo's install record against its
// files finds: each file moved or app deleted, which the next template add,
// map or remove records, each app copied or model, dataset or data gone, as
// warnings, and the repo's datasets an apps-only template's app doesn't
// list. validate only reads, so it never writes the record. None makes the
// repo invalid. Only the files the globs select, when there are any, and
// only those a publish carries: a pull brings the record but never a
// template's data, so a teammate's folder lacks it by design.
func templateReports(dir string, globs []string) []anfranode.ValidationReport {
	report := func(severity, msg string) anfranode.ValidationReport {
		return anfranode.ValidationReport{Validator: "template_install", FilePath: templates.RecordFile, Type: "template_install", Severity: severity, Message: msg}
	}
	r, err := templates.Read(dir)
	if err != nil {
		if !selected(templates.RecordFile, globs) {
			return nil
		}
		return []anfranode.ValidationReport{report("warning", err.Error()+". The templates installed in this repo aren't checked until it's fixed.")}
	}
	if len(r.Installs) == 0 {
		return nil
	}
	repo, err := templates.ReadRepo(dir)
	if err != nil {
		return []anfranode.ValidationReport{report("warning", fmt.Sprintf("The templates installed in this repo aren't checked: %v.", err))}
	}
	loc := templates.Locate(r, repo)
	var reports []anfranode.ValidationReport
	for _, n := range slices.Concat(loc.Notices(), loc.Unlisted(repo)) {
		if !selected(n.Path, globs) || !repoformat.Publishable(n.Path) {
			continue
		}
		severity := "info"
		if n.Warning {
			severity = "warning"
		}
		reports = append(reports, report(severity, n.Message))
	}
	return reports
}
