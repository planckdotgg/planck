//go:build windows

package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"

	"github.com/planckdotgg/planck/internal/winsvc"
)

// serviceMain runs as the PlanckHost service: planck-host service
// [-config DIR] [-- host flags]. The host itself runs as a worker in the
// console session, with the flags after --.
func serviceMain(args []string, errOut io.Writer) int {
	fs := flag.NewFlagSet("planck-host service", flag.ContinueOnError)
	fs.SetOutput(errOut)
	dir := fs.String("config", filepath.Join(os.Getenv("ProgramData"), "Planck", "host"), "the host's config directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if ok, err := winsvc.IsService(); err != nil || !ok {
		fmt.Fprintf(errOut, "planck-host service: run by the service control manager only (sc.exe start %s)\n", winsvc.ServiceName)
		return 2
	}
	exe, err := os.Executable()
	if err != nil {
		return 1
	}
	logPath := filepath.Join(*dir, "logs", "planck-host.log")
	logger := log.New(io.Discard, "", log.LstdFlags)
	if err := os.MkdirAll(filepath.Dir(logPath), 0o700); err == nil {
		if f, err := os.OpenFile(filepath.Join(*dir, "logs", "service.log"), os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600); err == nil {
			defer f.Close()
			logger.SetOutput(f)
		}
	}
	l := &winsvc.ConsoleLauncher{Exe: exe, Args: append([]string{"run", "-config", *dir}, fs.Args()...), LogPath: logPath}
	defer l.Close()
	if err := winsvc.RunService(winsvc.ServiceName, winsvc.NewSupervisor(l, logger.Printf)); err != nil {
		logger.Printf("planck-host service: %v", err)
		return 1
	}
	return 0
}
