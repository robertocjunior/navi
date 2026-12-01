package explorer

import (
	"path/filepath"

	zone "github.com/lrstanley/bubblezone"
)

// navPlace is a history stop: the folder and the item that was focused in it.
type navPlace struct {
	dir   string
	focus string
}

// histMax limits the size of each history stack.
const histMax = 100

// place returns the current folder with the item under the cursor.
func (m Model) place() navPlace {
	p := navPlace{dir: m.dir}
	if m.cursor >= 0 && m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		p.focus = m.entries[m.cursor].Name
	}
	return p
}

// push returns a copy of s with p on top (without sharing the array with s).
func push(s []navPlace, p navPlace) []navPlace {
	if len(s) >= histMax {
		s = s[len(s)-histMax+1:]
	}
	out := make([]navPlace, 0, len(s)+1)
	return append(append(out, s...), p)
}

// pushHistory pushes the current folder onto Back and clears Forward (new navigation).
func (m Model) pushHistory() Model {
	m.nav.back = push(m.nav.back, m.place())
	m.nav.fwd = nil
	return m
}

// goHist goes back (back=true) or forward in the history. If the folder no
// longer exists, the entry is dropped and the error shows in the status line.
func (m Model) goHist(back bool) Model {
	from, to := m.nav.back, m.nav.fwd
	if !back {
		from, to = to, from
	}
	if len(from) == 0 {
		return m
	}
	target := from[len(from)-1]
	rest := append([]navPlace(nil), from[:len(from)-1]...)
	cur := m.place()
	nm := m.navigateTo(target.dir, target.focus, false, false)
	if nm.dir != filepath.Clean(target.dir) {
		to = append([]navPlace(nil), to...) // failed: just drop the entry
	} else {
		to = push(to, cur)
	}
	if back {
		nm.nav.back, nm.nav.fwd = rest, to
	} else {
		nm.nav.fwd, nm.nav.back = rest, to
	}
	return nm
}

func (m Model) goBack() Model    { return m.goHist(true) }
func (m Model) goForward() Model { return m.goHist(false) }

// ---------- header buttons ----------

func (m Model) histBtnID(which string) string { return m.prefix + "nav:" + which }

// histBtnsWidth: width of the "← → ↑ " buttons (hidden on narrow screens).
func (m Model) histBtnsWidth() int {
	if m.layoutW() < 36 {
		return 0
	}
	return 6
}

func (m Model) renderHistBtns() string {
	if m.histBtnsWidth() == 0 {
		return ""
	}
	btn := func(which, label string, on bool) string {
		st := sepStyle // disabled: dimmed
		if on {
			st = crumbLast
		}
		return zone.Mark(m.histBtnID(which), st.Render(label)) + " "
	}
	return btn("back", "←", len(m.nav.back) > 0) +
		btn("fwd", "→", len(m.nav.fwd) > 0) +
		btn("up", "↑", !isRoot(m.dir))
}
