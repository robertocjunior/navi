package explorer

// "sys" extension — system integration: open a terminal / the file manager /
// VS Code. This file belongs to the sys group: state in sysState, hooks below.
// The implementation is in sys_open.go.

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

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
	if code, mods, ok := csiKey(msg); ok && m.isBaseInputActive() {
		// Ctrl+Shift+C (CSI u or xterm modifyOtherKeys), upper or lower case
		if (code == 'c' || code == 'C') && mods-1 == 5 {
			nm, cmd := m.copyPathShortcut()
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// csiKey decodes the unknown CSI sequences Bubble Tea reports for terminals
// that use the CSI-u ("ESC [ code ; mods u") or xterm modifyOtherKeys
// ("ESC [ 27 ; mods ; code ~") encodings. The message's String() lists the
// sequence bytes in decimal, e.g. "?CSI[52 52 59 53 117]?" for "44;5u".
func csiKey(msg tea.Msg) (code, mods int, ok bool) {
	// Only genuine unknown-CSI messages: pasted text arrives as a tea.KeyMsg
	// whose String() could spell the same characters.
	if _, isKey := msg.(tea.KeyMsg); isKey {
		return 0, 0, false
	}
	st, isStr := msg.(fmt.Stringer)
	if !isStr {
		return 0, 0, false
	}
	str := st.String()
	if !strings.HasPrefix(str, "?CSI[") || !strings.HasSuffix(str, "]?") {
		return 0, 0, false
	}
	var seq []byte
	for _, f := range strings.Fields(str[len("?CSI[") : len(str)-2]) {
		n, err := strconv.Atoi(f)
		if err != nil || n < 0 || n > 255 {
			return 0, 0, false
		}
		seq = append(seq, byte(n))
	}
	if len(seq) < 2 {
		return 0, 0, false
	}
	final := seq[len(seq)-1]
	params := strings.Split(string(seq[:len(seq)-1]), ";")
	num := func(p string) (int, bool) {
		if i := strings.IndexByte(p, ':'); i >= 0 {
			p = p[:i]
		}
		n, err := strconv.Atoi(p)
		return n, err == nil
	}
	switch {
	case final == 'u' && len(params) >= 2:
		c, ok1 := num(params[0])
		md, ok2 := num(params[1])
		return c, md, ok1 && ok2
	case final == '~' && len(params) == 3 && params[0] == "27":
		md, ok1 := num(params[1])
		c, ok2 := num(params[2])
		return c, md, ok1 && ok2
	}
	return 0, 0, false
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
