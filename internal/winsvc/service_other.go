//go:build !windows

package winsvc

// ServiceName is the service scripts/install-windows.ps1 installs.
const ServiceName = "PlanckHost"

// State is whether a service is installed and running.
type State struct {
	Installed, Running bool
}

// Query reports no service: services are Windows only.
func Query(string) (State, error) { return State{}, nil }

// WaitStop does nothing off Windows, where signals stop the host.
func WaitStop(func()) {}
