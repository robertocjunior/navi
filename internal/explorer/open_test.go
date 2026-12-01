package explorer

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
)

type fakeOpen struct {
	wsl     bool
	winErr  error
	winPath string
	edPath  string
}

func installFake(t *testing.T, f *fakeOpen) {
	t.Helper()
	ow, oo, oe := isWSL, openOnWindows, editorCommand
	t.Cleanup(func() { isWSL, openOnWindows, editorCommand = ow, oo, oe })
	isWSL = func() bool { return f.wsl }
	openOnWindows = func(_ context.Context, p string) error { f.winPath = p; return f.winErr }
	editorCommand = func(p string) (*exec.Cmd, error) { f.edPath = p; return exec.Command("true"), nil }
}

func enterOn(t *testing.T, m Model, name string) (Model, tea.Cmd) {
	t.Helper()
	m.cursor = IndexOf(m.entries, name)
	m.fix()
	return m.Update(tea.KeyMsg{Type: tea.KeyEnter})
}

func TestOpenLinuxUsesEditor(t *testing.T) {
	f := &fakeOpen{}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	m, cmd := enterOn(t, m, "file.txt")
	if cmd == nil || f.edPath != filepath.Join(d, "file.txt") || f.winPath != "" {
		t.Fatalf("cmd=%v editor=%q win=%q", cmd != nil, f.edPath, f.winPath)
	}
	// returning from the editor reloads keeping the selection
	m, _ = m.Update(editorDoneMsg{path: filepath.Join(d, "file.txt")})
	if m.entries[m.cursor].Name != "file.txt" {
		t.Error("selection lost after the editor")
	}
}

func TestOpenWSLSuccess(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	m, cmd := enterOn(t, m, "file.txt")
	if cmd == nil {
		t.Fatal("no command")
	}
	msg := cmd()
	if f.winPath != filepath.Join(d, "file.txt") {
		t.Fatalf("Windows got %q", f.winPath)
	}
	m, cmd = m.Update(msg)
	if cmd != nil || f.edPath != "" || m.msgErr {
		t.Errorf("should not open the editor: cmd=%v ed=%q msg=%q", cmd != nil, f.edPath, m.msg)
	}
}

func TestOpenWSLFailureFallsBackToEditor(t *testing.T) {
	f := &fakeOpen{wsl: true, winErr: errors.New("No application is associated")}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	_, cmd := enterOn(t, m, "file.txt")
	m, cmd = m.Update(cmd())
	if cmd == nil || f.edPath != filepath.Join(d, "file.txt") {
		t.Errorf("editor fallback did not happen: ed=%q", f.edPath)
	}
}

func TestOpenWSLExecutableNotSentToWindows(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	d := mkTree(t)
	if err := exec.Command("touch", filepath.Join(d, "setup.exe")).Run(); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 100, 30)
	_, cmd := enterOn(t, m, "setup.exe")
	if cmd == nil || f.winPath != "" || f.edPath == "" {
		t.Errorf("exe: win=%q ed=%q", f.winPath, f.edPath)
	}
}

func TestDoubleClickOpensFile(t *testing.T) {
	f := &fakeOpen{}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	render(m)
	idx := IndexOf(m.entries, "file.txt")
	m = click(t, m, m.rowID(idx))
	if f.edPath != "" {
		t.Fatal("single click opened the file")
	}
	now = now.Add(100 * time.Millisecond)
	_, cmd := m.Update(clickMsg(t, m.rowID(idx)))
	if cmd == nil || f.edPath != filepath.Join(d, "file.txt") {
		t.Errorf("double click did not open: ed=%q", f.edPath)
	}
}

func TestEnterOnFolderDoesNotOpen(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	m := sized(New(mkTree(t)), 100, 30)
	_, cmd := enterOn(t, m, "alpha")
	if cmd != nil || f.winPath != "" || f.edPath != "" {
		t.Error("a folder should not open in an external app")
	}
}

func TestOpenWSLWithWindowsDisabledUsesEditor(t *testing.T) {
	c := config.Defaults()
	c.OpenWithWindows = false
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	m, cmd := enterOn(t, m, "file.txt")
	if cmd == nil || f.winPath != "" || f.edPath != filepath.Join(d, "file.txt") {
		t.Errorf("open_with_windows=false: win=%q ed=%q", f.winPath, f.edPath)
	}
	if m.msg != "" {
		t.Errorf("no message expected, got %q", m.msg)
	}
}

func TestDoubleClickWindowSetting(t *testing.T) {
	c := config.Defaults()
	c.DoubleClickMs = 200
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	f := &fakeOpen{}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	render(m)
	idx := IndexOf(m.entries, "file.txt")
	m = click(t, m, m.rowID(idx))
	now = now.Add(300 * time.Millisecond) // within the default 500 ms, outside 200 ms
	_, cmd := m.Update(clickMsg(t, m.rowID(idx)))
	if f.edPath != "" {
		t.Errorf("second click after 300 ms opened with a 200 ms window (cmd=%v)", cmd != nil)
	}
}
