package explorer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

func TestOpenWSLSymlinkToDangerousTargetFallsBackToEditor(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	d := mkTree(t)

	target := filepath.Join(d, "payload.bat")
	if err := os.WriteFile(target, []byte("@echo off\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(d, "README.txt")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}

	m := sized(New(d), 100, 30)
	m, cmd := enterOn(t, m, "README.txt")
	if cmd == nil {
		t.Fatal("expected editor fallback command")
	}
	if f.winPath != "" {
		t.Errorf("symlink to dangerous target must not be sent to Windows, got %q", f.winPath)
	}
	if f.edPath != link {
		t.Errorf("expected editor fallback for %q, got %q", link, f.edPath)
	}
	if want := i18n.T("status.unsafe_windows_exe"); m.msg != want || m.msgErr {
		t.Errorf("msg = %q (err=%v), want %q (err=false)", m.msg, m.msgErr, want)
	}
}

func TestHandleOpenResultErrDangerousFallsBackGracefully(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	d := mkTree(t)
	p := filepath.Join(d, "file.txt")

	m := sized(New(d), 100, 30)
	m, cmd := m.Update(winOpenedMsg{path: p, err: opener.ErrDangerous})
	if cmd == nil || f.edPath != p {
		t.Fatalf("expected editor fallback for %q, cmd=%v ed=%q", p, cmd != nil, f.edPath)
	}
	if want := i18n.T("status.unsafe_windows_exe"); m.msg != want || m.msgErr {
		t.Errorf("msg = %q (err=%v), want %q (err=false)", m.msg, m.msgErr, want)
	}
}
