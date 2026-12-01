//go:build unix

package explorer

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// FIFOs and looping links neither block reading nor become folders in the tree.
func TestSpecialFilesDoNotBlock(t *testing.T) {
	d := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(d, "fifo"), 0o644); err != nil {
		t.Skip("mkfifo unavailable:", err)
	}
	_ = os.Symlink("loop", filepath.Join(d, "loop"))
	_ = os.Symlink(".", filepath.Join(d, "self"))

	done := make(chan Model, 1)
	go func() {
		m := New(d)
		m.tree.Expand(m.tree.Reveal(d))
		done <- sized(m, 100, 30)
	}()
	var m Model
	select {
	case m = <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on FIFO")
	}
	got := map[string]Entry{}
	for _, e := range m.entries {
		got[e.Name] = e
	}
	if e := got["loop"]; !e.Broken || e.IsDir {
		t.Errorf("looping link: %+v", e)
	}
	if e := got["fifo"]; e.IsDir {
		t.Errorf("fifo as folder: %+v", e)
	}
	if e := got["self"]; !e.IsDir {
		t.Errorf("link to '.': %+v", e)
	}
	if treeIndex(m, filepath.Join(d, "fifo")) != -1 || treeIndex(m, filepath.Join(d, "loop")) != -1 {
		t.Error("fifo/loop in the tree")
	}
}
