// Package explorer implements the two-pane file browser: folder tree on the
// left and the contents of the current folder on the right. Clickable
// (bubblezone) and fully keyboard driven.
package explorer

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

const (
	wheelStep = 3

	minWidth  = 20 // minimum layout width (below it the output is clipped)
	minHeight = 6  // minimum layout height
	hideSide  = 50 // below this width the sidebar is hidden

	sizeCol = 10

	appName = "navi"
)

// OpenSettingsMsg asks the host app to open the in-app settings panel.
type OpenSettingsMsg struct{}

// OpenUpdaterMsg asks the host app to open the in-app updater popup.
type OpenUpdaterMsg struct {
	UseCached bool
}

var (
	addrBg           = lipgloss.Color("#222830")
	addrBarStyle     = lipgloss.NewStyle().Background(addrBg)
	addrCrumbStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#CCCCCC")).Background(addrBg)
	addrCrumbLast    = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true).Background(addrBg)
	addrSepStyle     = lipgloss.NewStyle().Foreground(ui.Muted).Background(addrBg)
	topMenuBtn       = lipgloss.NewStyle().Foreground(lipgloss.Color("#DCE3EA")).Padding(0, 1)
	topMenuBtnOpen   = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(ui.Accent).Bold(true).Padding(0, 1)
	updateBadgeStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#111111")).Background(ui.Warn).Bold(true).Padding(0, 1)
	dirStyle         = lipgloss.NewStyle().Bold(true)
	fileStyle        = lipgloss.NewStyle().Foreground(lipgloss.Color("#BBBBBB"))
	sepStyle         = lipgloss.NewStyle().Foreground(ui.Muted)
	crumbStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("#CCCCCC"))
	crumbLast        = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true)
	infoStyle        = lipgloss.NewStyle().Foreground(ui.Muted)
	brokenStyle      = lipgloss.NewStyle().Foreground(ui.Warn)
	iconStyle        = lipgloss.NewStyle().Foreground(ui.Accent)
	paneTitle        = lipgloss.NewStyle().Foreground(ui.Muted).Bold(true)
	paneTitleOn      = lipgloss.NewStyle().Foreground(ui.Accent).Bold(true)
	dimSelected      = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#22313F"))
	markedRow        = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color(markedDefault))
	dimMarked        = lipgloss.NewStyle().Foreground(lipgloss.Color("#DCE3EA")).Background(lipgloss.Color("#1C2A36"))
)

// markedDefault is the multi-selected row background for the default accent
// (other accents derive it with ui.Darken).
const markedDefault = "#1B415F"

func init() { ui.OnAccent(applyAccentStyles) }

// applyAccentStyles rebuilds every explorer style derived from ui.Accent
// (called by ui.ApplyAccent when the accent color setting changes).
func applyAccentStyles() {
	a := ui.Accent
	crumbLast = crumbLast.Foreground(a)
	addrCrumbLast = addrCrumbLast.Foreground(a)
	topMenuBtnOpen = topMenuBtnOpen.Background(a)
	iconStyle = iconStyle.Foreground(a)
	paneTitleOn = paneTitleOn.Foreground(a)
	sepHoverStyle = sepHoverStyle.Foreground(a)
	sepDragStyle = sepDragStyle.Foreground(a)
	popupStyle = popupStyle.BorderForeground(a)
	popupTitle = popupTitle.Foreground(a)
	menuHot = menuHot.Background(a)
	dialogStyle = dialogStyle.BorderForeground(a)
	selStyle = selStyle.Background(a)
	band := bandDefault
	if !strings.EqualFold(string(a), ui.DefaultAccent) {
		band = ui.Darken(string(a), 0.75)
	}
	bandFill = bandFill.Background(lipgloss.Color(band))
	bandEdge = bandEdge.Background(lipgloss.Color(band))
	marked := markedDefault
	if !strings.EqualFold(string(a), ui.DefaultAccent) {
		marked = ui.Darken(string(a), 0.5)
	}
	markedRow = markedRow.Background(lipgloss.Color(marked))
}

type pane int

const (
	paneTree pane = iota
	paneList
)

// Model is the explorer state.
type Model struct {
	prefix string // unique zone prefix of this instance

	// right pane: contents of the current folder
	dir     string
	entries []Entry
	cursor  int
	offset  int

	// sidebar: folder tree
	tree    *Tree
	trows   []*Node
	tcursor int
	toffset int

	focus         pane
	width, height int
	showHidden    bool
	helpOpen      bool   // help popup open
	fileMenuOpen  bool   // top-bar File dropdown is open
	updateTag     string // non-empty when a newer release is available
	openReq       string // file to open (turned into a tea.Cmd by Update)

	marked   map[string]bool // marked items in the current folder (by name)
	anchor   int             // start of the Shift selection
	clip     *clipboard      // copied/cut items
	op       *op             // paste in progress
	drag     *dragState      // mouse drag selection
	sidePct  int             // session sidebar width override in percent (0 = use config)
	sepDrag  *sepDragState   // mouse drag resizing the sidebar divider
	sepHover bool            // pointer is over the sidebar divider

	menu     *ctxMenu      // context menu (right click)
	rename   *renameState  // Rename dialog
	newFile  *newFileState // New file dialog
	confirm  *confirmState // Yes/No question (e.g. delete)
	deleting bool          // delete in progress
	search   *searchState  // search box / results

	modal modal       // generic modal window of the extensions
	nav   navState    // nav extension (navigation)
	ops   opsState    // ops extension (file operations)
	sys   sysState    // sys extension (system integration)
	arch  archState   // arch extension (compress / permissions)
	props *propsState // Properties window

	msg    string
	msgErr bool

	lastClick   string // zone of the last click (for double click)
	lastClickAt time.Time
	now         func() time.Time // injectable in tests
}

