package explorer

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"
)

func TestRenameMouseConfirmAndCancel(t *testing.T) {
	dir := t.TempDir()
	orig := filepath.Join(dir, "old.txt")
	if err := os.WriteFile(orig, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := New(dir)
	m.width, m.height = 100, 30
	m.cursor = IndexOf(m.entries, "old.txt")

	// Open rename modal and click Cancel button via bubblezone coordinates.
	m = m.openRename(orig)
	render(m)
	zCancel := zone.Get(m.renameCancelID())
	if zCancel.IsZero() {
		t.Fatal("rename cancel button zone not registered")
	}
	m, _ = m.Update(tea.MouseMsg{X: zCancel.StartX, Y: zCancel.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.rename != nil {
		t.Fatal("clicking Cancel should close rename dialog")
	}
	if _, err := os.Stat(orig); err != nil {
		t.Fatalf("original file should remain after Cancel: %v", err)
	}

	// Open rename modal (cursor starts before ".txt"), type "_v2", and click OK.
	m = m.openRename(orig)
	for _, ch := range "_v2" {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
	}
	render(m)
	zOK := zone.Get(m.renameOKID())
	if zOK.IsZero() {
		t.Fatal("rename OK button zone not registered")
	}
	m, _ = m.Update(tea.MouseMsg{X: zOK.StartX, Y: zOK.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.rename != nil {
		t.Fatalf("clicking OK should close rename dialog, err=%q", m.rename.err)
	}
	if _, err := os.Stat(filepath.Join(dir, "old_v2.txt")); err != nil {
		t.Fatalf("expected old_v2.txt to exist after clicking OK: %v", err)
	}
	if _, err := os.Stat(orig); !os.IsNotExist(err) {
		t.Fatalf("expected old.txt to be gone after rename, err=%v", err)
	}
}

func TestAllInDirectChildrenOnly(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "tmp", "a")
	if !allIn([]string{filepath.Join(dir, "f1"), filepath.Join(dir, "f2")}, dir) {
		t.Error("expected true when all paths are directly inside dir")
	}
	if allIn([]string{filepath.Join(dir, "f1"), filepath.Join(dir, "sub", "f2")}, dir) {
		t.Error("expected false when a path is in a subdirectory")
	}
	if allIn([]string{filepath.Join(string(filepath.Separator), "tmp", "b", "f1")}, dir) {
		t.Error("expected false when a path is in another directory")
	}
}
