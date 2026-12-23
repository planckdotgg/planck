package winsvc

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

// PrepareConfig creates the protected machine directories before writing
// anything. ProgramData permits ordinary users to create top-level folders.
func PrepareConfig(from string) (string, error) {
	dir, err := windows.KnownFolderPath(windows.FOLDERID_ProgramData, 0)
	if err != nil {
		return "", err
	}
	sd, err := windows.SecurityDescriptorFromString(serviceDirSDDL)
	if err != nil {
		return "", err
	}
	sa := &windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	for _, name := range []string{"Planck", "host"} {
		dir = filepath.Join(dir, name)
		p, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			return "", err
		}
		if err = windows.CreateDirectory(p, sa); errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			attr, err := windows.GetFileAttributes(p)
			if err != nil {
				return "", err
			}
			if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
				return "", fmt.Errorf("unsafe directory: %s", dir)
			}
			info, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
			if err != nil {
				return "", err
			}
			owner, _, err := info.Owner()
			if err != nil {
				return "", err
			}
			if !owner.IsWellKnown(windows.WinLocalSystemSid) && !owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
				return "", fmt.Errorf("unsafe owner: %s", dir)
			}
			if err := lockDir(dir); err != nil {
				return "", err
			}
		} else if err != nil {
			return "", err
		}
	}
	if err := initConfig(from, dir); err != nil {
		return "", err
	}
	if err := os.Remove(filepath.Join(dir, "host.ready")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return dir, nil
}
