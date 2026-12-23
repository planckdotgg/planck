package session

import (
	"os"

	"golang.org/x/sys/unix"
)

func renameExclusive(dir *os.File, tmp, dest string) error {
	fd := int(dir.Fd())
	return unix.Renameat2(fd, tmp, fd, dest, unix.RENAME_NOREPLACE)
}
