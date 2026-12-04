package explorer

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
)

// bandDefault is the selection rectangle background for the default accent
// (other accents derive it with ui.Darken).
const bandDefault = "#2A5D8A"

// band styles: selection rectangle (accent-tinted background, text stays readable).
var (
	bandFill = lipgloss.NewStyle().Background(lipgloss.Color(bandDefault)).Foreground(lipgloss.Color("#FFFFFF"))
	bandEdge = lipgloss.NewStyle().Background(lipgloss.Color(bandDefault)).Foreground(lipgloss.Color("#9FD3F7")).Bold(true)
)

// listTop is the screen line where the list items start
// (row 0 = top bar, row 1 = path, row 2 = pane titles).
const listTop = 3

// dragState: drag selection (click, hold and drag).
type dragState struct {
	startRow int             // row (in the contents; may be past the last item) where it started
	base     map[string]bool // previous selection kept (Ctrl+drag)
	moved    bool            // became a drag (no longer a click)

	startX     int // column where the button was pressed
	curX, curY int // current pointer position on the screen
}

// dragThreshold: minimum horizontal movement for a click to become a drag.
const dragThreshold = 2

// listRowAt returns the contents row (offset + screen line; may be past the
// last item) under the pointer; ok=false outside the item area of the right pane.
func (m Model) listRowAt(e tea.MouseMsg) (int, bool) {
	sw := m.sideWidth()
	if sw > 0 && e.X <= sw {
		return 0, false
	}
	if e.Y < listTop || e.Y >= listTop+m.paneRows() {
		return 0, false
	}
	return m.offset + e.Y - listTop, true
}

// dragPress starts a possible drag anywhere in the file area (including the
// empty part). It never starts on the folder bar.
func (m Model) dragPress(e tea.MouseMsg) Model {
	m.drag = nil
	row, ok := m.listRowAt(e)
	if !ok {
		return m
	}
	d := &dragState{startRow: row, startX: e.X, curX: e.X, curY: e.Y}
	if e.Ctrl {
		d.base = make(map[string]bool, len(m.marked))
		for k, v := range m.marked {
			d.base[k] = v
		}
	}
	m.drag = d
	return m
}

func (m Model) dragMotion(e tea.MouseMsg) Model {
	if m.drag == nil {
		return m
	}
	h := m.paneRows()
	d := *m.drag
	d.curX, d.curY = e.X, e.Y
	// outside the list: scroll one line towards the pointer
	switch {
	case e.Y < listTop && m.offset > 0:
		m.offset--
	case e.Y >= listTop+h && m.offset+h < len(m.entries):
		m.offset++
	}
	y := min(max(e.Y, listTop), listTop+h-1)
	curRow := m.offset + y - listTop
	if !d.moved {
		dx := e.X - d.startX
		if curRow == d.startRow && dx < dragThreshold && dx > -dragThreshold {
			m.drag = &d
			return m
		}
		d.moved = true
	}
	m.drag = &d
	m.focus = paneList
	m.lastClick = ""

	// mark only the items the rectangle covers (none if it is only empty area)
	m.marked = make(map[string]bool, len(d.base))
	for k, v := range d.base {
		m.marked[k] = v
	}
	a, b := min(d.startRow, curRow), max(d.startRow, curRow)
	for i := max(a, 0); i <= b && i < len(m.entries); i++ {
		if !m.entries[i].Parent {
			m.marked[m.entries[i].Name] = true
		}
	}
	if n := len(m.entries); n > 0 && a < n {
		m.anchor = ClampCursor(d.startRow, n)
		m.cursor = ClampCursor(curRow, n)
	}
	m.clampAfterDrag()
	return m
}

// clampAfterDrag adjusts cursor/scrolling without pulling the view back to the
// cursor (the rectangle may be in the empty area below the items).
func (m *Model) clampAfterDrag() {
	h := m.paneRows()
	m.offset = min(max(m.offset, 0), max(len(m.entries)-h, 0))
	for i := m.offset; i < min(m.offset+h, len(m.entries)); i++ {
		m.entries[i].loadInfo(m.dir)
	}
}

// drawBand draws the selection rectangle between the point where the drag
// started (which follows scrolling) and the pointer, limited to the list area.
func (m Model) drawBand(out string) string {
	d := m.drag
	h := m.paneRows()
	left := 0
	if sw := m.sideWidth(); sw > 0 {
		left = sw + 1
	}
	right := m.layoutW() - 1
	clampY := func(y int) int { return min(max(y, listTop), listTop+h-1) }
	clampX := func(x int) int { return min(max(x, left), right) }

	y0, y1 := clampY(listTop+d.startRow-m.offset), clampY(d.curY)
	x0, x1 := clampX(d.startX), clampX(d.curX)
	if y0 > y1 {
		y0, y1 = y1, y0
	}
	if x0 > x1 {
		x0, x1 = x1, x0
	}
	n := x1 - x0 + 1

	// register the zones before cutting the lines (the cuts would break the markers)
	lines := strings.Split(zone.Scan(out), "\n")
	for y := y0; y <= y1 && y < len(lines); y++ {
		line := lines[y]
		if w := ansi.StringWidth(line); w < right+1 {
			line += strings.Repeat(" ", right+1-w)
		}
		mid := padRight(ansi.Strip(ansi.Cut(line, x0, x1+1)), n)
		var band string
		// the edge only takes the cell if it is empty: names are never covered
		edge := func(cell, bar string) string {
			if strings.TrimSpace(cell) == "" {
				return bandEdge.Render(bar)
			}
			return bandEdge.Render(cell)
		}
		if n >= 2 {
			inner := padRight(ansi.Cut(mid, 1, n-1), n-2)
			band = edge(ansi.Cut(mid, 0, 1), "▏") + bandFill.Render(inner) + edge(ansi.Cut(mid, n-1, n), "▕")
		} else {
			band = edge(mid, "▏")
		}
		lines[y] = ansi.Truncate(line, x0, "") + "\x1b[0m" + band + ansi.TruncateLeft(line, x1+1, "")
	}
	return strings.Join(lines, "\n")
}
