//go:build windows

package winsvc

import (
	"context"
	"errors"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// sessionEvents are the SERVICE_CONTROL_SESSIONCHANGE reasons that can
// move the console to another session: console connect and disconnect,
// logon and logoff.
var sessionEvents = map[uint32]bool{
	windows.WTS_CONSOLE_CONNECT: true, windows.WTS_CONSOLE_DISCONNECT: true,
	windows.WTS_SESSION_LOGON: true, windows.WTS_SESSION_LOGOFF: true,
}

// IsService reports whether this process was started by the service
// control manager.
func IsService() (bool, error) { return svc.IsWindowsService() }

// RunService serves the service control manager as service name until it
// stops the service, running sup meanwhile.
func RunService(name string, sup *Supervisor) error {
	return svc.Run(name, &handler{sup: sup})
}

type handler struct{ sup *Supervisor }

func (h *handler) Execute(_ []string, req <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	const accepts = svc.AcceptStop | svc.AcceptShutdown | svc.AcceptSessionChange
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	events := make(chan Event, 8)
	done := make(chan struct{})
	go func() { h.sup.Run(ctx, events); close(done) }()
	status <- svc.Status{State: svc.Running, Accepts: accepts}
	for {
		select {
		case c := <-req:
			switch c.Cmd {
			case svc.Interrogate:
				status <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				status <- svc.Status{State: svc.StopPending, WaitHint: uint32((h.sup.Grace + 5e9) / 1e6)}
				cancel()
				<-done
				return false, 0
			case svc.SessionChange:
				if sessionEvents[c.EventType] {
					select {
					case events <- SessionChanged:
					default:
					}
				}
			}
		case <-done:
			cancel()
			return false, 1
		}
	}
}

// ServiceName is the service scripts/install-windows.ps1 installs.
const ServiceName = "PlanckHost"

// State is whether a service is installed and running.
type State struct {
	Installed, Running bool
}

// Query reports the state of service name. It needs no elevation.
func Query(name string) (State, error) {
	m, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return State{}, err
	}
	defer windows.CloseServiceHandle(m)
	n, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return State{}, err
	}
	h, err := windows.OpenService(m, n, windows.SERVICE_QUERY_STATUS)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return State{}, nil
	}
	if err != nil {
		return State{}, err
	}
	s := &mgr.Service{Name: name, Handle: h}
	defer s.Close()
	st, err := s.Query()
	if err != nil {
		return State{Installed: true}, err
	}
	return State{Installed: true, Running: st.State != svc.Stopped}, nil
}
