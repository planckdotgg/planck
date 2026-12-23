package session

import (
	"errors"
	"os"
	"syscall"
	"testing"
)

func TestPublishWithoutLinks(t *testing.T) {
	r, err := os.OpenRoot(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.WriteFile("tmp", []byte("new"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := r.WriteFile("existing", []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	dir, err := r.Open(".")
	if err != nil {
		t.Fatal(err)
	}
	defer dir.Close()
	if err := renameExclusive(dir, "tmp", "existing"); !errors.Is(err, os.ErrExist) {
		t.Fatalf("late collision: %v", err)
	}
	for _, reason := range []error{syscall.EPERM, syscall.EXDEV, syscall.ENOTSUP, syscall.EOPNOTSUPP, errors.ErrUnsupported} {
		if err := publishFallback(r, "tmp", "existing", &os.LinkError{Err: reason}); !errors.Is(err, os.ErrExist) {
			t.Fatal(err)
		}
	}
	if err := publishFallback(r, "tmp", "new", syscall.EIO); !errors.Is(err, syscall.EIO) {
		t.Fatal(err)
	}
	if err := publishFallback(r, "tmp", "new", errors.ErrUnsupported); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"existing": "old", "new": "new"} {
		if b, err := r.ReadFile(name); err != nil || string(b) != want {
			t.Fatal(name, string(b), err)
		}
	}
}
