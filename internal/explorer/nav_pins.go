package explorer

// Pinned folders ("Fixados" / "Pinned") in the sidebar, modeled after Windows
// Explorer's Quick Access pinned section. Starts empty and appears at the top
// of the sidebar as soon as the user pins a folder.

import (
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

type sideRowKind int

const (
	sideTree sideRowKind = iota
	sidePinHeader
	sidePin
	sidePinSep
)

type sideRow struct {
	kind   sideRowKind
	pinIdx int   // valid when kind == sidePin
	node   *Node // valid when kind == sideTree
}

// WithPinsPath sets the persistence file for pinned folders and loads any
// previously saved pins from it.
func (m Model) WithPinsPath(path string) Model {
	m.nav.pinsPath = path
	if path == "" {
		return m
	}
	pins, err := config.LoadPins(path)
	if err != nil {
		return m
	}
	return m.withPins(pins, false)
}

// withPins replaces the pinned list, keeping m.tcursor (and viewport scroll)
// anchored to the same tree node when the sidebar cursor is in the folder tree.
func (m Model) withPins(pins []string, expand bool) Model {
	oldCount := m.pinHeaderCount()
	r, wasValid := m.sideRowAt(m.tcursor)

	m.nav.pins = config.NormalizePins(pins)
	if len(m.nav.pins) == 0 || expand {
		m.nav.pinsCollapsed = false
	}
	delta := m.pinHeaderCount() - oldCount

	if wasValid && r.kind == sideTree && delta != 0 {
		m.tcursor += delta
		if m.toffset > 0 {
			m.toffset = max(m.toffset+delta, 0)
		}
	}
	m.fix()
	return m
}

// Pins returns a copy of the currently pinned folder paths.
func (m Model) Pins() []string {
	if len(m.nav.pins) == 0 {
		return nil
	}
	return append([]string(nil), m.nav.pins...)
}

// isPinned reports whether path is currently pinned.
func (m Model) isPinned(path string) bool {
	return m.pinIndex(path) >= 0
}

func (m Model) pinIndex(path string) int {
	clean := filepath.Clean(path)
	for i, p := range m.nav.pins {
		if p == clean {
			return i
		}
	}
	return -1
}

// pinHeaderCount returns how many sidebar rows are occupied by the Pinned
// section (header + visible pins + separator). Returns 0 when there are no pins.
func (m Model) pinHeaderCount() int {
	if len(m.nav.pins) == 0 {
		return 0
	}
	if m.nav.pinsCollapsed {
		return 2 // header + separator
	}
	return 1 + len(m.nav.pins) + 1 // header + pins + separator
}

// sideLen is the total number of rows in the sidebar (pinned section + tree).
func (m Model) sideLen() int {
	return m.pinHeaderCount() + len(m.trows)
}

// sideRowAt resolves a unified sidebar row index into its section item.
func (m Model) sideRowAt(idx int) (sideRow, bool) {
	if idx < 0 || idx >= m.sideLen() {
		return sideRow{}, false
	}
	hc := m.pinHeaderCount()
	if hc == 0 {
		return sideRow{kind: sideTree, node: m.trows[idx]}, true
	}
	if idx == 0 {
		return sideRow{kind: sidePinHeader}, true
	}
	sepIdx := hc - 1
	if idx < sepIdx {
		return sideRow{kind: sidePin, pinIdx: idx - 1}, true
	}
	if idx == sepIdx {
		return sideRow{kind: sidePinSep}, true
	}
	return sideRow{kind: sideTree, node: m.trows[idx-hc]}, true
}

// sideRowAtMouse returns the sidebar row index under the mouse pointer.
func (m Model) sideRowAtMouse(e tea.MouseMsg) (int, bool) {
	sw := m.sideWidth()
	if sw == 0 || e.X < 0 || e.X >= sw {
		return 0, false
	}
	if e.Y < listTop || e.Y >= listTop+m.paneRows() {
		return 0, false
	}
	idx := m.toffset + e.Y - listTop
	if idx < 0 || idx >= m.sideLen() {
		return 0, false
	}
	return idx, true
}

// pinLabel returns the display name of a pinned path. When two pinned paths
// share the same base name, the parent folder name is appended to disambiguate.
func pinLabel(path string, all []string) string {
	base := filepath.Base(path)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return path
	}
	cleanBase := ui.Sanitize(base)
	dups := 0
	for _, p := range all {
		if ui.Sanitize(filepath.Base(p)) == cleanBase {
			dups++
		}
	}
	if dups > 1 {
		parent := filepath.Base(filepath.Dir(path))
		if parent != "" && parent != "." && parent != string(filepath.Separator) {
			return base + " (" + parent + ")"
		}
	}
	return base
}

