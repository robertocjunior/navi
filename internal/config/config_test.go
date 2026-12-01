package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadSaveRoundTrip(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "config.json")
	c, err := Load(p)
	if err != nil || c != Defaults() {
		t.Fatalf("missing file should give defaults: %+v %v", c, err)
	}
	c.Language, c.ShowHidden, c.SortBy = "pt-BR", true, "size"
	if err := Save(p, c); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	got, err := Load(p)
	if err != nil || got != c {
		t.Errorf("round trip: %+v %v", got, err)
	}
}

func TestNormalizeAndPartialFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(p, []byte(`{"show_hidden": true, "sort_by": "bogus", "accent_color": "red", "double_click_ms": 5}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	d := Defaults()
	if !c.ShowHidden || c.SortBy != d.SortBy || c.AccentColor != d.AccentColor || c.DoubleClickMs != d.DoubleClickMs || !c.TypeAhead {
		t.Errorf("normalize/partial: %+v", c)
	}
	if err := os.WriteFile(p, []byte(`{bad`), 0o600); err != nil {
		t.Fatal(err)
	}
	if c, err := Load(p); err == nil || c != Defaults() {
		t.Error("invalid JSON should return an error and the defaults")
	}
}

func TestValidColor(t *testing.T) {
	for s, want := range map[string]bool{"#3582BD": true, "#abcdef": true, "3582BD": false, "#3582B": false, "#GGGGGG": false, "": false} {
		if got := ValidColor(s); got != want {
			t.Errorf("ValidColor(%q) = %v", s, got)
		}
	}
}

func TestLastDirRoundTrip(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	p := LastDirPath()
	if p != filepath.Join(state, "navi", "last_dir") {
		t.Fatalf("LastDirPath = %q", p)
	}
	if got := ReadLastDir(p); got != "" {
		t.Errorf("missing file: %q", got)
	}
	dir := t.TempDir()
	if err := WriteLastDir(p, dir); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode %v", fi.Mode().Perm())
	}
	if fi, _ := os.Stat(filepath.Dir(p)); fi.Mode().Perm() != 0o700 {
		t.Errorf("dir mode %v", fi.Mode().Perm())
	}
	if got := ReadLastDir(p); got != dir {
		t.Errorf("ReadLastDir = %q, want %q", got, dir)
	}
	if err := WriteLastDir(p, "relative/path"); err == nil {
		t.Error("relative folder should be rejected")
	}
	// a folder that no longer exists is ignored
	if err := WriteLastDir(p, filepath.Join(dir, "gone")); err != nil {
		t.Fatal(err)
	}
	if got := ReadLastDir(p); got != "" {
		t.Errorf("missing folder should be ignored, got %q", got)
	}
	// a regular file is ignored
	f := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(f, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteLastDir(p, f); err != nil {
		t.Fatal(err)
	}
	if got := ReadLastDir(p); got != "" {
		t.Errorf("file should be ignored, got %q", got)
	}
}

func TestCopyPathFormatConfig(t *testing.T) {
	if got := Defaults().CopyPathFormat; got != "linux" {
		t.Fatalf("default CopyPathFormat = %q, want linux", got)
	}
	c := Defaults()
	c.CopyPathFormat = "windows"
	if got := c.Normalize().CopyPathFormat; got != "windows" {
		t.Errorf("windows CopyPathFormat = %q", got)
	}
	c.CopyPathFormat = "bogus"
	if got := c.Normalize().CopyPathFormat; got != "linux" {
		t.Errorf("invalid CopyPathFormat = %q, want linux", got)
	}
}
