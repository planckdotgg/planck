//go:build windows

package winsvc

import "golang.org/x/sys/windows"

// serviceDirSDDL grants full control to LocalSystem and Administrators
// only, inherited by everything below, and drops what the parent grants.
const serviceDirSDDL = "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)"

// lockDir gives dir serviceDirSDDL's access.
func lockDir(dir string) error {
	sd, err := windows.SecurityDescriptorFromString(serviceDirSDDL)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
