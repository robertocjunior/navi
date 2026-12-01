package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func menuDelete(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.cursor = IndexOf(m.entries, name)
	m = rclickItem(m, name)
	m, _ = choose(t, m, "Delete permanently")
	if m.confirm == nil {
		t.Fatal("confirmation did not show")
	}
	return m
}

func answerKey(m Model, k string) Model {
	var cmd tea.Cmd
	switch k {
	case "enter":
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	case "esc":
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	case "left":
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	default:
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)})
	}
	return drain(m, cmd)
}

func TestDeleteFileDefaultsToNo(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = menuDelete(t, m, "file.txt")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "permanently delete this") || !strings.Contains(v, "file?") {
		t.Errorf("message: %s", v)
	}
	if m.confirm.yes {
		t.Fatal("default focus should be No")
	}
	m = answerKey(m, "enter") // Enter with the default = No
	if !exists(filepath.Join(d, "file.txt")) || m.confirm != nil {
		t.Fatal("Enter on the default deleted")
	}
	m = menuDelete(t, m, "file.txt")
	m = answerKey(m, "esc")
	if !exists(filepath.Join(d, "file.txt")) {
		t.Fatal("Esc deleted")
	}
	m = menuDelete(t, m, "file.txt")
	m = answerKey(m, "left") // focus on Yes
	m = answerKey(m, "enter")
	if exists(filepath.Join(d, "file.txt")) || IndexOf(m.entries, "file.txt") >= 0 {
		t.Fatal("Yes did not delete")
	}
	if !strings.Contains(m.msg, "1 item deleted") {
		t.Errorf("msg: %q", m.msg)
	}
}

func TestDeleteFolderWithContentsByMouse(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = menuDelete(t, m, "alpha")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "folder?") || !strings.Contains(v, "contents") {
		t.Errorf("folder message: %s", v)
	}
	render(m)
	var cmd tea.Cmd
	m, cmd = m.Update(clickMsg(t, m.confirmYesID()))
	m = drain(m, cmd)
	if exists(filepath.Join(d, "alpha")) {
		t.Fatal("folder not deleted")
	}
	if treeIndex(m, filepath.Join(d, "alpha")) != -1 {
		t.Error("tree still shows the deleted folder")
	}
}

// shiftDel: Shift+Delete as bubbletea v1.3.10 delivers it ("\x1b[3;2~").
var shiftDel = tea.KeyMsg{Type: tea.KeyInsert, Alt: true}

func TestDeleteSeveralWithShiftDelete(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "beta")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	m, _ = m.Update(shiftDel)
	if m.confirm == nil || !strings.Contains(strings.Join(m.confirm.body, " "), "these 2 items?") {
		t.Fatal("Shift+Delete with 2 marked")
	}
	m = answerKey(m, "s")
	if exists(filepath.Join(d, "beta")) || exists(filepath.Join(d, "file.txt")) || !exists(filepath.Join(d, "alpha")) {
		t.Error("deleted the wrong items")
	}
}

func TestDeleteLinkKeepsTarget(t *testing.T) {
	d := mkTree(t)
	if err := os.Symlink(filepath.Join(d, "alpha"), filepath.Join(d, "shortcut")); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 40)
	m = menuDelete(t, m, "shortcut")
	m = answerKey(m, "s")
	if exists(filepath.Join(d, "shortcut")) || !exists(filepath.Join(d, "alpha", "sub1")) {
		t.Error("deleting the link affected the target")
	}
}

func TestDeleteClearsClipboard(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlC)
	m = menuDelete(t, m, "file.txt")
	m = answerKey(m, "s")
	if m.clip != nil {
		t.Error("clipboard points to a deleted item")
	}
}

func TestDeleteIgnoresTreeAndDotDot(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = 0 // ".."
	for _, k := range []tea.KeyMsg{{Type: tea.KeyDelete}, shiftDel} {
		m, _ = m.Update(k)
		if m.confirm != nil || !exists(d) || !exists(filepath.Join(d, "file.txt")) {
			t.Errorf("%s acted on '..'", k)
		}
	}
	m = key(m, "tab")
	for _, k := range []tea.KeyMsg{{Type: tea.KeyDelete}, shiftDel} {
		m, _ = m.Update(k)
		if m.confirm != nil || !exists(filepath.Join(d, "alpha")) || !exists(filepath.Join(d, "beta")) {
			t.Errorf("%s acted on the tree", k)
		}
	}
}