// New creates the explorer positioned at dir. The initial "show hidden" state
// comes from the settings.
func New(dir string) Model {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	m := Model{
		prefix: zone.NewPrefix(),
		width:  80,
		height: 24,
		focus:  paneList,
		anchor: -1,
		tree:   NewTree(rootOf(dir)),
		now:    time.Now,
	}
	m.showHidden = config.Get().ShowHidden
	m.tree.ShowHidden = m.showHidden
	m = m.navigate(dir, "", true)
	return m
}

// Init starts no commands.
func (m Model) Init() tea.Cmd { return nil }

// Dir returns the current folder.
func (m Model) Dir() string { return m.dir }

// ---------- layout ----------

func (m Model) layoutW() int { return max(m.width, minWidth) }
func (m Model) layoutH() int { return max(m.height, minHeight) }

// sideWidth is the sidebar width (0 = hidden). It follows the show_sidebar and
// sidebar_width (percent of the screen) settings.
func (m Model) sideWidth() int {
	w := m.layoutW()
	cfg := config.Get()
	if w < hideSide || !cfg.ShowSidebar {
		return 0
	}
	limit := w - hideSide/2
	pct := m.sidePct
	if pct <= 0 { // configured width: capped on wide screens
		pct = cfg.SidebarWidth
		if pct <= 0 {
			pct = config.Defaults().SidebarWidth
		}
		limit = min(limit, max(45, 45*pct/30)) // at most 45 columns up to the default 30%
	}
	// a width dragged by the user (m.sidePct) is not capped, so the divider
	// follows the pointer on wide terminals
	return min(max(w*pct/100, 20), limit)
}

// listWidth is the width of the contents pane.
func (m Model) listWidth() int {
	if sw := m.sideWidth(); sw > 0 {
		return m.layoutW() - sw - 1 // 1 = separator
	}
	return m.layoutW()
}

// paneRows is the number of item rows in each pane
// (screen - top bar - path header - pane titles - status - help).
func (m Model) paneRows() int { return max(m.layoutH()-5, 1) }

// SetUpdateAvailable sets or clears the update badge shown in the top bar.
func (m Model) SetUpdateAvailable(tag string) Model {
	m.updateTag = tag
	return m
}

// ApplyConfig reapplies settings that affect the explorer's display and sorting.
func (m Model) ApplyConfig(cfg config.Config) Model {
	focus := ""
	if m.cursor >= 0 && m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		focus = m.entries[m.cursor].Name
	}
	m.showHidden = cfg.ShowHidden
	m.tree.ShowHidden = cfg.ShowHidden
	m.sidePct = 0
	m.sepDrag = nil
	switch cfg.SortBy {
	case "size":
		m.nav.sortBy = sortSize
	case "modified":
		m.nav.sortBy = sortDate
	default:
		m.nav.sortBy = sortName
	}
	m.nav.sortDesc = cfg.SortDesc
	m.tree.Reload()
	return m.refreshList(focus)
}

// ---------- navigation ----------

// navigate opens dir in the right pane and syncs the tree. With force=false it
// stays where it was on error; with force=true (from the tree) it enters anyway
// and shows the error, so the tree never gets "stuck" on an unreadable folder.
// Changing folders pushes the previous one onto the history (Back).
func (m Model) navigate(dir, focus string, force bool) Model {
	return m.navigateTo(dir, focus, force, true)
}

// navigateTo is navigate with history control (hist=false: Back/Forward).
func (m Model) navigateTo(dir, focus string, force, hist bool) Model {
	dir = filepath.Clean(dir)
	es, err := ReadEntries(dir, m.showHidden)
	if err != nil && es == nil && !force {
		m.msg, m.msgErr = errText(err), true
		return m
	}
	if m.dir != dir {
		if hist && m.dir != "" {
			m = m.pushHistory()
		}
		m.nav.dsizes = nil // folder sizes are only valid for the current folder
		m.nav.addr = nil   // an open address bar would be stale
		m.nav.ta = ""      // type-ahead text only applies to the folder where it was typed
	}
	m = m.invalidateSizes()
	if m.search != nil { // leaving (or rereading) the folder ends the search
		if m.search.cancel != nil {
			m.search.cancel()
		}
		m.search = nil
	}
	m.dir = dir
	m.entries = BuildList(dir, es)
	m.sortEntries()
	m.cursor, m.offset = 0, 0
	if focus != "" {
		if i := IndexOf(m.entries, focus); i >= 0 {
			m.cursor = i
		}
	}
	switch {
	case err != nil && es == nil:
		m.msg, m.msgErr = errText(err), true
	case err != nil:
		m.msg, m.msgErr = i18n.T("status.partial_read", "err", ui.Sanitize(err.Error())), true
	default:
		m.msg, m.msgErr = "", false
	}
	m.lastClick = ""
	if m.dir != dir || m.marked != nil {
		m.marked, m.anchor = nil, -1
	}
	node := m.tree.Reveal(dir)
	m.tree.Expand(node)
	m.trows = m.tree.Rows(m.dir)
	m.tcursor = m.pinHeaderCount() + indexNode(m.trows, node)
	m.toffset = ClampScroll(m.tcursor, m.toffset, m.paneRows(), m.sideLen())
	m.fix()
	return m
}

func indexNode(rows []*Node, n *Node) int {
	for i, r := range rows {
		if r == n {
			return i
		}
	}
	return 0
}

