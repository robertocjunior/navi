package explorer

// Trash: "Delete" (the Delete key) moves items to the Trash without asking,
// as in Windows 10/11 (unless the confirm_trash setting is on); Ctrl+Z
// restores them.

import (
	"errors"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/trash"
	"github.com/robertocjunior/navi/internal/ui"
)

// opsTrash: Trash injection point (tests use temporary folders).
var opsTrash = trash.Default()

// trashDoneMsg: end of a move to the Trash.
type trashDoneMsg struct {
	items  []trash.Item
	errs   []error
	cursor int
}

// opsErrText returns the user-facing text of an error from fileops/trash,
// translating the known sentinel errors (the rest are system messages).
func opsErrText(err error) string {
	switch {
	case errors.Is(err, fileops.ErrIntoItself):
		return i18n.T("ops.err.into_itself")
	case errors.Is(err, trash.ErrNoTrash):
		return i18n.T("ops.err.no_trash")
	case errors.Is(err, trash.ErrIsTrash):
		return i18n.T("ops.err.is_trash")
	case errors.Is(err, trash.ErrNotInTrash):
		return i18n.T("ops.err.not_in_trash")
	}
	var pe *os.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return err.Error()
}

func trashRun(paths []string, cursor int) trashDoneMsg {
	r := trashDoneMsg{cursor: cursor}
	for _, p := range paths {
		it, err := opsTrash.Put(p)
		if err != nil {
			r.errs = append(r.errs, errors.New(filepath.Base(p)+": "+opsErrText(err)))
			continue
		}
		r.items = append(r.items, it)
	}
	return r
}

// trashPaths moves paths to the Trash, asking first when the confirm_trash
// setting is on ("No" focused).
func (m Model) trashPaths(paths []string) (Model, tea.Cmd) {
	if len(paths) == 0 {
		return m, nil
	}
	if m.deleting || m.ops.undoing {
		m.msg, m.msgErr = i18n.T("ops.trash.busy"), false
		return m, nil
	}
	if !config.Get().ConfirmTrash {
		return m.trashNow(paths)
	}
	var body []string
	if len(paths) == 1 {
		q := i18n.T("ops.trash.confirm_file")
		if fi, err := os.Lstat(paths[0]); err == nil && fi.IsDir() {
			q = i18n.T("ops.trash.confirm_folder")
		}
		body = append(body, q, "", "  "+sanitizedBase(paths[0]))
	} else {
		body = append(body, i18n.N("ops.trash.confirm_many", len(paths)))
	}
	body = append(body, "", i18n.T("ops.trash.confirm_note"))
	targets := append([]string(nil), paths...)
	m.confirm = &confirmState{
		title: i18n.T("ops.trash.confirm_title"),
		body:  body,
		onYes: func(m Model) (Model, tea.Cmd) { return m.trashNow(targets) },
	}
	return m, nil
}

// trashNow moves paths to the Trash. When everything is a rename (same volume
// as the Trash) it is done right away; otherwise (copy across volumes) in the
// background.
func (m Model) trashNow(paths []string) (Model, tea.Cmd) {
	if m.deleting || m.ops.undoing {
		m.msg, m.msgErr = i18n.T("ops.trash.busy"), false
		return m, nil
	}
	cursor := m.cursor
	fast := true
	for _, p := range paths {
		if !opsTrash.Fast(p) {
			fast = false
			break
		}
	}
	if fast {
		return m.handleTrashDone(trashRun(paths, cursor)), nil
	}
	m.deleting = true
	m.msg, m.msgErr = i18n.N("ops.trash.moving", len(paths)), false
	targets := append([]string(nil), paths...)
	return m, func() tea.Msg { return trashRun(targets, cursor) }
}

func (m Model) handleTrashDone(r trashDoneMsg) Model {
	m.deleting = false
	n := len(r.items)
	if n > 0 {
		m = m.record(undoEntry{kind: undoTrash, verb: "Delete", what: i18n.N("ops.items", n), trashed: r.items})
	}
	m = m.pruneClip()
	m.tree.Reload()
	m = m.refreshList("")
	m.cursor = r.cursor
	m.fix()
	s := i18n.N("ops.trash.done", n)
	if len(r.errs) > 0 {
		m.msg = s + " · " + i18n.N("ops.errors", len(r.errs), "error", ui.Sanitize(r.errs[0].Error()))
		m.msgErr = true
	} else {
		m.msg, m.msgErr = i18n.T("ops.trash.undo_hint", "message", s), false
	}
	return m
}
