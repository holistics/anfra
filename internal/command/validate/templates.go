package validate

import (
	"bytes"
	"fmt"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// templateReports are what setting the repo's install record against its
// files finds: each file moved, which the record is updated with, and each app
// copied or model, dataset or data gone, as warnings. None makes the repo
// invalid. Only the files the globs select, when there are any, and only those
// a publish carries: a pull brings the record but never a template's data, so
// a teammate's folder lacks it by design.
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
	if !bytes.Equal(loc.Record.Format(), r.Format()) {
		if err := templates.Write(dir, loc.Record); err != nil {
			reports = append(reports, report("warning", fmt.Sprintf("%s lists files that moved or were deleted, and can't be updated: %v.", templates.RecordFile, err)))
		}
	}
	for _, n := range loc.Notices() {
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
