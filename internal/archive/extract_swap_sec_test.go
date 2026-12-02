//go:build linux

package archive

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// SEC: with newFolder, the folder created for the extraction may be swapped
// for a symlink by another user of a shared destination; the extraction must
// keep writing into the folder it created, never into the link's target.
func TestSecExtractNewFolderSwappedForSymlink(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "kit.zip")
	writeZip(t, a, []zent{{name: "a.txt", body: "a"}, {name: "b.txt", body: "b"}, {name: "c.txt", body: "c"}})
	shared := filepath.Join(d, "shared")
	victim := filepath.Join(d, "victim")
	for _, p := range []string{shared, victim} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	folder := filepath.Join(shared, "kit")

	swap := func() {
		if err := os.Rename(folder, folder+".moved"); err != nil {
			t.Error(err)
		}
		if err := os.Symlink(victim, folder); err != nil {
			t.Error(err)
		}
	}
	check := func(t *testing.T) {
		t.Helper()
		if es, _ := os.ReadDir(victim); len(es) != 0 {
			t.Errorf("extraction followed the swapped link: %v", es)
		}
	}

	// swap between Mkdir and opening the folder: refused, nothing escapes
	testHookNewFolder = func(string) { swap() }
	t.Cleanup(func() { testHookNewFolder = nil })
	_, _ = Extract(context.Background(), a, shared, true, DefaultLimits, nil)
	testHookNewFolder = nil
	check(t)

	// swap during the extraction: it continues in the folder it created
	_ = os.Remove(folder)
	_ = os.RemoveAll(folder + ".moved")
	swapped := false
	prog := func(_, _ int64, _ string) {
		if !swapped {
			swapped = true
			swap()
		}
	}
	if _, err := Extract(context.Background(), a, shared, true, DefaultLimits, prog); err != nil {
		t.Fatal(err)
	}
	if !swapped {
		t.Fatal("swap did not happen")
	}
	check(t)
	if es, _ := os.ReadDir(folder + ".moved"); len(es) != 3 {
		t.Errorf("extraction should continue in the created folder, got %d items", len(es))
	}
}
