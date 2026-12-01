//go:build !linux

package explorer

import (
	"errors"
	"os"
)

// chmodNoFollow: without O_PATH, checks with Lstat that it is not a link and uses chmod.
func chmodNoFollow(path string, mode os.FileMode) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return errors.New("is a symbolic link")
	}
	return os.Chmod(path, mode)
}
