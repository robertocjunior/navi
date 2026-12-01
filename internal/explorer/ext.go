package explorer

// Extension points: each feature group lives in its own files (nav_*.go,
// ops_*.go, sys_*.go, arch_*.go) and hooks into the explorer here.

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/i18n"
)

// modal is a generic modal window (paste conflict, compress, permissions…).
// Only one is open at a time (Model.modal); the explorer draws it centered.
type modal interface {
	modalKey(m Model, k tea.KeyMsg) (Model, tea.Cmd)
	modalMouse(m Model, e tea.MouseMsg) (Model, tea.Cmd)
	modalView(m Model) string
}

type keyHook func(Model, tea.KeyMsg) (Model, tea.Cmd, bool)
type mouseHook func(Model, tea.MouseMsg) (Model, tea.Cmd, bool)
type msgHook func(Model, tea.Msg) (Model, tea.Cmd, bool)

// extKey: keys, after the modal windows/search box/help and before the global
// keys. ok=true consumes the key.
func (m Model) extKey(k tea.KeyMsg) (Model, tea.Cmd, bool) {
	for _, h := range []keyHook{navKeyHook, opsKeyHook, sysKeyHook, archKeyHook} {
		if nm, cmd, ok := h(m, k); ok {
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// extMouse: mouse, after the modal windows and before the default handling.
func (m Model) extMouse(e tea.MouseMsg) (Model, tea.Cmd, bool) {
	for _, h := range []mouseHook{navMouseHook, opsMouseHook, sysMouseHook, archMouseHook} {
		if nm, cmd, ok := h(m, e); ok {
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// extMsg: the extensions' own messages (async results etc.).
func (m Model) extMsg(msg tea.Msg) (Model, tea.Cmd, bool) {
	for _, h := range []msgHook{navMsgHook, opsMsgHook, sysMsgHook, archMsgHook} {
		if nm, cmd, ok := h(m, msg); ok {
			return nm, cmd, true
		}
	}
	return m, nil, false
}

// group appends items preceded by a separator (if there are any items).
func group(items, add []menuItemDef) []menuItemDef {
	if len(add) == 0 {
		return items
	}
	return append(append(items, menuItemDef{sep: true}), add...)
}

// allHelpLines: base help + the lines of each extension.
func allHelpLines() [][2]string {
	out := helpLines()
	// extension help lines hold i18n keys; literal key names such as "Ctrl+L"
	// are not catalog keys and come back unchanged from i18n.T
	for _, h := range [][][2]string{navHelp, opsHelp, sysHelp, archHelp} {
		for _, l := range h {
			out = append(out, [2]string{i18n.T(l[0]), i18n.T(l[1])})
		}
	}
	return out
}
