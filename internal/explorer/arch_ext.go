package explorer

// "arch" extension — compress/extract and permission editing.
// This file belongs to the arch group: state in archState, hooks below.

import (
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/archive"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// archState holds the group's state (field Model.arch).
type archState struct {
	task *archTask // compression/extraction in progress
}

// archHelp: extra help lines (F1). Cells are i18n keys: the help renderer must
// pass every cell through i18n.T.
var archHelp = [][2]string{
	{"arch.help_compress_key", "arch.help_compress_desc"},
	{"arch.help_props_key", "arch.help_props_desc"},
}

func archKeyHook(m Model, k tea.KeyMsg) (Model, tea.Cmd, bool) {
	// Esc cancels the task; if it is already canceling, Esc goes on
	// (e.g. to cancel a paste in progress).
	if m.archBusy() && !m.arch.task.canceling && k.String() == "esc" {
		return m.cancelArch(), nil, true
	}
	return m, nil, false
}

func archMouseHook(m Model, e tea.MouseMsg) (Model, tea.Cmd, bool) { return m, nil, false }

func archMsgHook(m Model, msg tea.Msg) (Model, tea.Cmd, bool) { return m.handleArchMsg(msg) }

// archFolderMenu: group in the current folder's menu (right-click on an empty area).
func (m Model) archFolderMenu() []menuItemDef { return nil }

// archItemMenu: group in the item menu (idx = clicked item; targets = affected items).
func (m Model) archItemMenu(idx int, targets []string) []menuItemDef {
	if len(targets) == 0 {
		return nil
	}
	busy := m.archBusy()
	sel := append([]string(nil), targets...)
	items := []menuItemDef{{label: i18n.T("arch.compress_zip"), disabled: busy,
		action: func(m Model) (Model, tea.Cmd) { return m.compressPaths(sel) }}}
	if len(targets) == 1 && archive.Detect(targets[0]) != archive.None {
		path := targets[0]
		if fi, err := os.Stat(path); err == nil && fi.Mode().IsRegular() {
			folder := ui.Sanitize(archive.StemName(filepath.Base(path)))
			items = append(items,
				menuItemDef{label: i18n.T("arch.extract_here"), disabled: busy,
					action: func(m Model) (Model, tea.Cmd) { return m.extractArchive(path, false) }},
				menuItemDef{label: i18n.T("arch.extract_to", "name", ui.Truncate(folder, 40)), disabled: busy,
					action: func(m Model) (Model, tea.Cmd) { return m.extractArchive(path, true) }})
		}
	}
	return items
}
