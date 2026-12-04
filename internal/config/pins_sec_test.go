//go:build unix

package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestPinsAndConfigRejectSymlinkAndFIFO(t *testing.T) {
	dir := t.TempDir()
	realFile := filepath.Join(dir, "real.json")
	if err := os.WriteFile(realFile, []byte(`{"pins":["/tmp"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sym := filepath.Join(dir, "sym.json")
	if err := os.Symlink(realFile, sym); err != nil {
		t.Fatal(err)
	}

	if _, err := LoadPins(sym); err == nil {
		t.Error("LoadPins should reject symlink")
	}
	if _, err := Load(sym); err == nil {
		t.Error("config.Load should reject symlink")
	}
	if got := ReadLastDir(sym); got != "" {
		t.Errorf("ReadLastDir should reject symlink, got %q", got)
	}

	// FIFO must return immediately with an error instead of blocking.
	fifo := filepath.Join(dir, "pipe.json")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo not supported: %v", err)
	}
	if _, err := LoadPins(fifo); err == nil {
		t.Error("LoadPins should reject FIFO")
	}
	if _, err := Load(fifo); err == nil {
		t.Error("config.Load should reject FIFO")
	}
	if got := ReadLastDir(fifo); got != "" {
		t.Errorf("ReadLastDir should reject FIFO, got %q", got)
	}
}

func TestConfigLoadSizeLimit(t *testing.T) {
	big := filepath.Join(t.TempDir(), "big.json")
	if err := os.WriteFile(big, []byte("{}"+strings.Repeat(" ", maxConfigFile+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(big); !errors.Is(err, errFileTooLarge) {
		t.Errorf("config.Load oversized file: got %v, want errFileTooLarge", err)
	}
}

func TestNormalizePinsCapsMaxPinsAndRejectsControlAndBidi(t *testing.T) {
	unsafe := []string{
		"/tmp/\x1b[31mred",
		"/tmp/\x9b31m",
		"/tmp/\u009b31m",
		"/tmp/bell\x07dir",
		"/tmp/del\x7fdir",
		"/tmp/bidi\u202edir",
		"/tmp/zw\u200bdir",
		"/tmp/mong\u180edir",
	}
	if got := NormalizePins(unsafe); len(got) != 0 {
		t.Fatalf("expected all unsafe paths rejected, got %v", got)
	}

	many := make([]string, MaxPins+50)
	for i := range many {
		many[i] = fmt.Sprintf("/tmp/pin-%03d", i)
	}
	got := NormalizePins(many)
	if len(got) != MaxPins {
		t.Fatalf("expected NormalizePins capped at %d, got %d", MaxPins, len(got))
	}
}

func TestWriteLastDirRejectsUnsafeAndRelativePaths(t *testing.T) {
	p := filepath.Join(t.TempDir(), "last_dir")
	bad := []string{
		"relative/dir",
		"",
		"/tmp/\x1b[31mred",
		"/tmp/bell\x07dir",
		"/tmp/newline\ndir",
		"/tmp/bidi\u202edir",
		"/tmp/zw\u200bdir",
	}
	for _, dir := range bad {
		if err := WriteLastDir(p, dir); !errors.Is(err, os.ErrInvalid) {
			t.Errorf("WriteLastDir(%q) = %v, want os.ErrInvalid", dir, err)
		}
	}
}

func TestWriteAtomicTightensExistingDirPerms(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "config.json")
	if err := Save(p, Defaults()); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		t.Errorf("config dir mode = %o, want 0700 (no group/other bits)", fi.Mode().Perm())
	}
}
