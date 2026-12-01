package explorer

// "sys" extension — system integration: open a terminal / the file manager /
// VS Code. This file belongs to the sys group: state in sysState, hooks below.
// The implementation is in sys_open.go.

import (
	"fmt"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
)

// sysState holds the group's state (field Model.sys).
type sysState struct{}

// sysHelp: extra help lines (F1). Cells are i18n keys: the help renderer must
// pass every cell through i18n.T. (Only one line: the base help fills almost a
// whole 40-line screen.)
var sysHelp = [][2]string{
	{"sys.help_key", "sys.help_desc"},
	{"sys.help_copy_key", "sys.help_copy_desc"},
}

func sysKeyHook(m Model, k tea.KeyMsg) (Model, tea.Cmd, bool) {
	switch k.String() {
	case "ctrl+shift+c", "alt+c":
		nm, cmd := m.copyPathShortcut()
		return nm, cmd, true
	}
	return m, nil, false
}

func sysMouseHook(m Model, e tea.MouseMsg) (Model, tea.Cmd, bool) { return m, nil, false }

func sysMsgHook(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	switch r := msg.(type) {
	case sysLaunchedMsg:
		return m.handleSysLaunched(r), nil, true
	case sysShellDoneMsg:
		return m.handleSysShellDone(r), nil, true
	case sysPathCopiedMsg:
		return m.handleSysPathCopied(r), nil, true
	}
	if s, ok := msg.(fmt.Stringer); ok && m.isBaseInputActive() {
		switch s.String() {
		case "?CSI[67 59 54 117]?", "?CSI[99 59 54 117]?", "?CSI[50 55 59 54 59 54 55 126]?", "?CSI[50 55 59 54 59 57 57 126]?":
			nm, cmd := m.copyPathShortcut()
			return nm, cmd, true
		}
	}
	return m, nil, false
}

func (m Model) isBaseInputActive() bool {
	return m.confirm == nil && m.modal == nil && m.newFile == nil &&
		m.rename == nil && m.props == nil && m.menu == nil && !m.helpOpen &&
		m.nav.addr == nil && (m.search == nil || !m.search.focused)
}

// sysFolderMenu: group in the current folder's menu (right-click on an empty area).
func (m Model) sysFolderMenu() []menuItemDef { return m.sysMenu(m.dir, true, []string{m.dir}) }

// sysItemMenu: group in the item menu (idx = clicked item; targets = affected items).
func (m Model) sysItemMenu(idx int, targets []string) []menuItemDef {
	if idx < 0 || idx >= len(m.entries) || m.entries[idx].Parent {
		return nil
	}
	e := m.entries[idx]
	return m.sysMenu(filepath.Join(m.dir, e.Name), e.IsDir, targets)
}
