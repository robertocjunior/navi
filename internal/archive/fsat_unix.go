//go:build unix

package archive

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// openParent opens (inside root, unable to escape it) the parent folder of rel
// and also returns the final name.
func openParent(root *os.Root, rel string) (*os.File, string, error) {
	f, err := root.Open(filepath.FromSlash(path.Dir(rel)))
	if err != nil {
		return nil, "", err
	}
	fi, err := f.Stat()
	if err != nil || !fi.IsDir() {
		f.Close()
		return nil, "", errors.New("invalid parent folder")
	}
	return f, path.Base(rel), nil
}

// symlinkAt creates the link rel → target relative to a folder opened through
// root: even if someone swaps a parent folder for a link during extraction,
// the link is never created outside the extraction folder. Fails (EEXIST) if
// rel exists.
func symlinkAt(root *os.Root, _ string, rel, target string) error {
	d, name, err := openParent(root, rel)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := unix.Symlinkat(target, int(d.Fd()), name); err != nil {
		return &os.PathError{Op: "symlink", Path: rel, Err: err}
	}
	return nil
}

// lchtimesAt sets the time of rel without following links (neither in the
// final component nor outside root).
func lchtimesAt(root *os.Root, _ string, rel string, t time.Time) error {
	d, name, err := openParent(root, rel)
	if err != nil {
		return err
	}
	defer d.Close()
	ts := []unix.Timespec{unix.NsecToTimespec(t.UnixNano()), unix.NsecToTimespec(t.UnixNano())}
	return unix.UtimesNanoAt(int(d.Fd()), name, ts, unix.AT_SYMLINK_NOFOLLOW)
}

// openNoFollow opens p for reading without following a link in the final
// component and without blocking on a FIFO (an item swapped after the Lstat is
// not followed).
func openNoFollow(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}

// openNonBlock opens p for reading without blocking on a FIFO or device so the
// caller can immediately inspect Stat() and reject non-regular files.
func openNonBlock(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