// refreshRows recomputes the tree rows keeping the cursor on the same node (or,
// if it disappeared because it was collapsed, on the nearest visible ancestor).
func (m *Model) refreshRows() {
	r, ok := m.sideRowAt(m.tcursor)
	m.trows = m.tree.Rows(m.dir)
	if ok && r.kind == sideTree {
		for n := r.node; n != nil; n = n.Parent {
			if i := indexNode(m.trows, n); m.trows[i] == n {
				m.tcursor = m.pinHeaderCount() + i
				break
			}
		}
	}
	m.fix()
}

// fix clamps cursors/scrolling and loads metadata for the visible rows only.
func (m *Model) fix() {
	h := m.paneRows()
	n := len(m.entries)
	m.cursor = ClampCursor(m.cursor, n)
	m.offset = ClampScroll(m.cursor, m.offset, h, n)
	for i := m.offset; i < min(m.offset+h, n); i++ {
		m.entries[i].loadInfo(m.dir)
	}
	total := m.sideLen()
	m.tcursor = ClampCursor(m.tcursor, total)
	if r, ok := m.sideRowAt(m.tcursor); ok && r.kind == sidePinSep {
		if m.tcursor+1 < total {
			m.tcursor++
		} else if m.tcursor > 0 {
			m.tcursor--
		}
	}
	m.toffset = ClampScroll(m.tcursor, m.toffset, h, total)
}

func (m Model) activate(idx int) Model {
	if idx < 0 || idx >= len(m.entries) {
		return m
	}
	e := m.entries[idx]
	switch {
	case e.Parent:
		return m.goUp()
	case e.Broken:
		m.msg, m.msgErr = i18n.T("status.broken_link", "name", ui.Sanitize(e.Name)), true
	case e.IsDir:
		return m.navigate(filepath.Join(m.dir, e.Name), "", false)
	default:
		m.openReq = filepath.Join(m.dir, e.Name)
	}
	return m
}

func (m Model) goUp() Model {
	parent := filepath.Dir(m.dir)
	if parent == m.dir {
		return m
	}
	return m.navigate(parent, filepath.Base(m.dir), false)
}

// treeSelect moves the sidebar cursor to idx and opens the folder in the right pane.
func (m Model) treeSelect(idx int) Model {
	return m.sideSelect(idx, 0)
}

func (m Model) treeToggle(idx int) Model {
	r, ok := m.sideRowAt(idx)
	if !ok {
		return m
	}
	switch r.kind {
	case sidePinHeader:
		m.tcursor = idx
		return m.togglePinsCollapsed()
	case sidePin:
		return m.openPin(r.pinIdx)
	case sideTree:
		m.tree.Toggle(r.node)
		m.tcursor = idx
		m.refreshRows()
	}
	return m
}

func (m Model) toggleHidden() Model {
	m.showHidden = !m.showHidden
	m.tree.ShowHidden = m.showHidden
	focus := ""
	if m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		focus = m.entries[m.cursor].Name
	}
	m = m.navigate(m.dir, focus, true)
	return m
}

func (m Model) reload() Model {
	m.tree.Reload()
	focus := ""
	if m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		focus = m.entries[m.cursor].Name
	}
	return m.navigate(m.dir, focus, true)
}

// ---------- update ----------

// Update handles keyboard, mouse and resizing.
func (m Model) Update(msg tea.Msg) (Model, tea.Cmd) {
	m, cmd := m.update(msg)
	return m.navPost(cmd)
}

func (m Model) update(msg tea.Msg) (Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		if m.sideWidth() == 0 {
			m.focus = paneList
			m.sepDrag = nil
			m.sepHover = false
		}
		m.fix()
	case tea.KeyMsg:
		var cmd tea.Cmd
		m, cmd = m.handleKey(msg)
		return takeOpen(m, cmd)
	case tea.MouseMsg:
		m, cmd := m.handleMouseCmd(msg)
		return takeOpen(m, cmd)
	case winOpenedMsg, editorDoneMsg:
		return m.handleOpenResult(msg)
	case opProgressMsg, opDoneMsg:
		return m.handleOpMsg(msg)
	case propsProgressMsg:
		return m.handlePropsMsg(msg)
	case deleteDoneMsg:
		return m.handleDeleteDone(msg), nil
	case searchTickMsg:
		return m.handleSearchTick(msg)
	case searchBatchMsg:
		return m.handleSearchBatch(msg)
	default:
		if nm, cmd, ok := m.extMsg(msg); ok {
			return nm, cmd
		}
		// Ctrl+, in CSI-u / modifyOtherKeys encodings
		if code, mods, ok := csiKey(msg); ok && m.isBaseInputActive() && code == ',' && (mods-1)&4 != 0 {
			return m, func() tea.Msg { return OpenSettingsMsg{} }
		}
	}
	return m, nil
}

