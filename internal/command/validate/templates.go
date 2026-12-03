package validate

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"

	"github.com/holistics/anfra/internal/sidecar/anfranode"
	"github.com/holistics/anfra/shared/repoformat"
	"github.com/holistics/anfra/shared/templates"
)

// templateReports are the files the repo's install record lists that don't
// exist, as warnings: a file moved or deleted on purpose never makes the repo
// invalid. Only the files the globs select, when there are any, and only those
// a publish carries: a pull brings the record but never a template's data, so
// a teammate's folder lacks it by design.
func templateReports(dir string, globs []string) []anfranode.ValidationReport {
	warn := func(msg string) anfranode.ValidationReport {
		return anfranode.ValidationReport{Validator: "template_install", FilePath: templates.RecordFile, Type: "template_install", Severity: "warning", Message: msg}
	}
	r, err := templates.Read(dir)
	if err != nil {
		if !selected(templates.RecordFile, globs) {
			return nil
		}
		return []anfranode.ValidationReport{warn(err.Error() + ". The templates installed in this repo aren't checked until it's fixed.")}
	}
	var reports []anfranode.ValidationReport
	for _, folder := range slices.Sorted(maps.Keys(r.Installs)) {
		for _, p := range slices.Sorted(maps.Keys(r.Installs[folder].Files)) {
			if !selected(p, globs) || !repoformat.Publishable(p) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); errors.Is(err, fs.ErrNotExist) {
				reports = append(reports, warn(fmt.Sprintf("%s doesn't exist, but the install %s lists it in %s. If you moved or deleted it on purpose, remove its line from that install's files.", p, folder, templates.RecordFile)))
			}
		}
	}
	return reports
}