func (m *Model) savePins() {
	if m.nav.pinsPath == "" {
		return
	}
	if err := config.SavePins(m.nav.pinsPath, m.nav.pins); err != nil {
		m.msg, m.msgErr = errText(err), true
	}
}

// togglePin adds path to the pinned list if absent, or removes it if present.
func (m Model) togglePin(path string) Model {
	if m.isPinned(path) {
		return m.unpinPath(path)
	}
	return m.pinPath(path)
}

func (m Model) pinPath(path string) Model {
	if !config.ValidPinPath(path) {
		m.msg, m.msgErr = i18n.T("nav.pins.invalid_path"), true
		return m
	}
	clean := filepath.Clean(path)
	if m.isPinned(clean) {
		return m
	}
	if len(m.nav.pins) >= config.MaxPins {
		m.msg, m.msgErr = i18n.T("nav.pins.limit", "max", config.MaxPins), true
		return m
	}
	pins := append(append([]string(nil), m.nav.pins...), clean)
	m = m.withPins(pins, true)
	m.msg, m.msgErr = i18n.T("nav.pins.pinned", "name", ui.Sanitize(pinLabel(clean, m.nav.pins))), false
	m.savePins()
	return m
}

func (m Model) unpinPath(path string) Model {
	idx := m.pinIndex(path)
	if idx < 0 {
		return m
	}
	label := ui.Sanitize(pinLabel(m.nav.pins[idx], m.nav.pins))
	curRow, curOK := m.sideRowAt(m.tcursor)

	pins := make([]string, 0, len(m.nav.pins)-1)
	pins = append(pins, m.nav.pins[:idx]...)
	pins = append(pins, m.nav.pins[idx+1:]...)

	oldCount := m.pinHeaderCount()
	m.nav.pins = pins
	if len(m.nav.pins) == 0 {
		m.nav.pinsCollapsed = false
	}
	delta := m.pinHeaderCount() - oldCount

	switch {
	case curOK && curRow.kind == sideTree:
		m.tcursor += delta
		if m.toffset > 0 {
			m.toffset = max(m.toffset+delta, 0)
		}
	case curOK && curRow.kind == sidePin:
		if len(m.nav.pins) == 0 {
			node := m.tree.Reveal(m.dir)
			m.trows = m.tree.Rows(m.dir)
			m.tcursor = indexNode(m.trows, node)
		} else if idx < curRow.pinIdx {
			m.tcursor--
		} else if curRow.pinIdx >= len(m.nav.pins) {
			m.tcursor = len(m.nav.pins) // last remaining pin (index 1..len)
		}
	}
	m.fix()
	m.msg, m.msgErr = i18n.T("nav.pins.unpinned", "name", label), false
	m.savePins()
	return m
}

// movePin shifts pinned item idx by delta (-1 up, +1 down).
func (m Model) movePin(idx, delta int) Model {
	dst := idx + delta
	if idx < 0 || idx >= len(m.nav.pins) || dst < 0 || dst >= len(m.nav.pins) {
		return m
	}
	pins := append([]string(nil), m.nav.pins...)
	pins[idx], pins[dst] = pins[dst], pins[idx]
	curRow, curOK := m.sideRowAt(m.tcursor)
	m.nav.pins = pins
	if curOK && curRow.kind == sidePin && curRow.pinIdx == idx {
		m.tcursor = 1 + dst
	}
	m.fix()
	m.savePins()
	return m
}

// renamePins updates any pinned path matching oldPath or nested under it when
// a folder is renamed, persisting the updated list.
func (m Model) renamePins(oldPath, newPath string) Model {
	if len(m.nav.pins) == 0 {
		return m
	}
	oldClean := filepath.Clean(oldPath)
	newClean := filepath.Clean(newPath)
	prefix := oldClean + string(os.PathSeparator)
	changed := false
	pins := append([]string(nil), m.nav.pins...)
	for i, p := range pins {
		if p == oldClean {
			pins[i] = newClean
			changed = true
		} else if strings.HasPrefix(p, prefix) {
			pins[i] = newClean + strings.TrimPrefix(p, oldClean)
			changed = true
		}
	}
	if !changed {
		return m
	}
	m = m.withPins(pins, false)
	m.savePins()
	return m
}