func (m Model) handleKey(k tea.KeyMsg) (Model, tea.Cmd) {
	if k.String() == "ctrl+q" {
		return m, tea.Quit
	}
	if m.sepDrag != nil {
		if k.String() == "esc" {
			m.sidePct = m.sepDrag.startPct
			m.sepDrag = nil
			return m, nil
		}
		// any other key ends the drag keeping the current width, so a window
		// opened by it (help, confirm, ...) cannot leave the drag stuck when it
		// swallows the button release
		m.sepDrag = nil
	}
	// modal windows capture the keyboard (including pasted text)
	switch {
	case m.confirm != nil:
		return m.confirmKey(k)
	case m.modal != nil:
		return m.modal.modalKey(m, k)
	case m.newFile != nil:
		return m.newFileKey(k), nil
	case m.rename != nil:
		return m.renameKey(k), nil
	case m.props != nil:
		return m.propsKey(k), nil
	case m.nav.addr != nil:
		return m.addrKey(k)
	case m.menu != nil:
		if k.Paste {
			return m, nil
		}
		return m.menuKey(k)
	case m.search != nil && m.search.focused && !m.helpOpen:
		return m.searchKey(k)
	}
	// Terminal paste (Windows Terminal intercepts Ctrl+V and sends the clipboard
	// text): treated as "paste". It never turns into a key shortcut.
	if k.Paste {
		if m.helpOpen || m.clip == nil {
			return m, nil
		}
		return m.paste()
	}
	if k.String() == "ctrl+q" {
		return m, tea.Quit
	}
	if isHelpKey(k) {
		m.helpOpen = !m.helpOpen
		return m, nil
	}
	if m.helpOpen {
		switch k.String() {
		case "esc", "q", "enter":
			m.helpOpen = false
		}
		return m, nil
	}
	if nm, cmd, ok := m.extKey(k); ok {
		return nm, cmd
	}
	// global keys
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "ctrl+,", "alt+,":
		return m, func() tea.Msg { return OpenSettingsMsg{} }
	case "ctrl+c":
		return m.copyOrCut(fileops.Copy)
	case "ctrl+x":
		return m.copyOrCut(fileops.Move)
	case "ctrl+v":
		return m.paste()
	case "f2":
		return m.renameCursor(), nil
	case "delete": // Trash (the ops hook normally handles it first)
		if m.focus != paneList {
			return m, nil
		}
		return m.trashPaths(m.targets())
	case "alt+enter":
		return m.propsCursor()
	case "ctrl+f", "f3", "/":
		return m.focusSearch(), nil
	case "esc":
		if m.op != nil {
			return m.cancelOp(), nil
		}
		if m.searching() && len(m.marked) == 0 {
			if m.search.running {
				return m.cancelSearch(), nil
			}
			return m.exitSearch(false), nil
		}
		m = m.clearMarks()
		m.msg, m.msgErr = "", false
		return m, nil
	case "tab", "shift+tab":
		if m.focus == paneList && m.sideWidth() > 0 {
			m.focus = paneTree
		} else {
			m.focus = paneList
		}
		return m, nil
	case "backspace":
		if m.searching() {
			return m.exitSearch(false), nil
		}
		return m.goUp(), nil
	case "~":
		home, err := os.UserHomeDir()
		if err != nil {
			m.msg, m.msgErr = errText(err), true
			return m, nil
		}
		return m.navigate(home, "", false), nil
	case ".":
		if m.searching() {
			m.showHidden = !m.showHidden
			m.tree.ShowHidden = m.showHidden
			return m.startSearch()
		}
		return m.toggleHidden(), nil
	case "r", "f5": // "r" only gets here with the tree focused (in the list, letters jump to items)
		if m.searching() {
			m.tree.Reload()
			return m.startSearch()
		}
		return m.reload(), nil
	}
	if m.focus == paneTree {
		return m.treeKey(k), nil
	}
	return m.listKey(k), nil
}

func (m Model) listKey(k tea.KeyMsg) Model {
	h := m.paneRows()
	switch k.String() {
	case "up":
		m.cursor--
	case "down":
		m.cursor++
	case "pgup":
		m.cursor -= h
	case "pgdown":
		m.cursor += h
	case "home":
		m.cursor = 0
	case "end":
		m.cursor = len(m.entries)
	case "enter", "right":
		return m.activate(m.cursor)
	case "left":
		if m.searching() {
			return m.exitSearch(false)
		}
		return m.goUp()
	case " ":
		m = m.toggleMark(m.cursor)
		m.cursor++
	case "ctrl+a":
		m = m.markAll()
	case "shift+up", "shift+down":
		if m.anchor < 0 {
			m.anchor = m.cursor
		}
		if k.String() == "shift+up" {
			m.cursor--
		} else {
			m.cursor++
		}
		m.cursor = ClampCursor(m.cursor, len(m.entries))
		m = m.markRange(m.cursor)
	default:
		return m
	}
	m.fix()
	return m
}

func (m Model) treeKey(k tea.KeyMsg) Model {
	h := m.paneRows()
	switch k.String() {
	case "up", "k":
		return m.sideSelect(m.tcursor-1, -1)
	case "down", "j":
		return m.sideSelect(m.tcursor+1, +1)
	case "pgup":
		return m.sideSelect(m.tcursor-h, -1)
	case "pgdown":
		return m.sideSelect(m.tcursor+h, +1)
	case "home", "g":
		return m.sideSelect(0, +1)
	case "end", "G":
		return m.sideSelect(m.sideLen()-1, -1)
	case "shift+up":
		if r, ok := m.sideRowAt(m.tcursor); ok && r.kind == sidePin {
			return m.movePin(r.pinIdx, -1)
		}
	case "shift+down":
		if r, ok := m.sideRowAt(m.tcursor); ok && r.kind == sidePin {
			return m.movePin(r.pinIdx, +1)
		}
	case "enter", " ":
		return m.treeToggle(m.tcursor)
	case "right", "l":
		r, ok := m.sideRowAt(m.tcursor)
		if !ok {
			return m
		}
		switch r.kind {
		case sidePinHeader:
			if m.nav.pinsCollapsed {
				return m.togglePinsCollapsed()
			}
			if len(m.nav.pins) > 0 {
				return m.sideSelect(1, +1)
			}
		case sidePin:
			return m.openPin(r.pinIdx)
		case sideTree:
			n := r.node
			if !n.Expanded {
				return m.treeToggle(m.tcursor)
			}
			treeIdx := m.tcursor - m.pinHeaderCount()
			if treeIdx+1 < len(m.trows) && m.trows[treeIdx+1].Parent == n {
				return m.sideSelect(m.tcursor+1, +1)
			}
		}
	case "left", "h":
		r, ok := m.sideRowAt(m.tcursor)
		if !ok {
			return m
		}
		switch r.kind {
		case sidePinHeader:
			if !m.nav.pinsCollapsed {
				return m.togglePinsCollapsed()
			}
		case sidePin:
			return m.sideSelect(0, -1)
		case sideTree:
			n := r.node
			if n.Expanded && n.Parent != nil && m.tree.hasVisibleChildren(n, m.dir) {
				return m.treeToggle(m.tcursor)
			}
			if n.Parent != nil {
				return m.sideSelect(m.pinHeaderCount()+indexNode(m.trows, n.Parent), -1)
			}
		}
	}
	return m
}

