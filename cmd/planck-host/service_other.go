//go:build !windows

package main

import (
	"fmt"
	"io"
)

func serviceMain(_ []string, errOut io.Writer) int {
	fmt.Fprintln(errOut, "planck-host service: Windows only")
	return 2
}
