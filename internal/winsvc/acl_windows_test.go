//go:build windows

package winsvc

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// TestLockDir: the service's config directory grants LocalSystem and
// Administrators only, with no inherited access from its parent. The test
// hands the directory back to its owner, who keeps the right to change its
// DACL, so the temp directory can go.
func TestLockDir(t *testing.T) {
	dir := t.TempDir()
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		sd, err := windows.SecurityDescriptorFromString("D:(A;OICI;FA;;;" + u.User.Sid.String() + ")")
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, _ := sd.DACL()
		if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.UNPROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
			t.Errorf("restore %s: %v", dir, err)
		}
	})
	if err := lockDir(dir); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	got := sd.String()
	if !strings.HasPrefix(got, "D:PAI(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)") || strings.Count(got, "(A;") != 2 {
		t.Fatalf("DACL %s, want SYSTEM and Administrators only, protected", got)
	}
}
