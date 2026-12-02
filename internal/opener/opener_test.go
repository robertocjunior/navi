package opener

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/robertocjunior/navi/internal/config"
)

func TestEncodePS(t *testing.T) {
	in := "Start-Process 'ação ü'"
	b, err := base64.StdEncoding.DecodeString(encodePS(in))
	if err != nil {
		t.Fatal(err)
	}
	u := make([]uint16, len(b)/2)
	for i := range u {
		u[i] = uint16(b[2*i]) | uint16(b[2*i+1])<<8
	}
	if got := string(utf16.Decode(u)); got != in {
		t.Errorf("roundtrip: %q", got)
	}
}

func TestDangerous(t *testing.T) {
	for _, n := range []string{"a.exe", "B.BAT", "x.ps1", "shortcut.lnk", "setup.msi", "s.vbs", "c.cmd",
		"tool.py", "w.PYW", "pkg.msix", "disk.iso", "d.vhdx", "x.theme", "s.rdp", "addin.xll",
		"a.exe.", "a.exe . .", "b.py "} {
		if !IsDangerousOnWindows(n) {
			t.Errorf("%s should be dangerous", n)
		}
	}
	for _, n := range []string{"a.pdf", "b.txt", "c.xlsx", "d.png", "no-extension", "e.exe.txt", "f.md.", "g.go"} {
		if IsDangerousOnWindows(n) {
			t.Errorf("%s should not be dangerous", n)
		}
	}
	if err := OpenOnWindows(context.Background(), "/tmp/x.exe"); !errors.Is(err, ErrDangerous) {
		t.Errorf("OpenOnWindows(.exe) = %v", err)
	}
}

func fakeBin(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestEditorPreference(t *testing.T) {
	d := t.TempDir()
	t.Setenv("PATH", d)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	if _, err := EditorCommand("/x"); !errors.Is(err, ErrNoEditor) {
		t.Errorf("no editors should fail: %v", err)
	}
	vi := fakeBin(t, d, "vi")
	if c, _ := EditorCommand("/x"); c == nil || c.Path != vi {
		t.Errorf("fallback vi: %+v", c)
	}
	micro := fakeBin(t, d, "micro")
	t.Setenv("EDITOR", "micro -flag")
	if c, _ := EditorCommand("/x"); c == nil || c.Path != micro || strings.Join(c.Args[1:], " ") != "-flag /x" {
		t.Errorf("$EDITOR: %+v", c)
	}
	nano := fakeBin(t, d, "nano")
	if c, _ := EditorCommand("/x"); c == nil || c.Path != nano || c.Args[1] != "/x" {
		t.Errorf("nano preferred: %+v", c)
	}
}

// Real Windows integration, without opening any window: checks that the path
// converted by wslpath reaches PowerShell intact (quotes, spaces, accents).
func TestWSLPathIntegration(t *testing.T) {
	if !IsWSL() {
		t.Skip("not running on WSL")
	}
	if _, err := powershell(); err != nil {
		t.Skip(err)
	}
	d := t.TempDir()
	p := filepath.Join(d, "name with 'quotes' and ação $x.txt")
	if err := os.WriteFile(p, []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("/usr/bin/wslpath", "-w", p).Output()
	if err != nil {
		t.Skip("wslpath:", err)
	}
	win := strings.TrimRight(string(out), "\r\n")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := runPS(ctx, "if (Test-Path -LiteralPath $env:NAVI_TXT) { exit 0 } else { exit 4 }", win); err != nil {
		t.Fatalf("PowerShell did not find the file via %q: %v", win, err)
	}
	if err := runPS(ctx, "exit 3", ""); err == nil {
		t.Error("exit code != 0 should become an error")
	}
}

// The "editor" setting comes first; a missing program falls back to the usual
// order. Arguments are split into fields and never go through a shell.
func TestEditorSetting(t *testing.T) {
	t.Cleanup(func() { config.Set(config.Defaults()) })
	d := t.TempDir()
	t.Setenv("PATH", d)
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "")
	nano := fakeBin(t, d, "nano")
	hx := fakeBin(t, d, "hx")

	c := config.Defaults()
	c.Editor = "hx --vsplit"
	config.Set(c)
	if cmd, err := EditorCommand("/x"); err != nil || cmd.Path != hx || strings.Join(cmd.Args[1:], " ") != "--vsplit /x" {
		t.Errorf("editor setting: %+v %v", cmd, err)
	}

	// shell metacharacters are just arguments: no shell is involved
	c.Editor = "hx; rm -rf /"
	config.Set(c)
	if cmd, _ := EditorCommand("/x"); cmd == nil || cmd.Path != nano {
		t.Errorf("\"hx;\" is not a program, should fall back to nano: %+v", cmd)
	}

	c.Editor = "not-installed"
	config.Set(c)
	if cmd, _ := EditorCommand("/x"); cmd == nil || cmd.Path != nano {
		t.Errorf("missing editor should fall back to nano: %+v", cmd)
	}

	// a relative path in the setting is never accepted
	c.Editor = "./hx"
	config.Set(c)
	if cmd, _ := EditorCommand("/x"); cmd == nil || cmd.Path != nano {
		t.Errorf("relative editor path accepted: %+v", cmd)
	}
}
