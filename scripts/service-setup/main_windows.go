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
	"golang.org/x/sys/windows/registry"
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
	if len(args) == 0 {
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
	var dir string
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
		if len(argv) < 4 || argv[2] != "-config" || !filepath.IsAbs(argv[3]) || !strings.EqualFold(c.ServiceStartName, "LocalSystem") {
			return errors.New("unsupported PlanckHost configuration")
		}
		dir = argv[3]
	}
	// Span the installer's file-copy phase without replacing the existing SCM
	// entry. Keep only the previous state, never paths or arguments, in HKLM.
	key, _, err := registry.CreateKey(registry.LOCAL_MACHINE, `SOFTWARE\Planck`, registry.QUERY_VALUE|registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return err
	}
	defer key.Close()
	const state = "HostBeforeSetup"
	switch args[0] {
	case "prepare":
		prior := "absent"
		if s != nil {
			st, err := s.Query()
			if err != nil {
				return err
			}
			prior = "stopped"
			if st.State != svc.Stopped && st.State != svc.StopPending {
				prior = "running"
			}
		}
		if err := key.SetStringValue(state, prior); err != nil {
			return err
		}
		if s != nil {
			return stop(s)
		}
		return nil
	case "remove":
		if s != nil {
			if err := stop(s); err != nil {
				return err
			}
			if err := s.Delete(); err != nil {
				return err
			}
		}
		fallthrough
	case "commit":
		err := key.DeleteValue(state)
		if errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	case "quiesce":
		if s != nil {
			return stop(s)
		}
		return nil
	}
	prior, _, err := key.GetStringValue(state)
	if err != nil {
		if args[0] == "rollback" && errors.Is(err, registry.ErrNotExist) {
			return nil
		}
		return err
	}
	if args[0] == "rollback" {
		if s != nil {
			switch prior {
			case "absent":
				if err := stop(s); err != nil {
					return err
				}
				if err := s.Delete(); err != nil {
					return err
				}
			case "running":
				if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
					return err
				}
				if err := wait(s, svc.Running, ""); err != nil {
					return err
				}
			}
		}
		return key.DeleteValue(state)
	}
	if args[0] != "install" {
		return errors.New("invalid service action")
	}
	if s != nil {
		if prior == "stopped" {
			return nil
		}
		if prior != "running" {
			return errors.New("PlanckHost changed during setup")
		}
		return start(s, dir)
	}
	if prior != "absent" {
		return errors.New("PlanckHost disappeared during setup")
	}
	from, err := profile(args[1:])
	if err != nil {
		return err
	}
	dir, err = winsvc.PrepareConfig(from)
	if err != nil {
		return err
	}
	cfg := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		DisplayName:      "Planck Host",
		ServiceStartName: "LocalSystem",
	}
	s, err = m.CreateService(winsvc.ServiceName, exe, cfg, "service", "-config", dir)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := start(s, dir); err != nil {
		return errors.Join(err, stop(s), s.Delete())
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
	legacy := task("/Query") == nil
	if legacy || windows.WTSGetActiveConsoleSessionId() != 0xffffffff {
		marker = filepath.Join(dir, "host.ready")
		if err := os.Remove(marker); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if legacy {
		host, errLookup := legacyHost(sys)
		if errLookup != nil {
			return errLookup
		}
		// /End can fail for an idle task. A cmd/conhost child can also
		// survive it; match only the host beside this task's run-host.cmd.
		_ = task("/End")
		defer func() {
			if err != nil {
				err = errors.Join(err, stop(s), task("/Run"))
			}
		}()
		if err = stopLegacyHost(host); err != nil {
			return err
		}
	}
	if err = s.Start(); err != nil {
		return err
	}
	if err = wait(s, svc.Running, marker); err != nil {
		return err
	}
	if legacy {
		return task("/Delete", "/F")
	}
	return nil
}
