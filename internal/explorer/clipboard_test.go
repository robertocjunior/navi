package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func ctrl(m Model, t tea.KeyType) (Model, tea.Cmd) { return m.Update(tea.KeyMsg{Type: t}) }

// runOp runs the paste command until it ends, feeding the model.
func runOp(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for cmd != nil {
		if time.Now().After(deadline) {
			t.Fatal("paste did not finish")
		}
		msg := cmd()
		if msg == nil {
			break
		}
		m, cmd = m.Update(msg)
	}
	return m
}

func TestCopyPasteWithKeyboard(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlC)
	if m.clip == nil || len(m.clip.paths) != 1 {
		t.Fatal("Ctrl+C did not copy")
	}
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := ctrl(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "file.txt") < 0 {
		t.Fatalf("not pasted: %v", m.msg)
	}
	if _, err := os.Stat(filepath.Join(d, "file.txt")); err != nil {
		t.Error("copy removed the source")
	}
	if m.clip == nil {
		t.Error("copy must keep the clipboard to paste again")
	}
	// paste again: conflict; the default (Enter) is "Keep both", which does not overwrite
	m, cmd = ctrl(m, tea.KeyCtrlV)
	if _, ok := m.modal.(conflictModal); !ok || cmd != nil {
		t.Fatal("conflict did not open the dialog")
	}
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "file - Copy.txt") < 0 {
		t.Errorf("second paste: %v", m.msg)
	}
}

func TestCutPasteWithSelection(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	// mark alpha and file.txt with Space
	m.cursor = IndexOf(m.entries, "alpha")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	if len(m.marked) != 2 {
		t.Fatalf("marked: %v", m.marked)
	}
	if !strings.Contains(ansi.Strip(m.View()), "2 items selected") {
		t.Error("footer does not show the selection")
	}
	m, _ = ctrl(m, tea.KeyCtrlX)
	if len(m.marked) != 0 || m.clip == nil || len(m.clip.paths) != 2 {
		t.Fatal("Ctrl+X did not cut the selection")
	}
	if !m.isCut("alpha") {
		t.Error("cut item not flagged")
	}
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := ctrl(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "alpha") < 0 || IndexOf(m.entries, "file.txt") < 0 {
		t.Fatalf("not moved: %v", m.msg)
	}
	for _, n := range []string{"alpha", "file.txt"} {
		if _, err := os.Stat(filepath.Join(d, n)); !os.IsNotExist(err) {
			t.Errorf("%s is still at the source", n)
		}
	}
	if m.clip != nil {
		t.Error("cut+paste must empty the clipboard")
	}
	// the tree follows: alpha left d and shows up in beta
	if treeIndex(m, filepath.Join(d, "alpha")) != -1 {
		t.Error("tree out of date")
	}
}

func TestTerminalPasteBecomesPaste(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	// with nothing copied, pasted text is ignored (and a pasted "q" does not quit)
	m2, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q"), Paste: true})
	if cmd != nil || m2.op != nil {
		t.Fatal("a paste without clipboard should be ignored")
	}
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("navi: 1 item copied"), Paste: true})
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "file.txt") < 0 {
		t.Error("Windows Terminal Ctrl+V did not paste")
	}
}

func TestSelectionShiftCtrlAEsc(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if len(m.marked) != 3 || !m.marked["alpha"] || !m.marked["file.txt"] {
		t.Errorf("shift: %v", m.marked)
	}
	m, _ = ctrl(m, tea.KeyCtrlA)
	if len(m.marked) != 3 || m.marked[".."] {
		t.Errorf("ctrl+a: %v", m.marked)
	}
	m, _ = ctrl(m, tea.KeyEsc)
	if len(m.marked) != 0 {
		t.Error("Esc did not clear")
	}
}

func TestCtrlClickMarks(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	for _, n := range []string{"alpha", "file.txt"} {
		msg := clickMsg(t, m.rowID(IndexOf(m.entries, n)))
		msg.Ctrl = true
		m, _ = m.Update(msg)
	}
	if len(m.marked) != 2 || m.dir != d {
		t.Errorf("ctrl+click: %v dir=%s", m.marked, m.dir)
	}
}

func TestCtrlCDoesNotQuitAndCtrlQQuits(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m.cursor = 0 // ".."
	_, cmd := ctrl(m, tea.KeyCtrlC)
	if cmd != nil {
		if _, quit := cmd().(tea.QuitMsg); quit {
			t.Error("Ctrl+C quit the app")
		}
	}
	_, cmd = ctrl(m, tea.KeyCtrlQ)
	if cmd == nil {
		t.Fatal("Ctrl+Q without command")
	}
	if _, quit := cmd().(tea.QuitMsg); !quit {
		t.Error("Ctrl+Q did not quit")
	}
}

func TestMarkedRowHighlight(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	lw := m.listWidth()

	alphaIdx := IndexOf(m.entries, "alpha")
	betaIdx := IndexOf(m.entries, "beta")
	// Render alpha as an unmarked, non-cursor row first so it can be compared
	// with the same row once it is marked.
	m.cursor = betaIdx
	unmarkedCell := m.listCell(alphaIdx, lw)
	m.cursor = alphaIdx

	// Shift+Down marks alpha and beta, leaving cursor on beta and alpha as non-cursor marked row.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if m.cursor != betaIdx || !m.marked["alpha"] || !m.marked["beta"] {
		t.Fatalf("unexpected selection state: cursor=%d marked=%v", m.cursor, m.marked)
	}
	markedCell := m.listCell(alphaIdx, lw)
	if markedCell == unmarkedCell {
		t.Error("marked non-cursor row rendered identically to the same row unmarked")
	}
	markedPlain, unmarkedPlain := ansi.Strip(markedCell), ansi.Strip(unmarkedCell)
	if !strings.HasPrefix(markedPlain, "✓") {
		t.Errorf("marked row missing checkmark prefix: %q", markedPlain)
	}
	if !strings.HasPrefix(unmarkedPlain, " ") || strings.TrimPrefix(markedPlain, "✓") != strings.TrimPrefix(unmarkedPlain, " ") {
		t.Errorf("marking changed the row content:\nunmarked %q\nmarked   %q", unmarkedPlain, markedPlain)
	}
	if got := ansi.StringWidth(markedCell); got != lw {
		t.Errorf("marked row width = %d, want %d", got, lw)
	}
	if got := m.markedStyle(paneList).GetBackground(); got != markedRow.GetBackground() {
		t.Errorf("focused markedStyle background = %v, want %v", got, markedRow.GetBackground())
	}
	m.focus = paneTree
	if got := m.markedStyle(paneList).GetBackground(); got != dimMarked.GetBackground() {
		t.Errorf("unfocused markedStyle background = %v, want %v", got, dimMarked.GetBackground())
	}
}
