//go:build linux

package explorer

import (
	"io/fs"
	"os"
	"strconv"

	"golang.org/x/sys/unix"
)

// chmodNoFollow changes the permissions of path WITHOUT following a symbolic
// link: chmod() on a link changes the TARGET (e.g. a file swapped for a link to
// ~/.ssh/id_rsa between opening the window and Apply would become readable by
// everyone). It opens the item itself with O_PATH|O_NOFOLLOW, refuses links
// and applies through the descriptor (/proc/self/fd, as glibc does in
// fchmodat with AT_SYMLINK_NOFOLLOW).
func chmodNoFollow(path string, mode os.FileMode) error {
	fd, err := unix.Open(path, unix.O_PATH|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	defer unix.Close(fd)
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	if st.Mode&unix.S_IFMT == unix.S_IFLNK {
		return &fs.PathError{Op: "chmod", Path: path, Err: unix.ELOOP}
	}
	m := uint32(mode.Perm())
	if mode&fs.ModeSetuid != 0 {
		m |= unix.S_ISUID
	}
	if mode&fs.ModeSetgid != 0 {
		m |= unix.S_ISGID
	}
	if mode&fs.ModeSticky != 0 {
		m |= unix.S_ISVTX
	}
	if err := unix.Chmod("/proc/self/fd/"+strconv.Itoa(fd), m); err != nil {
		return &fs.PathError{Op: "chmod", Path: path, Err: err}
	}
	return nil
}
