//go:build linux

package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/ui"
)

// SEC: chmod from the grid never follows a symbolic link.
func TestSecChmodDoesNotFollowLink(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "target")
	os.WriteFile(target, []byte("x"), 0o600)
	l := filepath.Join(d, "link")
	os.Symlink(target, l)
	if err := chmodNoFollow(l, 0o777); err == nil {
		t.Error("chmod on a link accepted")
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o600 {
		t.Errorf("link target changed: %v", fi.Mode())
	}
	f := filepath.Join(d, "f")
	os.WriteFile(f, nil, 0o000) // unreadable: the owner can still change it
	if err := chmodNoFollow(f, 0o640|os.ModeSetgid); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Lstat(f); fi.Mode().Perm() != 0o640 || fi.Mode()&os.ModeSetgid == 0 {
		t.Errorf("mode %v", fi.Mode())
	}
}

// SEC: item swapped for a link between opening the window and Apply: refused.
func TestSecPermItemSwappedForLink(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "secret")
	os.WriteFile(target, []byte("x"), 0o600)
	f := filepath.Join(d, "f")
	os.WriteFile(f, nil, 0o644)
	fi, _ := os.Lstat(f)
	pe := newPermEdit(f, fi.Mode())
	pe.cur = 0o777
	os.Remove(f)
	os.Symlink(target, f)
	if pe.apply() || pe.err == "" {
		t.Error("applied to a swapped item")
	}
	if fi, _ := os.Stat(target); fi.Mode().Perm() != 0o600 {
		t.Errorf("target changed: %v", fi.Mode())
	}
	// swapped for another regular file: also refused
	os.WriteFile(f+".new", nil, 0o644) // created first: different inode
	os.Rename(f+".new", f)
	pe.err = ""
	if pe.apply() || pe.err == "" {
		t.Error("applied to another file")
	}
}

// SEC: the extension (which comes from the name) is sanitized in the Properties "Type".
func TestSecTypeSanitized(t *testing.T) {
	d := t.TempDir()
	n := "a.x\x1b]0;t\x07"
	p := filepath.Join(d, n)
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Skip(err)
	}
	fi, _ := os.Lstat(p)
	if s := typeName(n, fi); ui.Sanitize(s) != s {
		t.Errorf("type not sanitized: %q", s)
	}
}

// SEC: undo never touches an item swapped after the operation.
func TestSecUndoSwappedItem(t *testing.T) {
	d := t.TempDir()
	target := filepath.Join(d, "important")
	os.WriteFile(target, []byte("x"), 0o644)
	dst := filepath.Join(d, "copy.txt")
	os.WriteFile(dst, []byte("c"), 0o644)
	e := undoEntry{kind: undoCopy, verb: "Copy", pairs: []fileops.Change{{Dst: dst}}}.snapshot()
	os.Remove(dst)
	os.Symlink(target, dst)
	if err := e.check(); err == nil || !strings.Contains(err.Error(), "was replaced") {
		t.Errorf("check: %v", err)
	}
	if _, err := e.run(); err == nil {
		t.Error("run should refuse")
	}
	if fi, err := os.Lstat(dst); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the swapped link was touched")
	}
	// moving back: a swapped Dst is not moved to the source
	src := filepath.Join(d, "orig.txt")
	mv := filepath.Join(d, "moved.txt")
	os.WriteFile(mv, []byte("m"), 0o644)
	e = undoEntry{kind: undoMove, verb: "Move", pairs: []fileops.Change{{Src: src, Dst: mv}}}.snapshot()
	os.WriteFile(mv+".new", []byte("other"), 0o644) // created first: different inode
	os.Rename(mv+".new", mv)
	if e.check() == nil {
		t.Error("check accepted a swapped item")
	}
	if _, err := e.run(); err == nil {
		t.Error("run moved a swapped item")
	}
	if _, err := os.Lstat(src); err == nil {
		t.Error("swapped item was moved to the source")
	}
}
