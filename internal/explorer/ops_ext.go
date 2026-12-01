package explorer

// "ops" extension — operations: new folder, Trash, undo, paste conflicts.
// This file belongs to the ops group: state lives in opsState, hooks below.

import (
	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/i18n"
)

// opsState holds the group's state (field Model.ops).
type opsState struct {
	journal []undoEntry // undoable actions (the latest at the end)
	undoing bool        // undo in progress
}

// opsHelp: extra help lines (F1). Only 2 lines: the base help already takes
// 38 of 40 lines. Cells are i18n keys; the help renderer must pass every
// cell through i18n.T (literal key names are returned unchanged).
var opsHelp = [][2]string{
	{"ops.help.trash_key", "ops.help.trash"},
	{"ops.help.new_folder_key", "ops.help.new_folder"},
}

func opsKeyHook(m Model, k tea.KeyMsg) (Model, tea.Cmd, bool) {
	switch k.String() {
	case "f7":
		return m.openNewFolder(), nil, true
	case "ctrl+z":
		nm, cmd := m.undo()
		return nm, cmd, true
	case "delete":
		if m.focus != paneList {
			return m, nil, true
		}
		nm, cmd := m.trashPaths(m.targets())
		return nm, cmd, true
	case "alt+insert", "shift+delete":
		// Shift+Delete arrives from the terminal as "\x1b[3;2~", which
		// bubbletea v1.3.10 (wrongly) reports as Alt+Insert; a real Alt+Insert
		// ("\x1b[2;3~") is not recognized by it, so there is no ambiguity.
		return m.deleteCursor(), nil, true
	}
	return m, nil, false
}

func opsMouseHook(m Model, e tea.MouseMsg) (Model, tea.Cmd, bool) { return m, nil, false }

func opsMsgHook(m Model, msg tea.Msg) (Model, tea.Cmd, bool) {
	switch r := msg.(type) {
	case trashDoneMsg:
		return m.handleTrashDone(r), nil, true
	case undoDoneMsg:
		return m.handleUndoDone(r), nil, true
	}
	return m, nil, false
}

// opsFolderNew: items right after "New file" in the folder menu.
func (m Model) opsFolderNew() []menuItemDef {
	return []menuItemDef{{label: i18n.T("ops.menu.new_folder"), shortcut: "F7", action: func(m Model) (Model, tea.Cmd) {
		return m.openNewFolder(), nil
	}}}
}

// opsFolderEdit: items right after "Paste" in the folder menu.
func (m Model) opsFolderEdit() []menuItemDef {
	if len(m.ops.journal) == 0 {
		return nil
	}
	e := m.ops.journal[len(m.ops.journal)-1]
	return []menuItemDef{{label: i18n.T("ops.menu.undo", "action", e.actionName()), shortcut: "Ctrl+Z", disabled: m.op != nil || m.ops.undoing,
		action: func(m Model) (Model, tea.Cmd) { return m.undo() }}}
}