// ---------- mouse ----------

func (m Model) rowID(slot int) string       { return m.prefix + "r:" + strconv.Itoa(slot) }
func (m Model) treeRowID(slot int) string   { return m.prefix + "t:" + strconv.Itoa(slot) }
func (m Model) treeArrowID(slot int) string { return m.prefix + "a:" + strconv.Itoa(slot) }
func (m Model) crumbID(i int) string        { return m.prefix + "c:" + strconv.Itoa(i) }
func inZone(id string, e tea.MouseMsg) bool { return zone.Get(id).InBounds(e) }
func (m Model) isDouble(key string) bool {
	return key == m.lastClick && m.now().Sub(m.lastClickAt) < doubleClickWindow()
}

// doubleClickWindow is the double-click interval (double_click_ms setting).
func doubleClickWindow() time.Duration {
	ms := config.Get().DoubleClickMs
	if ms <= 0 {
		ms = config.Defaults().DoubleClickMs
	}
	return time.Duration(ms) * time.Millisecond
}
func (m *Model) remember(key string)         { m.lastClick, m.lastClickAt = key, m.now() }
func (m Model) overTree(e tea.MouseMsg) bool { return e.X < m.sideWidth() }

func (m Model) handleMouse(e tea.MouseMsg) Model {
	m, _ = m.handleMouseCmd(e)
	return m
}

// handleMouseCmd handles modal windows and the right button; everything else
// goes to handleMouseBase.
func (m Model) handleMouseCmd(e tea.MouseMsg) (Model, tea.Cmd) {
	switch {
	case m.confirm != nil:
		return m.confirmMouse(e)
	case m.modal != nil:
		return m.modal.modalMouse(m, e)
	case m.newFile != nil:
		return m.newFileMouse(e), nil
	case m.rename != nil:
		return m.renameMouse(e), nil
	case m.props != nil:
		return m.propsMouse(e), nil
	case m.menu != nil:
		return m.menuMouse(e)
	case m.helpOpen:
		return m.helpMouse(e), nil
	case m.nav.addr != nil: // clicking outside cancels editing and the click goes on
		var cmd tea.Cmd
		var ok bool
		if m, cmd, ok = m.addrMouse(e); ok {
			return m, cmd
		}
	}
	if m.sepDrag != nil {
		var cmd tea.Cmd
		var ok bool
		if m, cmd, ok = m.sepDragMouse(e); ok {
			return m, cmd
		}
	}
	if nm, cmd, ok := m.extMouse(e); ok {
		return nm, cmd
	}
	if isClick(e) && inZone(m.fileMenuBtnID(), e) {
		m.menu = m.fileMenu(lipgloss.Width(ui.Title.Render(appName))+1, 1)
		m.fileMenuOpen = true
		return m, nil
	}
	if isClick(e) && m.updateTag != "" && inZone(m.updateBadgeID(), e) {
		return m, func() tea.Msg { return OpenUpdaterMsg{UseCached: true} }
	}
	if e.Action == tea.MouseActionMotion && e.Button == tea.MouseButtonNone && m.drag == nil {
		m.sepHover = m.onSep(e)
	}
	if e.Button == tea.MouseButtonLeft && e.Action == tea.MouseActionPress {
		if m.onSep(e) {
			m.drag = nil
			m.sepDrag = &sepDragState{startPct: m.sidePct}
			m.sepHover = true
			return m, nil
		}
		m.sepHover = false
	}
	if e.Button == tea.MouseButtonRight {
		if e.Action == tea.MouseActionRelease {
			return m.rightClick(e), nil
		}
		return m, nil
	}
	return m.handleMouseBase(e), nil
}

