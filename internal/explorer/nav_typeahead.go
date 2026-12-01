package explorer

import (
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
)

// typeAheadReset: typing pause that clears the accumulated text.
const typeAheadReset = time.Second

// keyNames: key names that must not be mistaken for typed text.
var keyNames = map[string]bool{
	"esc": true, "enter": true, "tab": true, "up": true, "down": true, "left": true, "right": true,
	"home": true, "end": true, "pgup": true, "pgdown": true, "delete": true, "backspace": true,
	"space": true, "insert": true,
}

// typeAheadRune reports whether r can start a type-ahead. Keys with their own
// function in the list (".", "~", "/", "?", space) are excluded; "." only
// continues text already started (for "file.txt").
func typeAheadRune(r rune, active bool) bool {
	switch {
	case unicode.IsLetter(r), unicode.IsDigit(r):
		return true
	case r == '.':
		return active
	}
	return strings.ContainsRune("-_()[]{}!@#$%&+=,;'^`", r)
}

// typeAhead: with the list focused, typing jumps to the first item whose name
// starts with the typed text (ignoring accents and case). Repeating the same
// letter cycles through the items that start with it, as in Windows.
// Disabled by the type_ahead setting (see navKeyHook).
func (m Model) typeAhead(k tea.KeyMsg) (Model, bool) {
	if k.Type != tea.KeyRunes || k.Alt || k.Paste || len(k.Runes) == 0 {
		return m, false
	}
	if len(k.Runes) > 1 && keyNames[string(k.Runes)] {
		return m, false // text equal to a key name ("esc", "delete"…): not typing
	}
	now := m.now()
	active := m.nav.ta != "" && now.Sub(m.nav.taAt) < typeAheadReset
	for i, r := range k.Runes {
		if !typeAheadRune(r, active || i > 0) {
			return m, false
		}
	}
	buf := ""
	if active {
		buf = m.nav.ta
	}
	buf += fold(string(k.Runes))
	m.nav.ta, m.nav.taAt = buf, now

	prefix, start := buf, m.cursor
	rs := []rune(buf)
	if len(rs) == 1 || strings.Count(buf, string(rs[0])) == len(rs) {
		// new letter or the same letter repeated: next item that starts with it
		prefix, start = string(rs[0]), m.cursor+1
	}
	n := len(m.entries)
	for j := 0; j < n; j++ {
		i := (start + j) % n
		e := m.entries[i]
		if e.Parent {
			continue
		}
		if strings.HasPrefix(fold(entryName(e)), prefix) {
			m = m.clearMarks()
			m.cursor, m.anchor = i, i
			m.lastClick = ""
			m.fix()
			break
		}
	}
	return m, true
}
