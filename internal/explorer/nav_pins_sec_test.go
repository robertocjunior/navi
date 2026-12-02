package explorer

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/robertocjunior/navi/internal/config"
)

func TestPinsRejectControlAndBidiWithoutFalseSuccess(t *testing.T) {
	root, _, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)

	for _, bad := range []string{
		filepath.Join(root, "bad\nname"),
		filepath.Join(root, "ansi\x1b[31m"),
		filepath.Join(root, "bidi\u202edir"),
	} {
		m = m.pinPath(bad)
		if len(m.Pins()) != 0 {
			t.Fatalf("unsafe path %q should not be pinned, got %v", bad, m.Pins())
		}
		if !m.msgErr {
			t.Fatalf("expected error status for unsafe path %q, got msg=%q err=%v", bad, m.msg, m.msgErr)
		}
	}
}

func TestPinsEnforceMaxPinsLimit(t *testing.T) {
	root, _, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)

	pins := make([]string, config.MaxPins)
	for i := range pins {
		pins[i] = fmt.Sprintf("/tmp/pin-%03d", i)
	}
	m = m.withPins(pins, false)
	m = m.pinPath("/tmp/pin-overflow")
	if len(m.Pins()) != config.MaxPins {
		t.Fatalf("expected pin count capped at %d, got %d", config.MaxPins, len(m.Pins()))
	}
	if !m.msgErr {
		t.Fatalf("expected error status when MaxPins limit is reached, got msg=%q", m.msg)
	}
}

func TestPinLabelDisambiguatesPostSanitizeCollisions(t *testing.T) {
	a := "/home/user/prod"
	b := "/tmp/untrusted/prod\u202e"
	all := []string{a, b}
	gotA := pinLabel(a, all)
	gotB := pinLabel(b, all)
	if !strings.Contains(gotA, "(user)") || !strings.Contains(gotB, "(untrusted)") {
		t.Fatalf("expected disambiguation after sanitize, got %q and %q", gotA, gotB)
	}
}
