package publish

import (
	"github.com/holistics/anfra/internal/clierr"
	"github.com/holistics/anfra/internal/cloudapi"
	"github.com/holistics/anfra/internal/update"
	"github.com/holistics/anfra/shared/repoformat"
)

// lastVersionWithOlderFiles is the last anfra whose rule for which files make up
// a repo is the one before repoformat.FilesVersion: what someone whose org's
// server isn't updated yet can go back to. Set it when raising FilesVersion.
const lastVersionWithOlderFiles = "0.31.0"

// checkFilesVersion refuses an org whose server and this anfra don't have the
// same rule for which files make up a repo: one would refuse, or delete, files
// that the other counts. status is the org's, a command's first call to it, so
// no file has been sent or pulled (connect).
func checkFilesVersion(status cloudapi.StatusOut, v verb) error {
	switch theirs := status.ProjectFilesVersion; {
	case theirs > repoformat.FilesVersion:
		return clierr.Precondition("%s, because this org's server needs a newer anfra. Run `anfra update`, then try again.", v.not)
	case theirs < repoformat.FilesVersion:
		return clierr.Precondition("%s, because this anfra needs a newer anfra Cloud. Ask your admin to update it.\n"+
			"To keep working until then, install the previous version:\n%s", v.not, update.InstallVersionCommand(lastVersionWithOlderFiles))
	}
	return nil
}
