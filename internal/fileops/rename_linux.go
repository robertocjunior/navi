package fileops

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// RenameNoReplace renames old to new, failing (os.ErrExist) if new already
// exists. Uses renameat2(RENAME_NOREPLACE), which is atomic; on file systems
// without support (e.g. WSL drvfs) it uses linkNoReplace (atomic for files and
// links) and, for folders, checks first and uses a plain rename.
func RenameNoReplace(oldpath, newpath string) error {
	err := unix.Renameat2(unix.AT_FDCWD, oldpath, unix.AT_FDCWD, newpath, unix.RENAME_NOREPLACE)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, unix.EEXIST):
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
	case errors.Is(err, unix.EINVAL), errors.Is(err, unix.ENOSYS), errors.Is(err, unix.ENOTSUP), errors.Is(err, unix.EPERM):
		if done, lerr := linkNoReplace(oldpath, newpath); done {
			return lerr
		}
		return renameChecked(oldpath, newpath)
	}
	return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: err}
}

// linkNoReplace moves a non-folder item with link()+unlink(): link() fails
// atomically with EEXIST, so nothing that appears at the destination between
// the check and the rename (a race) is overwritten. done=false: link could not
// be used (folder, file system without hard links…) and nothing was done.
func linkNoReplace(oldpath, newpath string) (done bool, err error) {
	fi, err := os.Lstat(oldpath)
	if err != nil || fi.IsDir() {
		return false, nil
	}
	if err := unix.Linkat(unix.AT_FDCWD, oldpath, unix.AT_FDCWD, newpath, 0); err != nil {
		if errors.Is(err, unix.EEXIST) {
			return true, &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
		}
		if errors.Is(err, unix.EXDEV) {
			return true, &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: syscall.EXDEV}
		}
		return false, nil
	}
	// the new name must be the same item (not one that appeared in its place)
	nfi, err := os.Lstat(newpath)
	if err != nil || !os.SameFile(fi, nfi) {
		return true, &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
	}
	if err := os.Remove(oldpath); err != nil {
		_ = os.Remove(newpath)
		return true, &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: unwrapPath(err)}
	}
	return true, nil
}

// openNoFollow opens p for reading without following a link in the final
// component and without blocking on a FIFO.
func openNoFollow(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
}
