package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPinsLoadMissing(t *testing.T) {
	got, err := LoadPins(filepath.Join(t.TempDir(), "pins.json"))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty pins, got %v", got)
	}
}

func TestPinsSaveAndLoad(t *testing.T) {
	p := filepath.Join(t.TempDir(), "navi", "pins.json")
	a := filepath.Join(t.TempDir(), "alpha")
	b := filepath.Join(t.TempDir(), "beta")

	// duplicates, trailing slashes, and invalid entries are normalized
	input := []string{a + string(filepath.Separator), "relative/path", b, a, "", "/bad\x00path", "/bad\npath"}
	if err := SavePins(p, input); err != nil {
		t.Fatalf("SavePins: %v", err)
	}
	got, err := LoadPins(p)
	if err != nil {
		t.Fatalf("LoadPins: %v", err)
	}
	want := []string{filepath.Clean(a), filepath.Clean(b)}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("LoadPins = %v, want %v", got, want)
	}

	// saving empty slice works and loads back as empty
	if err := SavePins(p, nil); err != nil {
		t.Fatalf("SavePins empty: %v", err)
	}
	got, err = LoadPins(p)
	if err != nil {
		t.Fatalf("LoadPins empty: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("expected empty pins, got %v", got)
	}
}

func TestPinsLoadInvalidJSONAndSizeLimit(t *testing.T) {
	dir := t.TempDir()
	bad := filepath.Join(dir, "bad.json")
	if err := os.WriteFile(bad, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPins(bad); err == nil {
		t.Error("expected error on invalid JSON")
	}

	big := filepath.Join(dir, "big.json")
	if err := os.WriteFile(big, []byte(`{"pins":[]}`+strings.Repeat(" ", maxPinsFile+10)), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadPins(big); !errors.Is(err, errFileTooLarge) {
		t.Errorf("oversized pins file: got %v, want errFileTooLarge", err)
	}
}
