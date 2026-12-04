package opener

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenOnWindowsRejectsSymlinkToDangerousTarget(t *testing.T) {
	dir := t.TempDir()
	for _, targetName := range []string{"payload.bat", "payload.exe"} {
		target := filepath.Join(dir, targetName)
		if err := os.WriteFile(target, []byte("echo pwned\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(dir, "README-"+targetName+".txt")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		err := OpenOnWindows(context.Background(), link)
		if !errors.Is(err, ErrDangerous) {
			t.Errorf("OpenOnWindows(%q -> %q) = %v, want ErrDangerous", link, targetName, err)
		}
	}
}

func TestOpenOnWindowsRejectsNonRegularTarget(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "folder.txt")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	err := OpenOnWindows(context.Background(), sub)
	if !errors.Is(err, ErrBadPath) {
		t.Errorf("OpenOnWindows(dir) = %v, want ErrBadPath", err)
	}
}

func TestIsDangerousOnWindowsADSAndExpandedExtensions(t *testing.T) {
	dangerous := []string{
		"foo.exe::$DATA",
		"bar.bat:Zone.Identifier",
		"foo.exe . :$DATA",
		`C:\Users\me\payload.exe::$DATA`,
		`\\wsl.localhost\Ubuntu\tmp\payload.bat`,
		"report.docm", "sheet.xlsm", "deck.pptm",
		"tpl.dotm", "tpl.xltm", "tpl.potm",
		"scriptlet.wsc", "script.ps2", "cfg.ps2xml",
		"lib.dll", "ctrl.ocx",
	}
	for _, name := range dangerous {
		if !IsDangerousOnWindows(name) {
			t.Errorf("IsDangerousOnWindows(%q) = false, want true", name)
		}
	}

	safe := []string{
		"/tmp/a:b/safe.txt",
		`C:\Users\me\readme.txt`,
		"doc.docx", "sheet.xlsx", "deck.pptx",
	}
	for _, name := range safe {
		if IsDangerousOnWindows(name) {
			t.Errorf("IsDangerousOnWindows(%q) = true, want false", name)
		}
	}
}
