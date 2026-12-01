//go:build linux

package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// SEC: the RenameNoReplace fallback (drvfs) uses link()+unlink(), which never
// overwrites a destination that appears midway.
func TestSecLinkNoReplace(t *testing.T) {
	d := t.TempDir()
	a, b, c := filepath.Join(d, "a"), filepath.Join(d, "b"), filepath.Join(d, "c")
	os.WriteFile(a, []byte("A"), 0o644)
	os.WriteFile(b, []byte("B"), 0o644)
	done, err := linkNoReplace(a, b)
	if !done || !errors.Is(err, os.ErrExist) {
		t.Fatalf("existing destination: done=%v err=%v", done, err)
	}
	if x, _ := os.ReadFile(b); string(x) != "B" {
		t.Error("destination overwritten")
	}
	done, err = linkNoReplace(a, c)
	if !done || err != nil {
		t.Fatalf("move: done=%v err=%v", done, err)
	}
	if _, err := os.Lstat(a); err == nil {
		t.Error("source left behind")
	}
	if x, _ := os.ReadFile(c); string(x) != "A" {
		t.Error("content")
	}
	// symbolic link: moves the link itself
	os.Symlink(b, a)
	if done, err := linkNoReplace(a, filepath.Join(d, "l")); !done || err != nil {
		t.Fatalf("symlink: %v %v", done, err)
	}
	if fi, err := os.Lstat(filepath.Join(d, "l")); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link was not moved as a link")
	}
	// folder: does not use link (falls back to the checked rename)
	os.Mkdir(filepath.Join(d, "p"), 0o755)
	if done, _ := linkNoReplace(filepath.Join(d, "p"), filepath.Join(d, "q")); done {
		t.Error("a folder should not use link")
	}
}

// SEC: copyFile does not follow a link that took the place of the listed file.
func TestSecCopyDoesNotFollowSwappedItem(t *testing.T) {
	d := t.TempDir()
	secret := filepath.Join(d, "secret")
	os.WriteFile(secret, []byte("SECRET"), 0o600)
	normal := filepath.Join(d, "normal")
	os.WriteFile(normal, []byte("ok"), 0o644)
	fi, _ := os.Lstat(normal)
	swapped := filepath.Join(d, "swapped")
	os.Symlink(secret, swapped)
	c := &copier{ctx: context.Background()}
	dst := filepath.Join(d, "copy")
	if err := c.copyFile(swapped, dst, fi); err == nil {
		t.Error("followed the swapped link")
	}
	if err := c.copyFile(secret, dst, fi); err == nil {
		t.Error("copied a file other than the listed one")
	}
	if _, err := os.Lstat(dst); err == nil {
		t.Error("destination created")
	}
}
