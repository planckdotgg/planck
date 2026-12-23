package session

import (
	"fmt"
	"os"
	"time"

	"golang.org/x/sys/unix"
)

func markDownload(_ *os.Root, _ string, f *os.File) {
	_ = unix.Fsetxattr(int(f.Fd()), "com.apple.quarantine", []byte(fmt.Sprintf("0081;%x;Planck;", time.Now().Unix())), 0)
}
