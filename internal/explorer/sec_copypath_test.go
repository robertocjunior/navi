package explorer

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

// SEC-9: paths with control or bidi characters are never copied; the footer
// shows a translated error instead.
func TestCopyPathRefusesControlCharacters(t *testing.T) {
	gui := opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xterm", "xdg-open", "xclip"))
	installSys(t, gui)
	copied := installFakeClipboard(t, nil)
	m := sized(New(t.TempDir()), 100, 30)

	for _, bad := range []string{"/tmp/a\nb", "/tmp/a\x1b[31mb", "/tmp/a‮b", "/tmp/a\u0085b", "/tmp/a\x7fb"} {
		m2, cmd := m.copyPathsToClipboard([]string{"/tmp/ok", bad}, false)
		m2 = drain(m2, cmd)
		if len(*copied) != 0 {
			t.Fatalf("%q was copied: %q", bad, *copied)
		}
		if !m2.msgErr || !strings.Contains(m2.msg, i18n.T("sys.err_unsafe_text")) {
			t.Fatalf("%q: msg=%q err=%v", bad, m2.msg, m2.msgErr)
		}
	}

	// two plain paths still use newline as the separator
	m2, cmd := m.copyPathsToClipboard([]string{"/tmp/a", "/tmp/b"}, false)
	m2 = drain(m2, cmd)
	if len(*copied) != 1 || (*copied)[0] != "/tmp/a\n/tmp/b" || m2.msgErr {
		t.Fatalf("plain paths: copied=%q msg=%q", *copied, m2.msg)
	}
}

func TestCSIKeyDecoding(t *testing.T) {
	cases := []struct {
		str        string
		code, mods int
		ok         bool
	}{
		{"?CSI[52 52 59 53 117]?", ',', 5, true},          // ESC [ 44;5 u
		{"?CSI[50 55 59 53 59 52 52 126]?", ',', 5, true}, // ESC [ 27;5;44 ~
		{"?CSI[57 57 59 54 117]?", 'c', 6, true},          // ESC [ 99;6 u
		{"?CSI[54 55 59 54 58 49 117]?", 'C', 6, true},    // ESC [ 67;6:1 u (event type)
		{"?CSI[50 55 59 54 59 54 55 126]?", 'C', 6, true}, // modifyOtherKeys
		{"?CSI[49 59 53 65]?", 0, 0, false},               // arrow with modifier
		{"?CSI[]?", 0, 0, false},
		{"garbage", 0, 0, false},
	}
	for _, c := range cases {
		code, mods, ok := csiKey(fakeStringer(c.str))
		if ok != c.ok || (ok && (code != c.code || mods != c.mods)) {
			t.Errorf("%s: got %d,%d,%v want %d,%d,%v", c.str, code, mods, ok, c.code, c.mods, c.ok)
		}
	}
}

type fakeStringer string

func (f fakeStringer) String() string { return string(f) }

// A pasted literal that spells an unknown-CSI message must not trigger shortcuts.
func TestPastedCSILiteralDoesNothing(t *testing.T) {
	gui := opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xterm", "xdg-open", "xclip"))
	installSys(t, gui)
	copied := installFakeClipboard(t, nil)
	m := sized(New(mkTree(t)), 100, 30)
	for _, lit := range []string{"?CSI[67 59 54 117]?", "?CSI[52 52 59 53 117]?"} {
		k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(lit)}
		if _, _, ok := csiKey(k); ok {
			t.Errorf("csiKey decoded pasted %q", lit)
		}
		m2, cmd := m.Update(k)
		m2 = drain(m2, cmd)
		if len(*copied) != 0 {
			t.Fatalf("pasted %q copied a path", lit)
		}
		if cmd != nil {
			if _, ok := cmd().(OpenSettingsMsg); ok {
				t.Errorf("pasted %q opened settings", lit)
			}
		}
	}
}