// togglePinsCollapsed collapses or expands the Pinned section in the sidebar.
func (m Model) togglePinsCollapsed() Model {
	if len(m.nav.pins) == 0 {
		return m
	}
	oldCount := m.pinHeaderCount()
	curRow, curOK := m.sideRowAt(m.tcursor)

	m.nav.pinsCollapsed = !m.nav.pinsCollapsed
	delta := m.pinHeaderCount() - oldCount

	switch {
	case curOK && curRow.kind == sideTree:
		m.tcursor += delta
		if m.toffset > 0 {
			m.toffset = max(m.toffset+delta, 0)
		}
	case curOK && curRow.kind == sidePin && m.nav.pinsCollapsed:
		m.tcursor = 0 // jump to Pinned header
	}
	m.fix()
	return m
}

// pinShortcut handles Ctrl+D: pins or unpins the focused folder (selected
// folder in the list, focused item in the sidebar, or the current folder).
func (m Model) pinShortcut() Model {
	if m.focus == paneTree {
		if r, ok := m.sideRowAt(m.tcursor); ok {
			switch r.kind {
			case sidePin:
				return m.unpinPath(m.nav.pins[r.pinIdx])
			case sideTree:
				return m.togglePin(r.node.Path)
			}
		}
		return m.togglePin(m.dir)
	}
	if m.cursor >= 0 && m.cursor < len(m.entries) {
		e := m.entries[m.cursor]
		if e.IsDir && !e.Parent && !e.Broken {
			return m.togglePin(filepath.Join(m.dir, e.Name))
		}
	}
	return m.togglePin(m.dir)
}

// openPin navigates to pinned item pinIdx and keeps the sidebar cursor on it.
func (m Model) openPin(pinIdx int) Model {
	if pinIdx < 0 || pinIdx >= len(m.nav.pins) {
		return m
	}
	p := m.nav.pins[pinIdx]
	sideIdx := 1 + pinIdx
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		m.tcursor = sideIdx
		m.msg, m.msgErr = i18n.T("status.folder_gone", "name", ui.Sanitize(pinLabel(p, m.nav.pins))), true
		m.fix()
		return m
	}
	if p != m.dir || m.searching() {
		m = m.navigate(p, "", false)
	}
	if !m.nav.pinsCollapsed && sideIdx < m.pinHeaderCount()-1 {
		m.tcursor = sideIdx
		m.fix()
	}
	return m
}

// sideSelect moves the sidebar cursor to idx, skipping the non-selectable
// separator in direction dir (-1 up, +1 down; 0 = direct click, ignores sep).
func (m Model) sideSelect(idx, dir int) Model {
	total := m.sideLen()
	if total == 0 {
		return m
	}
	idx = ClampCursor(idx, total)
	r, ok := m.sideRowAt(idx)
	if !ok {
		return m
	}
	if r.kind == sidePinSep {
		if dir == 0 {
			return m
		}
		if dir > 0 && idx+1 < total {
			idx++
		} else if idx-1 >= 0 {
			idx--
		}
		r, ok = m.sideRowAt(idx)
		if !ok || r.kind == sidePinSep {
			return m
		}
	}
	switch r.kind {
	case sidePinHeader:
		m.tcursor = idx
		m.fix()
		return m
	case sidePin:
		return m.openPin(r.pinIdx)
	case sideTree:
		m.tcursor = idx
		if r.node.Path == m.dir && !m.searching() {
			m.fix()
			return m
		}
		return m.navigate(r.node.Path, "", true)
	}
	return m
}

// ---------- rendering ----------

func (m Model) renderPinHeader(slot, idx, w int) string {
	arrow := "▾ "
	if m.nav.pinsCollapsed {
		arrow = "▸ "
	}
	indent := " "
	label := "★ " + i18n.T("nav.pins.title")
	label = ui.Truncate(label, max(w-lipgloss.Width(indent)-lipgloss.Width(arrow), 0))
	plain := indent + arrow + label
	pad := strings.Repeat(" ", max(w-lipgloss.Width(plain), 0))

	ist, nst := iconStyle, paneTitle
	if m.focus == paneTree {
		nst = paneTitleOn
	}
	lead := indent
	if idx == m.tcursor {
		sel := m.selStyle(paneTree)
		ist, nst = sel, sel
		lead = sel.Render(indent)
	}
	return lead + zone.Mark(m.treeArrowID(slot), ist.Render(arrow)) +
		zone.Mark(m.treeRowID(slot), nst.Render(label+pad))
}

func (m Model) renderPinRow(slot, idx, pinIdx, w int) string {
	p := m.nav.pins[pinIdx]
	indent := "   "
	star := "★ "
	name := ui.Sanitize(pinLabel(p, m.nav.pins))
	name = ui.Truncate(name, max(w-lipgloss.Width(indent)-lipgloss.Width(star), 0))
	plain := indent + star + name
	pad := strings.Repeat(" ", max(w-lipgloss.Width(plain), 0))

	ist, nst := iconStyle, crumbStyle
	if p == m.dir {
		nst = crumbLast
	}
	lead := indent
	if idx == m.tcursor {
		sel := m.selStyle(paneTree)
		ist, nst = sel, sel
		lead = sel.Render(indent)
	}
	return zone.Mark(m.treeRowID(slot), lead+ist.Render(star)+nst.Render(name+pad))
}

