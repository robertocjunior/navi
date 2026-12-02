package config

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"unicode"
	"unicode/utf8"
)

const (
	// maxPinsFile bounds how much of pins.json is read or written.
	maxPinsFile = 256 << 10

	// MaxPins caps the number of pinned folders to prevent UI/CPU DoS.
	MaxPins = 100
)

type pinsFile struct {
	Pins []string `json:"pins"`
}

// PinsPath returns the file that stores pinned folders (~/.config/navi/pins.json).
func PinsPath() string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "pins.json")
}

// hasUnsafePathRune reports whether s is invalid UTF-8 or contains C0/C1
// control characters or invisible/bidirectional formatting characters.
func hasUnsafePathRune(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == 0x180E {
			return true
		}
	}
	return false
}

// ValidPinPath reports whether p is a valid absolute path safe to persist as a
// pinned folder (no control, invisible, or bidirectional characters).
func ValidPinPath(p string) bool {
	if p == "" || !filepath.IsAbs(p) || hasUnsafePathRune(p) {
		return false
	}
	return true
}

// NormalizePins cleans, validates, deduplicates and caps a list of pinned
// folder paths, preserving their order.
func NormalizePins(pins []string) []string {
	if len(pins) == 0 {
		return nil
	}
	seen := make(map[string]bool, min(len(pins), MaxPins))
	out := make([]string, 0, min(len(pins), MaxPins))
	for _, p := range pins {
		if !ValidPinPath(p) {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
		if len(out) >= MaxPins {
			break
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// LoadPins reads the pinned folders from path. A missing file returns nil, nil.
func LoadPins(path string) ([]string, error) {
	if path == "" {
		return nil, nil
	}
	b, err := readRegularFile(path, maxPinsFile)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pf pinsFile
	if err := json.Unmarshal(b, &pf); err != nil {
		return nil, err
	}
	return NormalizePins(pf.Pins), nil
}

// SavePins writes pins to path atomically (mode 0600, directory 0700).
func SavePins(path string, pins []string) error {
	if path == "" {
		return errors.New("config: no pins path")
	}
	clean := NormalizePins(pins)
	if clean == nil {
		clean = []string{}
	}
	b, err := json.MarshalIndent(pinsFile{Pins: clean}, "", "  ")
	if err != nil {
		return err
	}
	data := append(b, '\n')
	if len(data) > maxPinsFile {
		return errors.New("config: pins file too large")
	}
	return writeAtomic(path, data)
}
