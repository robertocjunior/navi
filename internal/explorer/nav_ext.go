package explorer

// "nav" extension — navigation: back/forward, sort by column, type-ahead,
// address bar, folder sizes. This file belongs to the nav group: state lives
// in navState, hooks below.

import (
	"context"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
)

// navState holds the group's state (field Model.nav).
type navState struct {
	// history (Back / Forward)
	back, fwd []navPlace

	// list sort order; until the user clicks a column title (sortSet), it
	// follows the sort_by / sort_desc settings
	sortBy   sortKey
	sortDesc bool
	sortSet  bool

	// type-ahead (jump to an item by typing its name)
	ta   string
	taAt time.Time

	// editable address bar (nil = shows the clickable path)
	addr *addrState

	// total size of the subfolders (sort by Size)
	dsizes    map[string]int64 // subfolder name → bytes (-1 = not computed)
	dsStale   bool             // needs to be (re)computed
	dsID      int64
	dsRunning bool
	dsCancel  context.CancelFunc
	dsCh      chan tea.Msg

	// pinned folders in the sidebar
	pins          []string
	pinsPath      string
	pinsCollapsed bool
}

// navHelp: extra help lines (F1). Cells are i18n keys; literal key names
// such as "Ctrl+L" are not catalog keys, so i18n.T returns them unchanged.
// The help renderer must pass every cell through i18n.T.
var navHelp = [][2]string{
	{"", "nav.help.section"},
	{"Alt+←  Alt+→", "nav.help.history"},
	{"Alt+↑", "nav.help.up"},
	{"Ctrl+L", "nav.help.address"},
	{"nav.help.address_key", "nav.help.address_keys"},
	{"Ctrl+D", "nav.help.pin"},
	{"nav.help.type_ahead_key", "nav.help.type_ahead"},
	{"nav.help.sort_key", "nav.help.sort"},
	{"nav.help.size_key", "nav.help.size"},
}

func navKeyHook(m Model, k tea.KeyMsg) (Model, tea.Cmd, bool) {
	switch k.String() {
	case "alt+left":
		return m.goBack(), nil, true
	case "alt+right":
		return m.goForward(), nil, true
	case "alt+up":
		return m.goUp(), nil, true
	case "ctrl+l":
		return m.openAddr(), nil, true
	case "ctrl+d":
		return m.pinShortcut(), nil, true
	}
	if m.focus == paneList && config.Get().TypeAhead {
		if nm, ok := m.typeAhead(k); ok {
			return nm, nil, true
		}
	}
	return m, nil, false
}

func navMouseHook(m Model, e tea.MouseMsg) (Model, tea.Cmd, bool) {
	if e.Action == tea.MouseActionPress {
		switch e.Button {
		case tea.MouseButtonBackward:
			return m.goBack(), nil, true
		case tea.MouseButtonForward:
			return m.goForward(), nil, true
		}
	}
	if !isClick(e) {
		return m, nil, false
	}
	switch {
	case inZone(m.histBtnID("back"), e):
		return m.goBack(), nil, true
	case inZone(m.histBtnID("fwd"), e):
		return m.goForward(), nil, true
	case inZone(m.histBtnID("up"), e):
		return m.goUp(), nil, true
	case inZone(m.addrAreaID(), e):
		return m.openAddr(), nil, true
	}
	for _, c := range []sortKey{sortName, sortLoc, sortSize, sortDate} {
		if inZone(m.sortID(c), e) {
			return m.clickSort(c), nil, true
		}
	}
	return m, nil, false
}

func navMsgHook(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	if r, ok := msg.(navSizeMsg); ok {
		nm, cmd := m.handleSizeMsg(r)
		return nm, cmd, true
	}
	return m, nil, false
}
