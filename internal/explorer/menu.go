package explorer

import (
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

var (
	menuBox      = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Muted)
	menuItem     = lipgloss.NewStyle().Foreground(lipgloss.Color("#DDDDDD"))
	menuHot      = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(ui.Accent)
	menuDisabled = lipgloss.NewStyle().Foreground(lipgloss.Color("#666666"))
	menuKey      = lipgloss.NewStyle().Foreground(ui.Muted)
	menuSep      = lipgloss.NewStyle().Foreground(lipgloss.Color("#444444"))
)

// menuAction runs the chosen option (the menu is already closed).
type menuAction func(Model) (Model, tea.Cmd)

type menuItemDef struct {
	label    string
	shortcut string
	disabled bool
	sep      bool // separator line (not selectable)
	action   menuAction
}

// ctxMenu is the context menu opened with the right button.
type ctxMenu struct {
	x, y  int // click position on the screen
	items []menuItemDef
	hot   int // highlighted option (mouse or keyboard); -1 = none
	top   int // first visible line when the menu doesn't fit on the screen
}

// window returns the visible range [top, top+vis) of the menu for avail inner
// lines; scroll=true when there are ▲/▼ indicators (menu taller than the screen).
func (c *ctxMenu) window(avail int) (top, vis int, scroll bool) {
	n := len(c.items)
	if n <= avail || avail < 3 {
		return 0, n, false
	}
	vis = avail - 2 // one line for ▲ and another for ▼
	top = min(max(c.top, 0), n-vis)
	if c.hot >= 0 {
		if c.hot < top {
			top = c.hot
		}
		if c.hot >= top+vis {
			top = c.hot - vis + 1
		}
	}
	return top, vis, true
}

func (m Model) menuAvail() int     { return max(m.layoutH()-2, 1) } // 2 = borders
func (m Model) menuUpID() string   { return m.prefix + "mi:up" }
func (m Model) menuDownID() string { return m.prefix + "mi:down" }

// scrollMenu scrolls the menu by delta lines (mouse wheel / ▲▼ arrows).
func (m Model) scrollMenu(delta int) Model {
	c := *m.menu
	top, vis, scroll := c.window(m.menuAvail())
	if !scroll {
		return m
	}
	c.top = min(max(top+delta, 0), len(c.items)-vis)
	if c.hot >= 0 && (c.hot < c.top || c.hot >= c.top+vis) {
		c.hot = -1 // the highlight left the visible area
	}
	m.menu = &c
	return m
}

func (m Model) menuItemID(i int) string { return m.prefix + "mi:" + strconv.Itoa(i) }
func (m Model) menuBoxID() string       { return m.prefix + "menu" }

// ---------- opening the menu ----------

// rightClick decides which menu to open, like Windows (with this rule):
//   - focused (cursor) or marked item → item menu;
//   - unfocused item, "..", or empty area → folder menu.
func (m Model) rightClick(e tea.MouseMsg) Model {
	m.menu = nil
	m.fileMenuOpen = false // a context menu is not the File dropdown
	m.drag = nil
	if nm, ok := m.sideRightClick(e); ok {
		return nm
	}
	row, ok := m.listRowAt(e)
	if !ok {
		return m // folder bar, header, footer: no menu
	}
	m.focus = paneList
	m.lastClick = ""
	if row < len(m.entries) {
		en := m.entries[row]
		if !en.Parent && (row == m.cursor || m.isMarked(en.Name)) {
			m.cursor = row
			m.menu = m.itemMenu(row, e.X, e.Y)
			return m
		}
	}
	m.menu = m.folderMenu(e.X, e.Y)
	return m
}

// folderMenu: actions on the current folder.
func (m Model) folderMenu(x, y int) *ctxMenu {
	items := []menuItemDef{
		{label: i18n.T("menu.new_file"), action: func(m Model) (Model, tea.Cmd) {
			return m.openNewFile(), nil
		}},
	}
	items = append(items, m.opsFolderNew()...)
	items = append(items, menuItemDef{sep: true},
		menuItemDef{label: i18n.T("menu.paste"), shortcut: "Ctrl+V", disabled: m.clip == nil || m.op != nil,
			action: func(m Model) (Model, tea.Cmd) { return m.paste() }})
	items = append(items, m.opsFolderEdit()...)
	items = group(items, m.navFolderMenu())
	items = group(items, m.sysFolderMenu())
	items = group(items, m.archFolderMenu())
	return &ctxMenu{x: x, y: y, hot: -1, items: items}
}

