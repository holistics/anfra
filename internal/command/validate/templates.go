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
	"github.com/holistics/anfra/shared/templates"
)

// templateReports are the files the repo's install record lists that don't
// exist, as warnings: a file moved or deleted on purpose never makes the repo
// invalid. Only the files the globs select, when there are any.
func templateReports(dir string, globs []string) []anfranode.ValidationReport {
	warn := func(msg string) anfranode.ValidationReport {
		return anfranode.ValidationReport{Validator: "template_install", FilePath: templates.RecordFile, Type: "template_install", Severity: "warning", Message: msg}
	}
	r, err := templates.Read(dir)
	if err != nil {
		return []anfranode.ValidationReport{warn(err.Error() + ". The templates installed in this repo aren't checked until it's fixed.")}
	}
	var reports []anfranode.ValidationReport
	for _, folder := range slices.Sorted(maps.Keys(r.Installs)) {
		for _, p := range slices.Sorted(maps.Keys(r.Installs[folder].Files)) {
			if !selected(p, globs) {
				continue
			}
			if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); errors.Is(err, fs.ErrNotExist) {
				reports = append(reports, warn(fmt.Sprintf("%s doesn't exist, but the install %s lists it in %s. If you moved or deleted it on purpose, remove its line from that install's files.", p, folder, templates.RecordFile)))
			}
		}
	}
	return reports
}
