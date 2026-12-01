package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/planckdotgg/planck/internal/winsvc"
	"github.com/planckdotgg/planck/pkg/config"
)

// migrateMain copies the user's host identity and pairings into the
// service's config directory: planck-host migrate-config -to DIR.
func migrateMain(args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("planck-host migrate-config", flag.ContinueOnError)
	fs.SetOutput(errOut)
	from := fs.String("from", "", "the user's config directory (default: the user config dir /planck)")
	to := fs.String("to", "", "the service's config directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *to == "" {
		fmt.Fprintln(errOut, "planck-host migrate-config: -to is required")
		return 2
	}
	if *from == "" {
		d, err := config.Dir()
		if err != nil {
			fmt.Fprintln(errOut, "planck-host migrate-config:", err)
			return 1
		}
		*from = d
	}
	m, err := winsvc.MigrateConfig(*from, *to)
	if err != nil {
		fmt.Fprintln(errOut, "planck-host migrate-config:", err)
		return 1
	}
	line := func(what string, names []string) {
		if len(names) > 0 {
			fmt.Fprintf(out, "%s: %s\n", what, strings.Join(names, ", "))
		}
	}
	line("copied", m.Copied)
	line("kept (already there)", m.Kept)
	line("not in "+*from, m.Missing)
	return 0
}