func (m Model) handleMouseBase(e tea.MouseMsg) Model {
	if isClick(e) && inZone(m.helpBtnID(), e) {
		m.helpOpen = true
		return m
	}
	if isClick(e) {
		switch {
		case inZone(m.searchClearID(), e) && m.search != nil:
			return m.exitSearch(true)
		case inZone(m.searchBoxID(), e):
			return m.focusSearch()
		case m.search != nil && m.search.focused:
			s := *m.search // clicking outside the box takes the focus away from it
			s.focused = false
			m.search = &s
		}
	}
	switch e.Button {
	case tea.MouseButtonWheelUp:
		return m.scroll(e, -wheelStep)
	case tea.MouseButtonWheelDown:
		return m.scroll(e, wheelStep)
	case tea.MouseButtonLeft:
		switch e.Action {
		case tea.MouseActionPress:
			return m.dragPress(e)
		case tea.MouseActionMotion:
			return m.dragMotion(e)
		}
		// button released: if there was a drag, the selection is already done
		if m.drag != nil && m.drag.moved {
			m.drag = nil
			return m
		}
		m.drag = nil
	default:
		return m
	}

	// breadcrumb: only the segments rendered right now
	cs := Crumbs(m.dir)
	for i := crumbStart(cs, m.crumbAvail()); i < len(cs); i++ {
		if !inZone(m.crumbID(i), e) {
			continue
		}
		if cs[i].Path == m.dir {
			return m
		}
		focus := ""
		if rel, err := filepath.Rel(cs[i].Path, m.dir); err == nil {
			focus = strings.Split(rel, string(filepath.Separator))[0]
		}
		return m.navigate(cs[i].Path, focus, false)
	}

	h := m.paneRows()
	// sidebar (pinned + tree)
	if m.sideWidth() > 0 {
		for slot := 0; slot < min(h, m.sideLen()-m.toffset); slot++ {
			idx := m.toffset + slot
			r, ok := m.sideRowAt(idx)
			if !ok {
				continue
			}
			if inZone(m.treeArrowID(slot), e) {
				m.focus = paneTree
				m.lastClick = ""
				return m.treeToggle(idx)
			}
			if inZone(m.treeRowID(slot), e) {
				m.focus = paneTree
				switch r.kind {
				case sidePinHeader:
					m.tcursor = idx
					m.lastClick = ""
					return m.togglePinsCollapsed()
				case sidePin:
					m.lastClick = ""
					return m.openPin(r.pinIdx)
				case sideTree:
					key := "t" + r.node.Path
					if m.isDouble(key) {
						m.lastClick = ""
						return m.treeToggle(idx)
					}
					m = m.treeSelect(idx)
					m.remember(key)
					return m
				}
			}
		}
	}
	// contents
	for slot := 0; slot < min(h, len(m.entries)-m.offset); slot++ {
		if !inZone(m.rowID(slot), e) {
			continue
		}
		m.focus = paneList
		idx := m.offset + slot
		key := "r" + m.dir + "\x00" + m.entries[idx].Name
		switch {
		case e.Ctrl: // Ctrl+click marks/unmarks
			m = m.toggleMark(idx)
			m.cursor = idx
			m.lastClick = ""
			m.fix()
			return m
		case e.Shift: // Shift+click marks the range
			m = m.markRange(idx)
			m.cursor = idx
			m.lastClick = ""
			m.fix()
			return m
		}
		if m.isDouble(key) {
			m.lastClick = ""
			m.cursor = idx
			return m.activate(idx)
		}
		// single click: like Windows, clears the previous selection
		m = m.clearMarks()
		m.cursor = idx
		m.anchor = idx
		m.remember(key)
		m.fix()
		return m
	}
	// clicking the empty area of the list clears the selection
	if _, ok := m.listRowAt(e); ok {
		m = m.clearMarks()
	}
	return m
}

// scroll scrolls the pane under the mouse, dragging the cursor into the visible area.
func (m Model) scroll(e tea.MouseMsg, delta int) Model {
	h := m.paneRows()
	m.lastClick = ""
	if m.overTree(e) {
		m.toffset = min(max(m.toffset+delta, 0), max(m.sideLen()-h, 0))
		return m
	}
	m.offset = min(max(m.offset+delta, 0), max(len(m.entries)-h, 0))
	m.cursor = min(max(m.cursor, m.offset), m.offset+h-1)
	m.fix()
	return m
}

// ---------- rendering ----------

const crumbSep = " › "

func (m Model) fileMenuBtnID() string { return m.prefix + "filebtn" }
func (m Model) updateBadgeID() string { return m.prefix + "updbadge" }

func (m Model) renderTopBar() string {
	btnStyle := topMenuBtn
	if m.menu != nil && m.fileMenuOpen {
		btnStyle = topMenuBtnOpen
	}
	left := ui.Title.Render(appName) + " " + zone.Mark(m.fileMenuBtnID(), btnStyle.Render(i18n.T("menu.file")+" ▾"))
	right := ""
	if m.updateTag != "" {
		right = zone.Mark(m.updateBadgeID(), updateBadgeStyle.Render("↑ "+ui.Sanitize(m.updateTag)))
	}
	gap := m.layoutW() - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		if right == "" {
			return ansi.Truncate(left, m.layoutW(), "")
		}
		return ansi.Truncate(left+" "+right, m.layoutW(), "")
	}
	return left + strings.Repeat(" ", gap) + right
}

func (m Model) crumbAvail() int {
	return max(m.layoutW()-m.histBtnsWidth()-2-m.searchBoxWidth()-1, 1)
}

// crumbStart returns the index of the first segment that fits in avail columns
// (the leading ones become "…"). The last one always shows.
func crumbStart(cs []Crumb, avail int) int {
	w := 0
	for i := len(cs) - 1; i >= 0; i-- {
		w += lipgloss.Width(ui.Sanitize(cs[i].Label))
		if i < len(cs)-1 {
			w += lipgloss.Width(crumbSep)
		}
		ell := 0
		if i > 0 {
			ell = lipgloss.Width("…" + crumbSep)
		}
		if w+ell > avail {
			if i == len(cs)-1 {
				return i
			}
			return i + 1
		}
	}
	return 0
}

func (m Model) renderHeader() string {
	avail := m.crumbAvail()
	if m.nav.addr != nil {
		return m.renderAddrHeader(avail)
	}
	cs := Crumbs(m.dir)
	start := crumbStart(cs, avail)
	var b strings.Builder
	used := 0
	if start > 0 {
		b.WriteString(addrSepStyle.Render("…" + crumbSep))
		used += lipgloss.Width("…" + crumbSep)
	}
	for i := start; i < len(cs); i++ {
		if i > start {
			b.WriteString(addrSepStyle.Render(crumbSep))
			used += lipgloss.Width(crumbSep)
		}
		label := ui.Truncate(ui.Sanitize(cs[i].Label), avail-used)
		used += lipgloss.Width(label)
		st := addrCrumbStyle
		if i == len(cs)-1 {
			st = addrCrumbLast
		}
		if label != "" {
			b.WriteString(zone.Mark(m.crumbID(i), st.Render(label)))
		}
	}
	left := m.renderHistBtns()
	box := m.renderSearchBox()
	barW := max(m.layoutW()-lipgloss.Width(left)-lipgloss.Width(box)-1, 1)
	gap := max(barW-1-used, 1)
	// the shaded bar and its empty area open the editable address bar (like Windows)
	bar := addrBarStyle.Render(" ") + b.String() + zone.Mark(m.addrAreaID(), addrBarStyle.Render(strings.Repeat(" ", gap)))
	return ansi.Truncate(left+bar+" "+box, m.layoutW(), "")
}