// fileMenu: dropdown opened by the top-bar File button.
func (m Model) fileMenu(x, y int) *ctxMenu {
	updLabel := i18n.T("menu.check_updates")
	if m.updateTag != "" {
		updLabel = i18n.T("menu.check_updates_avail", "version", ui.Sanitize(m.updateTag))
	}
	items := []menuItemDef{
		{label: i18n.T("menu.settings"), shortcut: "Ctrl+,", action: func(m Model) (Model, tea.Cmd) {
			return m, func() tea.Msg { return OpenSettingsMsg{} }
		}},
		{label: updLabel, action: func(m Model) (Model, tea.Cmd) {
			return m, func() tea.Msg { return OpenUpdaterMsg{UseCached: false} }
		}},
		{sep: true},
		{label: i18n.T("menu.quit"), shortcut: "Ctrl+Q", action: func(m Model) (Model, tea.Cmd) {
			return m, tea.Quit
		}},
	}
	return &ctxMenu{x: x, y: y, hot: -1, items: items}
}

// menuTargets: if the clicked item is marked, the action applies to every
// marked item; otherwise only to it.
func (m Model) menuTargets(idx int) []string {
	name := m.entries[idx].Name
	if !m.isMarked(name) {
		return []string{filepath.Join(m.dir, name)}
	}
	var out []string
	for _, e := range m.entries {
		if !e.Parent && m.marked[e.Name] {
			out = append(out, filepath.Join(m.dir, e.Name))
		}
	}
	return out
}

// itemMenu: actions on item idx (and the selection, if it is marked).
func (m Model) itemMenu(idx, x, y int) *ctxMenu {
	targets := m.menuTargets(idx)
	path := filepath.Join(m.dir, m.entries[idx].Name)
	multi := len(targets) > 1
	items := []menuItemDef{
		{label: i18n.T("menu.open"), shortcut: "Enter", action: func(m Model) (Model, tea.Cmd) {
			rel, _ := filepath.Rel(m.dir, path)
			if i := IndexOf(m.entries, rel); i >= 0 {
				m.cursor = i
				return m.activate(i), nil
			}
			return m, nil
		}},
		{sep: true},
		{label: i18n.T("menu.copy"), shortcut: "Ctrl+C", action: func(m Model) (Model, tea.Cmd) {
			return m.copyPaths(fileops.Copy, targets)
		}},
		{label: i18n.T("menu.cut"), shortcut: "Ctrl+X", action: func(m Model) (Model, tea.Cmd) {
			return m.copyPaths(fileops.Move, targets)
		}},
		{sep: true},
		{label: i18n.T("menu.trash"), shortcut: "Del", action: func(m Model) (Model, tea.Cmd) {
			return m.trashPaths(targets)
		}},
		{label: i18n.T("menu.delete_permanently"), shortcut: "Shift+Del", action: func(m Model) (Model, tea.Cmd) {
			return m.askDelete(targets), nil
		}},
		{label: i18n.T("menu.rename"), shortcut: "F2", disabled: multi, action: func(m Model) (Model, tea.Cmd) {
			return m.openRename(path), nil
		}},
	}
	items = group(items, m.navItemMenu(idx, targets))
	items = group(items, m.sysItemMenu(idx, targets))
	items = group(items, m.archItemMenu(idx, targets))
	items = append(items, menuItemDef{sep: true},
		menuItemDef{label: i18n.T("menu.properties"), shortcut: "Alt+Enter", action: func(m Model) (Model, tea.Cmd) {
			return m.openProps(targets)
		}})
	return &ctxMenu{x: x, y: y, hot: -1, items: items}
}

// ---------- interaction ----------

// selectable reports whether option i can be chosen.
func (c *ctxMenu) selectable(i int) bool {
	return i >= 0 && i < len(c.items) && !c.items[i].sep && !c.items[i].disabled
}

// step moves the highlight to the next selectable option in direction dir.
func (c *ctxMenu) step(dir int) {
	n := len(c.items)
	i := c.hot
	for k := 0; k < n; k++ {
		i = ((i+dir)%n + n) % n
		if c.selectable(i) {
			c.hot = i
			return
		}
	}
}

func (m Model) runMenu(i int) (Model, tea.Cmd) {
	if m.menu == nil || !m.menu.selectable(i) {
		return m, nil
	}
	act := m.menu.items[i].action
	m.menu = nil
	return act(m)
}

