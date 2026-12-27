package host

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// CheckSingleLink protects files updated in place. Lstat alone cannot
// distinguish a regular file from a hard link to a file outside the library.
func CheckSingleLink(file *os.File) error {
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(file.Fd()), &info); err != nil {
		return fmt.Errorf("inspect %q: %w", file.Name(), err)
	}
	if info.NumberOfLinks != 1 || info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("linked file %q: %w", file.Name(), ErrPath)
	}
	return nil
}
