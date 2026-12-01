//go:build !linux

package fileops

import "os"

// RenameNoReplace renames old to new, failing (os.ErrExist) if new already exists.
func RenameNoReplace(oldpath, newpath string) error { return renameChecked(oldpath, newpath) }

func openNoFollow(p string) (*os.File, error) { return os.Open(p) }