func (m Model) menuKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "esc", "q":
		m.menu = nil
	case "up", "k", "shift+tab":
		c := *m.menu
		c.step(-1)
		c.top, _, _ = c.window(m.menuAvail())
		m.menu = &c
	case "down", "j", "tab":
		c := *m.menu
		c.step(1)
		c.top, _, _ = c.window(m.menuAvail())
		m.menu = &c
	case "enter", " ":
		return m.runMenu(m.menu.hot)
	}
	return m, nil
}

func (m Model) menuMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	hit := -1
	for i := range m.menu.items {
		if inZone(m.menuItemID(i), e) {
			hit = i
			break
		}
	}
	switch {
	case e.Action == tea.MouseActionMotion:
		c := *m.menu
		c.hot = -1
		if c.selectable(hit) {
			c.hot = hit
		}
		m.menu = &c
		return m, nil
	case e.Button == tea.MouseButtonRight && e.Action == tea.MouseActionRelease:
		// right button elsewhere: reopen the menu there (like Windows)
		if !inZone(m.menuBoxID(), e) {
			return m.rightClick(e), nil
		}
		return m, nil
	case isClick(e) && inZone(m.menuUpID(), e):
		return m.scrollMenu(-3), nil
	case isClick(e) && inZone(m.menuDownID(), e):
		return m.scrollMenu(3), nil
	case isClick(e):
		if hit >= 0 {
			return m.runMenu(hit)
		}
		if !inZone(m.menuBoxID(), e) {
			m.menu = nil // clicking outside closes it
		}
		return m, nil
	case (e.Button == tea.MouseButtonWheelUp || e.Button == tea.MouseButtonWheelDown) && inZone(m.menuBoxID(), e):
		if e.Button == tea.MouseButtonWheelUp {
			return m.scrollMenu(-1), nil
		}
		return m.scrollMenu(1), nil
	case e.Button == tea.MouseButtonWheelUp || e.Button == tea.MouseButtonWheelDown:
		m.menu = nil
	}
	return m, nil
}

// ---------- rendering ----------

func (m Model) menuView() string {
	c := m.menu
	lw, kw := 0, 0
	for _, it := range c.items {
		lw = max(lw, lipgloss.Width(it.label))
		kw = max(kw, lipgloss.Width(it.shortcut))
	}
	w := 1 + lw + 4 + kw + 1
	rows := make([]string, 0, len(c.items))
	top, vis, scroll := c.window(m.menuAvail())
	if scroll {
		up := "▲"
		if top == 0 {
			up = " "
		}
		rows = append(rows, zone.Mark(m.menuUpID(), menuKey.Render(lipgloss.PlaceHorizontal(w, lipgloss.Center, up))))
	}
	for i, it := range c.items {
		if i < top || i >= top+vis {
			continue
		}
		if it.sep {
			rows = append(rows, menuSep.Render(strings.Repeat("─", w)))
			continue
		}
		text := " " + padRight(it.label, lw) + "    " + padLeft(it.shortcut, kw) + " "
		var line string
		switch {
		case it.disabled:
			line = menuDisabled.Render(text)
		case i == c.hot:
			line = menuHot.Render(text)
		default:
			line = menuItem.Render(" "+padRight(it.label, lw)+"    ") + menuKey.Render(padLeft(it.shortcut, kw)+" ")
		}
		rows = append(rows, zone.Mark(m.menuItemID(i), line))
	}
	if scroll {
		down := "▼"
		if top+vis >= len(c.items) {
			down = " "
		}
		rows = append(rows, zone.Mark(m.menuDownID(), menuKey.Render(lipgloss.PlaceHorizontal(w, lipgloss.Center, down))))
	}
	return zone.Mark(m.menuBoxID(), menuBox.Render(strings.Join(rows, "\n")))
}

// overlayMenu places the menu next to the click, keeping it on the screen.
func (m Model) overlayMenu(base string) string {
	W, H := m.layoutW(), m.layoutH()
	box := m.menuView()
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	x, y := m.menu.x+1, m.menu.y
	if x+bw > W {
		x = max(m.menu.x-bw, 0) // open to the left
	}
	if y+bh > H {
		y = max(H-bh, 0) // move up to fit
	}
	return overlay(base, box, x, y, H)
}

// sanitizedBase: a name that is safe to display.
func sanitizedBase(p string) string { return ui.Sanitize(filepath.Base(p)) }
