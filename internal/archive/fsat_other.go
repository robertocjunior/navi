//go:build !unix

package archive

import (
	"os"
	"path/filepath"
	"time"
)

func symlinkAt(_ *os.Root, dir, rel, target string) error {
	return os.Symlink(target, filepath.Join(dir, filepath.FromSlash(rel)))
}

func lchtimesAt(_ *os.Root, dir, rel string, t time.Time) error {
	return os.Chtimes(filepath.Join(dir, filepath.FromSlash(rel)), t, t)
}

func openNoFollow(p string) (*os.File, error) { return os.Open(p) }

func openNonBlock(p string) (*os.File, error) { return os.Open(p) }
