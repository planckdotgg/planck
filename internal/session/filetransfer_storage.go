package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"unicode"

	"github.com/planckdotgg/planck/pkg/wire"
)

const fileDestination = "Downloads/Planck"

var errInvalidFile = errors.New("Invalid file or transfer limit exceeded")
var reservedDevice = regexp.MustCompile(`(?i)^(CON|PRN|AUX|NUL|CONIN\$|CONOUT\$|COM[1-9¹²³]|LPT[1-9¹²³])$`)
var partialName = regexp.MustCompile(`^\.planck-part-[0-9]+-[0-9]+$`)

func validFilePath(name string) bool {
	if len(name) > wire.MaxFilePath || name == "." || !fs.ValidPath(name) || strings.Count(name, "/") >= 16 || strings.ContainsAny(name, `\:<>"|?*`) || strings.IndexFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) >= 0 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		base, _, _ := strings.Cut(part, ".")
		if len(part) > 255 || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") || reservedDevice.MatchString(strings.TrimRight(base, " ")) || strings.HasPrefix(strings.ToLower(part), ".planck-part-") {
			return false
		}
	}
	return true
}

func validOffer(m *wire.FileOffer) bool {
	if m.TransferID == 0 || len(m.Files) == 0 || len(m.Files) > wire.MaxFiles {
		return false
	}
	var total uint64
	for _, f := range m.Files {
		if !validFilePath(f.Path) || f.Size > wire.MaxFileBytes {
			return false
		}
		total += f.Size
	}
	return total == m.TotalBytes && total <= wire.MaxBatchBytes
}

type sourceFile struct {
	name string
	info os.FileInfo
}

func (s sourceFile) open() (*os.File, error) {
	info, err := os.Lstat(s.name)
	if err != nil || isLink(info) || !os.SameFile(info, s.info) {
		return nil, errInvalidFile
	}
	f, err := os.Open(s.name)
	if err != nil {
		return nil, err
	}
	info, err = f.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(info, s.info) || info.Size() != s.info.Size() {
		f.Close()
		return nil, errInvalidFile
	}
	return f, nil
}

