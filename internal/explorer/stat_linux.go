//go:build linux

package explorer

import (
	"os"
	"os/user"
	"strconv"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/robertocjunior/navi/internal/i18n"
)

// fileTimes returns the creation time (zero if the filesystem doesn't report it) and the last access.
func fileTimes(path string, fi os.FileInfo) (birth, access time.Time) {
	var stx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, path, unix.AT_SYMLINK_NOFOLLOW, unix.STATX_BTIME|unix.STATX_ATIME, &stx); err == nil {
		if stx.Mask&unix.STATX_BTIME != 0 {
			birth = time.Unix(stx.Btime.Sec, int64(stx.Btime.Nsec))
		}
		if stx.Mask&unix.STATX_ATIME != 0 {
			access = time.Unix(stx.Atime.Sec, int64(stx.Atime.Nsec))
		}
		return
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); ok {
		access = time.Unix(st.Atim.Sec, st.Atim.Nsec)
	}
	return
}

// owner returns the file's "user (group …)" text.
func owner(fi os.FileInfo) string {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	uid, gid := strconv.Itoa(int(st.Uid)), strconv.Itoa(int(st.Gid))
	u, g := uid, gid
	if x, err := user.LookupId(uid); err == nil {
		u = x.Username
	}
	if x, err := user.LookupGroupId(gid); err == nil {
		g = x.Name
	}
	return i18n.T("props.owner_value", "user", u, "group", g)
}