func padRight(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return s + strings.Repeat(" ", d)
	}
	return s
}

func padLeft(s string, w int) string {
	if d := w - lipgloss.Width(s); d > 0 {
		return strings.Repeat(" ", d) + s
	}
	return s
}

// selStyle returns the selected-item style depending on whether the pane has focus.
func (m Model) selStyle(p pane) lipgloss.Style {
	if m.focus == p {
		return ui.Selected
	}
	return dimSelected
}

// markedStyle returns the multi-selected row style depending on whether the pane has focus.
func (m Model) markedStyle(p pane) lipgloss.Style {
	if m.focus == p {
		return markedRow
	}
	return dimMarked
}

// treeCell renders sidebar row slot (pinned section or folder tree) with width w.
func (m Model) treeCell(slot, w int) string {
	idx := m.toffset + slot
	r, ok := m.sideRowAt(idx)
	if !ok {
		return strings.Repeat(" ", w)
	}
	switch r.kind {
	case sidePinHeader:
		return m.renderPinHeader(slot, idx, w)
	case sidePin:
		return m.renderPinRow(slot, idx, r.pinIdx, w)
	case sidePinSep:
		return renderPinSep(w)
	}
	n := r.node
	arrow := "▸ "
	switch {
	case n.Expanded && n.Loaded && !m.tree.hasVisibleChildren(n, m.dir):
		arrow = "  "
	case n.Expanded:
		arrow = "▾ "
	}
	// capped indentation so deep names stay readable
	depth := min(n.Depth, max((w-8)/2, 0))
	indent := " " + strings.Repeat("  ", depth)
	name := ui.Sanitize(n.Name)
	if n.Err != nil {
		name += " ⚠"
	}
	name = ui.Truncate(name, max(w-lipgloss.Width(indent)-lipgloss.Width(arrow), 0))
	plain := indent + arrow + name

	pad := strings.Repeat(" ", max(w-lipgloss.Width(plain), 0))
	ist, nst := iconStyle, crumbStyle
	lead := indent
	if n.Path == m.dir {
		nst = crumbLast
	}
	if idx == m.tcursor {
		sel := m.selStyle(paneTree)
		ist, nst = sel, sel
		lead = sel.Render(indent)
	}
	return lead + zone.Mark(m.treeArrowID(slot), ist.Render(arrow)) +
		zone.Mark(m.treeRowID(slot), nst.Render(name+pad))
}

// listCols returns the column widths (name, size, date) for width w.
func listCols(w int) (name, size, date int) {
	switch {
	case w >= 50:
		dc := dateCol()
		return w - sizeCol - dc - 1, sizeCol, dc
	case w >= 30:
		return w - sizeCol - 1, sizeCol, 0
	default:
		return w - 1, 0, 0
	}
}

// listHeader: column titles; each title is clickable and sorts the list.
func (m Model) listHeader(w int) string {
	nw, sw, dw := listCols(w)
	lw := 0
	st := paneTitle
	if m.focus == paneList {
		st = paneTitleOn
	}
	if m.searching() {
		nw, lw, sw, dw = searchCols(w)
	}
	col := func(c sortKey, text string, width int, right bool) string {
		text += m.sortMark(c)
		var s string
		if right {
			s = padLeft(ui.Truncate(text, width), width)
		} else {
			s = padRight(ui.Truncate(text, width), width)
		}
		return zone.Mark(m.sortID(c), st.Render(s))
	}
	s := col(sortName, " "+i18n.T("list.name"), nw, false)
	used := nw
	if lw > 0 {
		s += col(sortLoc, " "+i18n.T("list.folder"), lw, false)
		used += lw
	}
	if sw > 0 {
		s += col(sortSize, i18n.T("list.size"), sw, true)
		used += sw
	}
	if dw > 0 {
		s += st.Render("  ") + col(sortDate, i18n.T("list.modified"), dw-2, false)
		used += dw
	}
	return s + st.Render(strings.Repeat(" ", max(w-used, 0)))
}

