package explorer

import (
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/ui"
)

const (
	sidebarMinPct = 15
	sidebarMaxPct = 50
)

var (
	sepHoverStyle = lipgloss.NewStyle().Foreground(ui.Accent)
	sepDragStyle  = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true)
)

// sepDragState tracks an in-progress mouse drag of the vertical divider │.
type sepDragState struct {
	startPct int  // previous session m.sidePct (0 = config default) to restore on Esc
	moved    bool // true once the pointer moved while holding the button
}

// onSep reports whether the mouse event is on the vertical divider │ between
// the folder tree and the file list (spanning the pane titles and item rows).
func (m Model) onSep(e tea.MouseMsg) bool {
	sw := m.sideWidth()
	if sw <= 0 {
		return false
	}
	return e.X == sw && e.Y >= listTop-1 && e.Y < listTop+m.paneRows()
}

// pctForX converts a screen column X into a clamped sidebar width percentage.
func (m Model) pctForX(x int) int {
	w := m.layoutW()
	if w <= 0 {
		if m.sidePct > 0 {
			return m.sidePct
		}
		return config.Get().SidebarWidth
	}
	pct := (x*100 + w/2) / w
	return min(max(pct, sidebarMinPct), sidebarMaxPct)
}

// sepDragMouse handles mouse events while dragging the vertical divider.
// The adjusted width applies only to the current session; sidebar_width in
// config.json stays untouched as the startup default.
//
// ok=false means the drag was stale (its button release was lost, e.g. released
// outside the window or swallowed by a window opened mid-drag): the drag ends
// keeping the current width and the event goes on to the normal handling.
func (m Model) sepDragMouse(e tea.MouseMsg) (Model, tea.Cmd, bool) {
	d := m.sepDrag
	switch e.Action {
	case tea.MouseActionMotion:
		if e.Button == tea.MouseButtonNone { // moving with no button held
			m.sepDrag = nil
			return m, nil, false
		}
		cp := *d
		cp.moved = true
		m.sepDrag = &cp
		m.sidePct = m.pctForX(e.X)
		m.sepHover = true
		return m, nil, true
	case tea.MouseActionPress:
		if e.Button != tea.MouseButtonLeft { // ignore the wheel and other buttons while dragging
			return m, nil, true
		}
		// a new left press means the previous release was lost
		m.sepDrag = nil
		m.sepHover = false
		m.lastClick = ""
		return m, nil, false
	case tea.MouseActionRelease:
		m.sepDrag = nil
		if d.moved {
			m.sidePct = m.pctForX(e.X)
			m.sepHover = m.onSep(e)
			m.lastClick = ""
			return m, nil, true
		}
		// click without drag: double-click restores the configured default width
		m.sepHover = m.onSep(e)
		if m.isDouble("sep") {
			m.lastClick = ""
			m.sidePct = 0
			return m, nil, true
		}
		m.remember("sep")
		return m, nil, true
	}
	return m, nil, true
}
