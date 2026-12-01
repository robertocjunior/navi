package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

func openNew(t *testing.T, m Model) Model {
	t.Helper()
	m = rclick(m, m.sideWidth()+20, listTop+15)
	m, _ = choose(t, m, "New file")
	if m.newFile == nil {
		t.Fatal("dialog did not open")
	}
	return m
}

func enter(m Model) Model {
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return m
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func TestNewFileDefaultAndTypingReplacesName(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = openNew(t, m)
	if got := m.newFile.input.String(); got != "New Text Document.txt" {
		t.Fatalf("suggestion: %q", got)
	}
	// the name (without .txt) comes selected: typing replaces it
	m = typeText(m, "notes")
	if got := m.newFile.input.String(); got != "notes.txt" {
		t.Fatalf("after typing: %q", got)
	}
	m = enter(m)
	if m.newFile != nil || !exists(filepath.Join(d, "notes.txt")) {
		t.Fatalf("not created: %+v", m.newFile)
	}
	if m.entries[m.cursor].Name != "notes.txt" {
		t.Error("cursor is not on the new file")
	}
	if fi, _ := os.Stat(filepath.Join(d, "notes.txt")); fi.Size() != 0 {
		t.Error("the file should be created empty")
	}
}

func TestNewFileNumberedDefaultName(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = enter(openNew(t, m)) // creates "New Text Document.txt"
	m = openNew(t, m)
	if got := m.newFile.input.String(); got != "New Text Document (2).txt" {
		t.Errorf("second suggestion: %q", got)
	}
}

func TestNewFileOtherExtensionYes(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "data.csv")
	m = enter(m)
	if m.newFile == nil || !m.newFile.ask {
		t.Fatal("extension warning did not show")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "unusable") || !strings.Contains(v, "Yes") || !strings.Contains(v, "No") {
		t.Errorf("warning: %s", v)
	}
	if exists(filepath.Join(d, "data.csv")) || exists(filepath.Join(d, "data.txt")) {
		t.Fatal("created before the answer")
	}
	render(m)
	m = click(t, m, m.askYesID())
	if !exists(filepath.Join(d, "data.csv")) || m.newFile != nil {
		t.Error("Yes did not create with the chosen extension")
	}
}

func TestNewFileOtherExtensionNo(t *testing.T) {
	for _, tc := range []struct{ typed, want string }{
		{"data.csv", "data.txt"},
		{"readme", "readme.txt"},
		{".config", ".config.txt"},
		{"report.TXT.bak", "report.TXT.txt"},
	} {
		d := mkTree(t)
		m := sized(New(d), 120, 40)
		m = openNew(t, m)
		m = clearInput(m)
		m = typeText(m, tc.typed)
		m = enter(m)
		if m.newFile == nil || !m.newFile.ask {
			t.Fatalf("%s: warning did not show", tc.typed)
		}
		m = enter(m) // "No" is the default
		if !exists(filepath.Join(d, tc.want)) || exists(filepath.Join(d, tc.typed)) {
			t.Errorf("%s: expected to create %s", tc.typed, tc.want)
		}
	}
}

func TestNewFileWarningKeys(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "a.md")
	m = enter(m)
	m = key(m, "left") // focus on "Yes"
	m = enter(m)
	if !exists(filepath.Join(d, "a.md")) {
		t.Error("← + Enter should choose Yes")
	}
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "b.md")
	m = enter(m)
	m = key(m, "esc") // Esc = No
	if !exists(filepath.Join(d, "b.txt")) {
		t.Error("Esc should choose No")
	}
}

func TestNewFileUppercaseTxtDoesNotAsk(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "README.TXT")
	m = enter(m)
	if m.newFile != nil || !exists(filepath.Join(d, "README.TXT")) {
		t.Error(".TXT should not trigger the warning")
	}
}

func TestNewFileNeverOverwrites(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "file.txt")
	m = enter(m)
	if m.newFile == nil || !strings.Contains(m.newFile.err, "already exists") {
		t.Fatalf("expected an existing-name error: %+v", m.newFile)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "file.txt")); string(b) != "12345" {
		t.Error("existing file was changed")
	}
	// a "No" that lands on an existing name doesn't overwrite either
	m = clearInput(m)
	m = typeText(m, "file.csv")
	m = enter(m)
	m = enter(m) // No → file.txt (exists)
	if m.newFile == nil || !strings.Contains(m.newFile.err, "already exists") {
		t.Errorf("No→existing: %+v", m.newFile)
	}
	if b, _ := os.ReadFile(filepath.Join(d, "file.txt")); string(b) != "12345" {
		t.Error("existing file was changed")
	}
}

func TestNewFileCancelAndValidate(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = openNew(t, m)
	m = clearInput(m)
	m = typeText(m, "a/b.txt")
	m = enter(m)
	if m.newFile == nil || m.newFile.err == "" {
		t.Error("a name with / should be rejected")
	}
	render(m)
	m = click(t, m, m.newCancelID())
	if m.newFile != nil {
		t.Error("Cancel did not close")
	}
	if exists(filepath.Join(d, "New Text Document.txt")) {
		t.Error("cancel created a file")
	}
}

func TestTextInputSelection(t *testing.T) {
	in := newInput("abc.txt", 3)
	in.selA, in.selB = 0, 3
	in.key(tea.KeyMsg{Type: tea.KeyBackspace})
	if in.String() != ".txt" || in.pos != 0 {
		t.Errorf("backspace with selection: %q pos=%d", in.String(), in.pos)
	}
	in = newInput("abc.txt", 3)
	in.selA, in.selB = 0, 3
	in.key(tea.KeyMsg{Type: tea.KeyRight})
	in.insert("d")
	if in.String() != "abcd.txt" {
		t.Errorf("→ clears the selection: %q", in.String())
	}
}
