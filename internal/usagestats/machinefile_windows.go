//go:build windows

package usagestats

import (
	"path/filepath"

	"golang.org/x/sys/windows"
)

// machinePath is where the machine's file is: usually
// C:\ProgramData\anfra\usage-stats. Windows is asked for the folder, since a
// user could change the ProgramData variable to get around the file. "" when
// Windows doesn't say, which reads as no file.
func machinePath() string {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, windows.KF_FLAG_DEFAULT)
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "anfra", "usage-stats")
}