func collectFiles(ctx context.Context, id uint64, paths []string) (*wire.FileOffer, []sourceFile, error) {
	m := &wire.FileOffer{TransferID: id}
	var sources []sourceFile
	for _, p := range paths {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p || p == filepath.Dir(p) {
			return nil, nil, errInvalidFile
		}
		err := filepath.WalkDir(p, func(name string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			info, err := os.Lstat(name)
			if err != nil || isLink(info) {
				return errInvalidFile
			}
			rel, err := filepath.Rel(filepath.Dir(p), name)
			rel = filepath.ToSlash(rel)
			if err != nil || !validFilePath(rel) {
				return errInvalidFile
			}
			if info.IsDir() {
				return nil
			}
			size := uint64(info.Size())
			if !info.Mode().IsRegular() || size > wire.MaxFileBytes || len(sources) >= wire.MaxFiles || size+m.TotalBytes > wire.MaxBatchBytes {
				return errInvalidFile
			}
			m.Files = append(m.Files, wire.FileOfferEntry{Path: rel, Size: size})
			m.TotalBytes += size
			sources = append(sources, sourceFile{name, info})
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	if !validOffer(m) {
		return nil, nil, errInvalidFile
	}
	if _, err := wire.AppendMessage(nil, m); err != nil {
		return nil, nil, errInvalidFile
	}
	return m, sources, nil
}

// Open each component relative to its parent, never a resolved client path.
func fileDirectory(base, rel string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(base) || !fs.ValidPath(rel) || rel == "." {
		return nil, errInvalidFile
	}
	info, err := os.Lstat(base)
	if err != nil || isLink(info) || !info.IsDir() {
		return nil, errInvalidFile
	}
	r, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	actual, err := r.Stat(".")
	if err != nil || !os.SameFile(info, actual) {
		r.Close()
		return nil, errInvalidFile
	}
	for _, part := range strings.Split(rel, "/") {
		if part == "." {
			continue
		}
		if create {
			if err = r.Mkdir(part, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				r.Close()
				return nil, err
			}
		}
		info, err = r.Lstat(part)
		if err != nil || isLink(info) || !info.IsDir() {
			r.Close()
			return nil, errInvalidFile
		}
		child, err := r.OpenRoot(part)
		r.Close()
		if err != nil {
			return nil, err
		}
		actual, err := child.Stat(".")
		if err != nil || !os.SameFile(info, actual) {
			child.Close()
			return nil, errInvalidFile
		}
		r = child
	}
	return r, nil
}

func sweepFiles(dir string) {
	dir = filepath.Clean(dir)
	r, err := fileDirectory(filepath.Dir(dir), filepath.Base(dir), false)
	if err != nil {
		return
	}
	defer r.Close()
	_ = fs.WalkDir(r.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		info, err := d.Info()
		if err != nil || isLink(info) || strings.Count(name, "/") >= 16 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if info.Mode().IsRegular() && partialName.MatchString(d.Name()) {
			_ = r.Remove(filepath.FromSlash(name))
		}
		return nil
	})
}

func saveFile(ctx context.Context, dir string, h wire.FileHeader, name string, src io.Reader, progress func(uint64), publish func(func() error) error) error {
	if !validFilePath(name) || h.DeclaredSize > wire.MaxFileBytes || h.FileIndex >= wire.MaxFiles {
		return errInvalidFile
	}
	dir = filepath.Clean(dir)
	baseDir, leaf := filepath.Dir(dir), filepath.Base(dir)
	// Linux accounts may not yet have a Downloads directory.
	if filepath.Base(baseDir) == "Downloads" {
		baseDir, leaf = filepath.Dir(baseDir), path.Join("Downloads", leaf)
	}
	r, err := fileDirectory(baseDir, path.Join(leaf, path.Dir(name)), true)
	if err != nil {
		return err
	}
	defer r.Close()
	tmp := fmt.Sprintf(".planck-part-%d-%d", h.TransferID, h.FileIndex)
	f, err := r.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer r.Remove(tmp)
	defer f.Close()
	hash := sha256.New()
	buf := make([]byte, 64<<10)
	for n := uint64(0); n < h.DeclaredSize; {
		if err := ctx.Err(); err != nil {
			return err
		}
		part := buf[:min(uint64(len(buf)), h.DeclaredSize-n)]
		if _, err := io.ReadFull(src, part); err != nil {
			return err
		}
		if _, err := f.Write(part); err != nil {
			return err
		}
		hash.Write(part)
		n += uint64(len(part))
		progress(n)
	}
	var sum [sha256.Size]byte
	if _, err := io.ReadFull(src, sum[:]); err != nil || !bytes.Equal(sum[:], hash.Sum(nil)) {
		return errInvalidFile
	}
	if n, err := src.Read(buf[:1]); n != 0 || err != io.EOF {
		return errInvalidFile
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	markDownload(r, tmp, f)
	if err := f.Close(); err != nil {
		return err
	}
	base := path.Base(name)
	ext := path.Ext(base)
	if ext == base {
		ext = ""
	}
	for i := 0; i < 10000; i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		dest := base
		if i != 0 {
			dest = fmt.Sprintf("%s (%d)%s", strings.TrimSuffix(base, ext), i, ext)
		}
		// A hard link publishes the verified contents atomically without replacing an existing entry.
		current, e := r.Lstat(tmp)
		if e != nil || isLink(current) || !os.SameFile(info, current) {
			return errInvalidFile
		}
		err = publish(func() error {
			if err := r.Link(tmp, dest); err != nil {
				return publishFallback(r, tmp, dest, err)
			}
			return nil
		})
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if info, e := r.Lstat(dest); e == nil && isLink(info) {
			return errInvalidFile
		}
	}
	return errInvalidFile
}

func publishFallback(r *os.Root, tmp, dest string, err error) error {
	if !errors.Is(err, errors.ErrUnsupported) && !errors.Is(err, syscall.ENOTSUP) && !errors.Is(err, syscall.EOPNOTSUPP) && !errors.Is(err, syscall.EXDEV) && !errors.Is(err, syscall.EPERM) && !unsupportedLink(err) {
		return err
	}
	if _, err := r.Lstat(dest); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// An entry can appear after Lstat. Never use a replacing rename.
	dir, err := r.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	return renameExclusive(dir, tmp, dest)
}
