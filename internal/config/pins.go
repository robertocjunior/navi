package config

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// maxPinsFile bounds how much of pins.json is read.
const maxPinsFile = 256 << 10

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

// NormalizePins cleans, validates and deduplicates a list of pinned folder paths,
// preserving their order. Invalid entries (relative paths or paths with control
// characters like NUL or newlines) are dropped.
func NormalizePins(pins []string) []string {
	if len(pins) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(pins))
	out := make([]string, 0, len(pins))
	for _, p := range pins {
		if p == "" || strings.ContainsAny(p, "\x00\n\r") {
			continue
		}
		if !filepath.IsAbs(p) {
			continue
		}
		p = filepath.Clean(p)
		if seen[p] {
			continue
		}
		seen[p] = true
		out = append(out, p)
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
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxPinsFile+1))
	if err != nil {
		return nil, err
	}
	if len(b) > maxPinsFile {
		return nil, errors.New("config: pins file too large")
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
	return writeAtomic(path, append(b, '\n'))
}
