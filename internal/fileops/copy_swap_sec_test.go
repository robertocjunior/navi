//go:build linux

package fileops

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// SEC: a destination folder swapped for a symlink while its contents are being
// copied (shared destination writable by others) must not redirect the rest
// of the copy, nor the final chmod, to the link's target.
func TestSecCopyDirSwappedForSymlinkMidway(t *testing.T) {
	d := t.TempDir()
	src := filepath.Join(d, "src", "kit")
	if err := os.MkdirAll(src, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(src, 0o777); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"a", "b", "c"} {
		if err := os.WriteFile(filepath.Join(src, n), []byte(n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	shared := filepath.Join(d, "shared")
	victim := filepath.Join(d, "victim")
	for _, p := range []string{shared, victim} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(shared, "kit")

	swapped := false
	c := &copier{ctx: context.Background(), prog: func(_, _ int64, _ string) {
		if swapped {
			return
		}
		swapped = true
		if err := os.Rename(dst, dst+".moved"); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(victim, dst); err != nil {
			t.Error(err)
		}
	}}
	_ = c.copyAny(src, dst)
	if !swapped {
		t.Fatal("swap did not happen")
	}
	if es, _ := os.ReadDir(victim); len(es) != 0 {
		t.Errorf("copy followed the swapped link: %v", es)
	}
	if fi, _ := os.Stat(victim); fi.Mode().Perm() != 0o700 {
		t.Errorf("chmod followed the swapped link: %o", fi.Mode().Perm())
	}
	if es, _ := os.ReadDir(dst + ".moved"); len(es) != 3 {
		t.Errorf("copy should continue in the original folder, got %d items", len(es))
	}
}
