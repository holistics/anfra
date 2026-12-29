package templates

import (
	"io/fs"
	"os"

	"golang.org/x/sys/windows"
)

// links is how many names f, the file of info, has, or 1 when the file system
// doesn't say.
func links(f fs.File, _ fs.FileInfo) (uint64, error) {
	file, ok := f.(*os.File)
	if !ok {
		return 1, nil
	}
	var d windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &d); err != nil {
		return 0, err
	}
	return uint64(d.NumberOfLinks), nil
}
