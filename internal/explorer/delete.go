package explorer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// confirmState: Yes/No question with "No" focused by default.
type confirmState struct {
	title string
	body  []string
	yes   bool // focused button (false = "No")
	onYes menuAction
	onNo  menuAction
}

func (m Model) confirmYesID() string { return m.prefix + "cf:yes" }
func (m Model) confirmNoID() string  { return m.prefix + "cf:no" }

func (m Model) confirmAnswer(yes bool) (Model, tea.Cmd) {
	c := m.confirm
	m.confirm = nil
	if yes {
		return c.onYes(m)
	}
	if c.onNo != nil {
		return c.onNo(m)
	}
	return m, nil
}

func (m Model) confirmKey(k tea.KeyMsg) (Model, tea.Cmd) {
	switch k.String() {
	case "s", "S", "y", "Y": // "s" = "sim" (Portuguese for yes)
		return m.confirmAnswer(true)
	case "n", "N", "esc":
		return m.confirmAnswer(false)
	case "enter", " ":
		return m.confirmAnswer(m.confirm.yes)
	case "left", "right", "tab", "shift+tab", "h", "l":
		c := *m.confirm
		c.yes = !c.yes
		m.confirm = &c
	}
	return m, nil
}

func (m Model) confirmMouse(e tea.MouseMsg) (Model, tea.Cmd) {
	if !isClick(e) {
		return m, nil
	}
	switch {
	case inZone(m.confirmYesID(), e):
		return m.confirmAnswer(true)
	case inZone(m.confirmNoID(), e):
		return m.confirmAnswer(false)
	}
	return m, nil
}

func (m Model) confirmView() string {
	c := m.confirm
	w := min(max(m.layoutW()-12, 20), 56)
	yes, no := btnNeutral, btnNeutral
	if c.yes {
		yes = ui.Button
	} else {
		no = ui.Button
	}
	rows := []string{lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render(c.title), ""}
	for _, b := range c.body {
		rows = append(rows, lipgloss.NewStyle().Width(w).Render(b))
	}
	rows = append(rows, "", lipgloss.PlaceHorizontal(w, lipgloss.Right,
		zone.Mark(m.confirmYesID(), yes.Render(i18n.T("dialog.yes")))+"  "+zone.Mark(m.confirmNoID(), no.Render(i18n.T("dialog.no")))))
	return warnStyle.Render(strings.Join(rows, "\n"))
}

// ---------- delete ----------

// deleteDoneMsg: end of the background delete.
type deleteDoneMsg struct {
	paths  []string
	errs   []error
	cursor int // cursor position before deleting
}

// askDelete asks before permanently deleting paths (Shift+Delete or "Delete
// permanently"; the plain "Move to Trash" sends them to the Trash).
func (m Model) askDelete(paths []string) Model {
	if len(paths) == 0 {
		return m
	}
	if m.deleting {
		m.msg, m.msgErr = i18n.T("status.delete_busy"), false
		return m
	}
	var body []string
	if len(paths) == 1 {
		name := sanitizedBase(paths[0])
		if fi, err := os.Lstat(paths[0]); err == nil && fi.IsDir() {
			body = append(body, i18n.T("dialog.delete_folder_question"), "", "  "+name,
				"", i18n.T("dialog.delete_folder_contents"))
		} else {
			body = append(body, i18n.T("dialog.delete_file_question"), "", "  "+name)
		}
	} else {
		body = append(body, i18n.N("dialog.delete_items_question", len(paths)))
	}
	body = append(body, "", i18n.T("dialog.cannot_undo"))
	targets := append([]string(nil), paths...)
	m.confirm = &confirmState{
		title: "⚠ " + i18n.T("dialog.delete_title"),
		body:  body,
		onYes: func(m Model) (Model, tea.Cmd) { return m.startDelete(targets) },
	}
	return m
}

// deleteCursor: Shift+Delete on the list (marked items or the item under the cursor).
func (m Model) deleteCursor() Model {
	if m.focus != paneList {
		return m
	}
	return m.askDelete(m.targets())
}

func (m Model) startDelete(paths []string) (Model, tea.Cmd) {
	m.deleting = true
	m.msg, m.msgErr = i18n.N("status.deleting", len(paths)), false
	cursor := m.cursor
	return m, func() tea.Msg {
		var errs []error
		for _, p := range paths {
			// RemoveAll doesn't follow links: a symlink is removed, its target isn't
			if err := os.RemoveAll(p); err != nil {
				var pe *os.PathError
				if errors.As(err, &pe) {
					err = pe.Err
				}
				errs = append(errs, errors.New(filepath.Base(p)+": "+err.Error()))
			}
		}
		return deleteDoneMsg{paths: paths, errs: errs, cursor: cursor}
	}
}

func (m Model) handleDeleteDone(r deleteDoneMsg) Model {
	m.deleting = false
	m = m.pruneClip()
	m.tree.Reload()
	m = m.refreshList("")
	m.cursor = r.cursor
	m.fix()
	n := len(r.paths) - len(r.errs)
	if len(r.errs) > 0 {
		m.msg = i18n.N("status.deleted", n) + " · " + errorsText(len(r.errs), r.errs[0])
		m.msgErr = true
	} else {
		m.msg, m.msgErr = i18n.N("status.deleted", n), false
	}
	return m
}

// pruneClip removes from the clipboard what no longer exists.
func (m Model) pruneClip() Model {
	if m.clip == nil {
		return m
	}
	var keep []string
	for _, p := range m.clip.paths {
		if _, err := os.Lstat(p); err == nil {
			keep = append(keep, p)
		}
	}
	if len(keep) == 0 {
		m.clip = nil
	} else if len(keep) != len(m.clip.paths) {
		m.clip = &clipboard{mode: m.clip.mode, paths: keep}
	}
	return m
}