func (m Model) listCell(slot, w int) string {
	idx := m.offset + slot
	if idx >= len(m.entries) {
		if idx == 0 && m.searching() {
			msg := " " + i18n.T("search.no_match_list")
			if m.search.running {
				msg = " " + i18n.T("search.searching_list")
			}
			return infoStyle.Render(padRight(ui.Truncate(msg, w), w))
		}
		if idx == 0 {
			return infoStyle.Render(padRight(ui.Truncate(" "+i18n.T("list.empty"), w), w))
		}
		return strings.Repeat(" ", w)
	}
	e := m.entries[idx]
	nw, sw, dw := listCols(w)
	loc, lw := "", 0
	if m.searching() { // results: name without the folder + "Folder" column
		nw, lw, sw, dw = searchCols(w)
		loc = filepath.Dir(e.Name)
		if loc == "." {
			loc = i18n.T("search.in_this_folder")
		}
	}

	icon := "  "
	switch {
	case e.Parent:
		icon = "↰ "
	case e.IsDir:
		icon = "▸ "
	}
	name := ui.Sanitize(e.Name)
	if m.searching() {
		name = ui.Sanitize(filepath.Base(e.Name))
	}
	if e.IsDir && !e.Parent {
		name += "/"
	}
	switch {
	case e.Broken:
		name += " " + i18n.T("list.broken_link")
	case e.Link:
		name += " →"
	}
	name = ui.Truncate(name, max(nw-1-lipgloss.Width(icon), 0))

	size, date := "", ""
	if !e.Parent && e.infoLoaded {
		if !e.IsDir && !e.Broken {
			size = HumanSize(e.Size)
		}
		if e.IsDir {
			size = m.folderSizeText(e)
		}
		if !e.ModTime.IsZero() {
			date = fmtListDate(e.ModTime)
		}
	}
	cols := ""
	if lw > 0 {
		cols += padRight(ui.Truncate(" "+ui.Sanitize(loc), lw), lw)
	}
	if sw > 0 {
		cols += padLeft(size, sw)
	}
	if dw > 0 {
		cols += "  " + padRight(date, dw-2)
	}

	marked := m.isMarked(e.Name) && !e.Parent
	lead := " "
	if marked {
		lead = "✓"
	}
	var line string
	switch {
	case idx == m.cursor:
		line = m.selStyle(paneList).Render(padRight(padRight(lead+icon+name, nw)+cols, w))
	case marked:
		st := m.markedStyle(paneList)
		if m.isCut(e.Name) {
			st = st.Italic(true)
		}
		line = st.Render(padRight(padRight(lead+icon+name, nw)+cols, w))
	default:
		var ns string
		switch {
		case m.isCut(e.Name):
			ns = cutStyle.Render(name)
		case e.Broken:
			ns = brokenStyle.Render(name)
		case e.IsDir:
			ns = dirStyle.Render(name)
		default:
			ns = fileStyle.Render(name)
		}
		left := markStyle.Render(lead) + iconStyle.Render(icon) + ns
		line = padRight(left, nw) + infoStyle.Render(cols)
		line = padRight(line, w)
	}
	return zone.Mark(m.rowID(slot), line)
}

func (m Model) renderStatus(w int) string {
	if m.op != nil {
		return markStyle.Render(ui.Truncate(" "+i18n.T("status.op_cancel_hint", "text", m.op.text), w))
	}
	if m.msg != "" {
		st := infoStyle
		if m.msgErr {
			st = ui.ErrStyle
		}
		return st.Render(ui.Truncate(" "+m.msg, w))
	}
	if m.searching() {
		return infoStyle.Render(ui.Truncate(" "+m.searchStatus(), w))
	}
	dirs, files := 0, 0
	for _, e := range m.entries {
		switch {
		case e.Parent:
		case e.IsDir:
			dirs++
		default:
			files++
		}
	}
	s := " " + i18n.T("status.counts", "folders", i18n.N("core.n_folders", dirs), "files", i18n.N("core.n_files", files))
	if m.showHidden {
		s += " · " + i18n.T("status.hidden_shown")
	}
	if m.clip != nil {
		key := "status.clipboard_copied"
		if m.clip.mode == fileops.Move {
			key = "status.clipboard_cut"
		}
		s += " · " + i18n.N(key, len(m.clip.paths))
	}
	return infoStyle.Render(ui.Truncate(s, w))
}

// View renders the screen (without zone.Scan — done by the app).
func (m Model) View() string {
	W, h := m.layoutW(), m.paneRows()
	sw, lw := m.sideWidth(), m.listWidth()
	sep := sepStyle.Render("│")
	if m.sepDrag != nil {
		sep = sepDragStyle.Render("┃")
	} else if m.sepHover {
		sep = sepHoverStyle.Render("│")
	}

	lines := make([]string, 0, h+5)
	lines = append(lines, m.renderTopBar(), m.renderHeader())

	// pane titles
	if sw > 0 {
		st := paneTitle
		if m.focus == paneTree {
			st = paneTitleOn
		}
		lines = append(lines, st.Render(padRight(ui.Truncate(" "+i18n.T("tree.title"), sw), sw))+sep+m.listHeader(lw))
	} else {
		lines = append(lines, m.listHeader(lw))
	}

	for slot := 0; slot < h; slot++ {
		right := m.listCell(slot, lw)
		if sw > 0 {
			lines = append(lines, m.treeCell(slot, sw)+sep+right)
		} else {
			lines = append(lines, right)
		}
	}
	lines = append(lines, m.renderStatus(W), m.renderDetails(W))
	out := strings.Join(lines, "\n")
	if m.drag != nil && m.drag.moved {
		out = m.drawBand(out)
	}
	switch {
	case m.confirm != nil:
		out = m.overlayCentered(out, m.confirmView())
	case m.modal != nil:
		out = m.overlayCentered(out, m.modal.modalView(m))
	case m.menu != nil:
		out = m.overlayMenu(out)
	case m.newFile != nil:
		out = m.overlayCentered(out, m.newFileView())
		if m.newFile.ask {
			out = m.overlayCentered(out, m.askView())
		}
	case m.rename != nil:
		out = m.overlayCentered(out, m.renameView())
	case m.props != nil:
		out = m.overlayCentered(out, m.propsView())
	}
	if m.helpOpen {
		out = m.overlayHelp(out)
	}

	// terminal smaller than the minimum layout: clip so the screen doesn't overflow
	if m.width > 0 && m.height > 0 && (m.width < minWidth || m.height < minHeight) {
		out = lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(out)
	}
	return out
}

// errText is the status-bar text for an error ("Error: …").
func errText(err error) string {
	return i18n.T("status.error", "err", ui.Sanitize(err.Error()))
}

// plural formats n with the singular or plural word. Prefer i18n.N for UI
// text; kept for callers in other files.
func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
