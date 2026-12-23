// Command service-setup manages the machine host for both Windows installers.
package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/planckdotgg/planck/internal/winsvc"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// Deferred MSI actions run as SYSTEM. Only import a profile when the
// initiating SID matches a logged-in administrator, never an arbitrary
// AppDataFolder property supplied on the command line.
func profile(args []string) (string, error) {
	var token windows.Token
	if len(args) > 0 {
		if err := windows.WTSQueryUserToken(windows.WTSGetActiveConsoleSessionId(), &token); err != nil {
			return "", nil
		}
		defer token.Close()
		u, err := token.GetTokenUser()
		if err != nil {
			return "", err
		}
		if u.User.Sid.String() != args[0] {
			return "", nil
		}
		groups, err := token.GetTokenGroups()
		if err != nil {
			return "", err
		}
		admin := false
		for _, group := range groups.AllGroups() {
			if group.Sid.IsWellKnown(windows.WinBuiltinAdministratorsSid) {
				admin = true
			}
		}
		if !admin {
			return "", nil
		}
	}
	path, err := token.KnownFolderPath(windows.FOLDERID_RoamingAppData, 0)
	if err != nil {
		return "", err
	}
	return filepath.Join(path, "planck"), nil
}

func run(args []string) error {
	if len(args) == 0 || (args[0] != "stop" && args[0] != "remove" && args[0] != "install") {
		return errors.New("invalid service action")
	}
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return err
	}
	exe := filepath.Join(root, "Planck", "planck-host.exe")
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(winsvc.ServiceName)
	if err != nil && !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return err
	}
	if s != nil {
		defer s.Close()
		c, err := s.Config()
		if err != nil {
			return err
		}
		argv, err := windows.DecomposeCommandLine(c.BinaryPathName)
		if err != nil || len(argv) < 2 || !strings.EqualFold(argv[0], exe) || argv[1] != "service" {
			return errors.New("another installation owns PlanckHost")
		}
		if err := stop(s); err != nil {
			return err
		}
	}
	switch args[0] {
	case "stop":
		return nil
	case "remove":
		if s != nil {
			return s.Delete()
		}
		return nil
	}
	from, err := profile(args[1:])
	if err != nil {
		return err
	}
	dir, err := winsvc.PrepareConfig(from)
	if err != nil {
		return err
	}
	cfg := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		DisplayName:      "Planck Host",
		ServiceStartName: "LocalSystem",
		BinaryPathName:   windows.ComposeCommandLine([]string{exe, "service", "-config", dir}),
	}
	fresh := s == nil
	if fresh {
		s, err = m.CreateService(winsvc.ServiceName, exe, cfg, "service", "-config", dir)
		if err != nil {
			return err
		}
		defer s.Close()
	} else if err := s.UpdateConfig(cfg); err != nil {
		return err
	}
	if err := start(s, dir); err != nil {
		if fresh {
			err = errors.Join(err, s.Delete())
		}
		return err
	}
	return nil
}

func stop(s *mgr.Service) error {
	state, err := s.Query()
	if err != nil || state.State == svc.Stopped {
		return err
	}
	if state.State != svc.StopPending {
		if _, err := s.Control(svc.Stop); err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return err
		}
	}
	return wait(s, svc.Stopped, "")
}

func wait(s *mgr.Service, want svc.State, marker string) error {
	for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(250 * time.Millisecond) {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == want {
			if marker == "" {
				return nil
			}
			if _, err := os.Stat(marker); err == nil {
				return nil
			}
		}
	}
	return fmt.Errorf("PlanckHost timed out waiting for state %d (%s)", want, marker)
}

func start(s *mgr.Service, dir string) (err error) {
	if err = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400); err != nil {
		return err
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return err
	}
	task := func(action string, args ...string) error {
		return exec.Command(filepath.Join(sys, "schtasks.exe"), append([]string{action, "/TN", `\Planck Host`}, args...)...).Run()
	}
	marker := ""
	if task("/Query") == nil {
		if err = task("/End"); err != nil {
			return err
		}
		marker = filepath.Join(dir, "host.ready")
		defer func() {
			if err != nil {
				err = errors.Join(err, stop(s), task("/Run"))
			}
		}()
	}
	if err = s.Start(); err != nil {
		return err
	}
	if err = wait(s, svc.Running, marker); err != nil {
		return err
	}
	if marker != "" {
		return task("/Delete", "/F")
	}
	return nil
}
