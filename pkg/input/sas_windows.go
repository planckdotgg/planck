//go:build windows

package input

import (
	"sync"

	"golang.org/x/sys/windows"
)

var procSendSAS = windows.NewLazySystemDLL("sas.dll").NewProc("SendSAS")

// SendSAS asks Windows for the secure attention sequence, as Ctrl+Alt+Del
// pressed on its own keyboard does; injected keys cannot. Windows acts on
// it only for a service or LocalSystem caller, or an app it trusts with UI
// access, and only when the SoftwareSASGeneration policy allows that
// caller; otherwise it does nothing, and says nothing.
func SendSAS() error {
	if err := procSendSAS.Find(); err != nil {
		return err
	}
	procSendSAS.Call(sasAsUser(runningAsSystem()))
	return nil
}

// sasAsUser is SendSAS's AsUser argument: FALSE for a LocalSystem
// caller (a host the Windows service started), TRUE for a user's own.
func sasAsUser(system bool) uintptr {
	if system {
		return 0
	}
	return 1
}

var runningAsSystem = sync.OnceValue(func() bool {
	return isLocalSystem(windows.GetCurrentProcessToken())
})

// isLocalSystem reports whether token is LocalSystem's (S-1-5-18).
func isLocalSystem(token windows.Token) bool {
	u, err := token.GetTokenUser()
	if err != nil {
		return false
	}
	return u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}