func renderPinSep(w int) string {
	if w <= 2 {
		return sepStyle.Render(strings.Repeat("─", w))
	}
	return sepStyle.Render(" " + strings.Repeat("─", w-2) + " ")
}

// ---------- context menus ----------

func (m Model) navFolderMenu() []menuItemDef {
	label := i18n.T("nav.menu.pin_folder")
	if m.isPinned(m.dir) {
		label = i18n.T("nav.menu.unpin_folder")
	}
	dir := m.dir
	return []menuItemDef{
		{label: label, shortcut: "Ctrl+D", action: func(m Model) (Model, tea.Cmd) {
			return m.togglePin(dir), nil
		}},
	}
}

func (m Model) navItemMenu(idx int, targets []string) []menuItemDef {
	if len(targets) != 1 || idx < 0 || idx >= len(m.entries) {
		return nil
	}
	e := m.entries[idx]
	if !e.IsDir || e.Parent || e.Broken {
		return nil
	}
	path := filepath.Join(m.dir, e.Name)
	label := i18n.T("nav.menu.pin")
	if m.isPinned(path) {
		label = i18n.T("nav.menu.unpin")
	}
	return []menuItemDef{
		{label: label, shortcut: "Ctrl+D", action: func(m Model) (Model, tea.Cmd) {
			return m.togglePin(path), nil
		}},
	}
}

func (m Model) pinItemMenu(pinIdx, x, y int) *ctxMenu {
	if pinIdx < 0 || pinIdx >= len(m.nav.pins) {
		return nil
	}
	p := m.nav.pins[pinIdx]
	items := []menuItemDef{
		{label: i18n.T("menu.open"), shortcut: "Enter", action: func(m Model) (Model, tea.Cmd) {
			return m.openPin(pinIdx), nil
		}},
		{sep: true},
		{label: i18n.T("nav.menu.move_up"), shortcut: "Shift+↑", disabled: pinIdx == 0, action: func(m Model) (Model, tea.Cmd) {
			return m.movePin(pinIdx, -1), nil
		}},
		{label: i18n.T("nav.menu.move_down"), shortcut: "Shift+↓", disabled: pinIdx >= len(m.nav.pins)-1, action: func(m Model) (Model, tea.Cmd) {
			return m.movePin(pinIdx, +1), nil
		}},
		{sep: true},
		{label: i18n.T("nav.menu.unpin"), shortcut: "Ctrl+D", action: func(m Model) (Model, tea.Cmd) {
			return m.unpinPath(p), nil
		}},
	}
	return &ctxMenu{x: x, y: y, hot: -1, items: items}
}

func (m Model) treeNodeMenu(n *Node, x, y int) *ctxMenu {
	if n == nil {
		return nil
	}
	path := n.Path
	pinLabel := i18n.T("nav.menu.pin")
	if m.isPinned(path) {
		pinLabel = i18n.T("nav.menu.unpin")
	}
	items := []menuItemDef{
		{label: i18n.T("menu.open"), shortcut: "Enter", action: func(m Model) (Model, tea.Cmd) {
			return m.navigate(path, "", true), nil
		}},
		{sep: true},
		{label: pinLabel, shortcut: "Ctrl+D", action: func(m Model) (Model, tea.Cmd) {
			return m.togglePin(path), nil
		}},
	}
	return &ctxMenu{x: x, y: y, hot: -1, items: items}
}

// sideRightClick opens a context menu for a pinned item or tree folder in the
// sidebar. Returns ok=true if the click was inside the sidebar.
func (m Model) sideRightClick(e tea.MouseMsg) (Model, bool) {
	idx, ok := m.sideRowAtMouse(e)
	if !ok {
		return m, false
	}
	r, ok := m.sideRowAt(idx)
	if !ok {
		return m, false
	}
	m.focus = paneTree
	m.lastClick = ""
	switch r.kind {
	case sidePin:
		m.tcursor = idx
		m.fix()
		m.menu = m.pinItemMenu(r.pinIdx, e.X, e.Y)
		return m, true
	case sideTree:
		m.tcursor = idx
		m.fix()
		m.menu = m.treeNodeMenu(r.node, e.X, e.Y)
		return m, true
	}
	return m, true
}
