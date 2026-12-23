package session

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func isLink(info os.FileInfo) bool {
	d, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || d.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

func markDownload(r *os.Root, tmp string, _ *os.File) {
	// os.Root rejects colons. Address only the fixed ADS suffix relative to
	// the pinned destination directory, without following reparse points.
	dir, err := r.Open(".")
	if err != nil {
		return
	}
	defer dir.Close()
	name, err := windows.NewNTUnicodeString(tmp + ":Zone.Identifier")
	if err != nil {
		return
	}
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: windows.Handle(dir.Fd()), ObjectName: name, Attributes: windows.OBJ_DONT_REPARSE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	var handle windows.Handle
	var ios windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&handle, windows.FILE_WRITE_DATA|windows.SYNCHRONIZE, &attr, &ios, nil, windows.FILE_ATTRIBUTE_NORMAL, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_CREATE, windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_NON_DIRECTORY_FILE, 0, 0)
	if err == nil {
		defer windows.CloseHandle(handle)
		var n uint32
		_ = windows.WriteFile(handle, []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), &n, nil)
	}
}

func withDestination(dir string, fn func(string) error) error {
	var token windows.Token
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	if user.User.Sid.IsWellKnown(windows.WinLocalSystemSid) {
		if err = windows.WTSQueryUserToken(windows.WTSGetActiveConsoleSessionId(), &token); err != nil {
			return err
		}
		defer token.Close()
		var imp windows.Token
		if err = windows.DuplicateTokenEx(token, windows.TOKEN_IMPERSONATE|windows.TOKEN_QUERY, nil, windows.SecurityImpersonation, windows.TokenImpersonation, &imp); err != nil {
			return err
		}
		defer imp.Close()
		runtime.LockOSThread()
		if err = windows.SetThreadToken(nil, imp); err != nil {
			runtime.UnlockOSThread()
			return err
		}
		defer func() {
			if windows.RevertToSelf() == nil {
				runtime.UnlockOSThread()
			}
		}()
	}
	if dir == "" {
		downloads, err := token.KnownFolderPath(windows.FOLDERID_Downloads, 0)
		if err != nil {
			return err
		}
		dir = filepath.Join(downloads, "Planck")
	}
	return fn(dir)
}

func unsupportedLink(err error) bool {
	return errors.Is(err, windows.ERROR_INVALID_FUNCTION) || errors.Is(err, windows.ERROR_NOT_SAME_DEVICE)
}

func renameExclusive(dir *os.File, tmp, dest string) error {
	src, err := windows.NewNTUnicodeString(tmp)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16FromString(dest)
	if err != nil {
		return err
	}
	root := windows.Handle(dir.Fd())
	attr := windows.OBJECT_ATTRIBUTES{RootDirectory: root, ObjectName: src, Attributes: windows.OBJ_DONT_REPARSE}
	attr.Length = uint32(unsafe.Sizeof(attr))
	var h windows.Handle
	var ios windows.IO_STATUS_BLOCK
	err = windows.NtCreateFile(&h, windows.DELETE|windows.SYNCHRONIZE, &attr, &ios, nil, 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, windows.FILE_OPEN, windows.FILE_SYNCHRONOUS_IO_NONALERT|windows.FILE_NON_DIRECTORY_FILE, 0, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	// FILE_RENAME_INFORMATION with ReplaceIfExists clear, relative to the pinned directory.
	var info struct {
		replace byte
		root    windows.Handle
		length  uint32
		name    [256]uint16
	}
	if len(dst) > len(info.name) {
		return errInvalidFile
	}
	info.root = root
	info.length = uint32(2 * (len(dst) - 1))
	copy(info.name[:], dst)
	err = windows.NtSetInformationFile(h, &ios, &info.replace, uint32(unsafe.Sizeof(info)), windows.FileRenameInformation)
	if err == windows.STATUS_OBJECT_NAME_COLLISION {
		return os.ErrExist
	}
	return err
}
