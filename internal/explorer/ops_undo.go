package explorer

// Undo (Ctrl+Z): journal of the latest operations, as in Windows Explorer.

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/trash"
	"github.com/robertocjunior/navi/internal/ui"
)

const undoLimit = 50

type undoKind int

const (
	undoRename undoKind = iota // pairs[0]: Src → Dst
	undoMove                   // pairs: Src → Dst; trashed: replaced items
	undoCopy                   // pairs: created Dst; trashed: replaced items
	undoTrash                  // trashed: items moved to the Trash
	undoCreate                 // pairs[0].Dst: created folder/file
)

// undoEntry is an undoable action.
type undoEntry struct {
	kind undoKind
	// verb: kept for callers; the displayed action name comes from kind
	// (see actionName), so it is translated in the current language.
	verb    string
	what    string // message complement ("2 items", "a.txt")
	pairs   []fileops.Change
	trashed []trash.Item
	// ids: identity (device/inode) of each item the undo will touch, recorded
	// right after the operation. If one of them is swapped later (e.g. for a
	// link or another file with the same name), the undo refuses instead of
	// moving/deleting something the operation did not create.
	ids map[string]os.FileInfo
}

// actionName is the translated name of the action ("Rename", "Move"…), used in
// the menu ("Undo <action>") and in messages.
func (e undoEntry) actionName() string {
	switch e.kind {
	case undoRename:
		return i18n.T("ops.action.rename")
	case undoMove:
		return i18n.T("ops.action.move")
	case undoCopy:
		return i18n.T("ops.action.copy")
	case undoTrash:
		return i18n.T("ops.action.delete")
	case undoCreate:
		if len(e.pairs) > 0 {
			if fi, ok := e.ids[e.pairs[0].Dst]; ok && fi.IsDir() {
				return i18n.T("ops.action.new_folder")
			}
			if fi, err := os.Lstat(e.pairs[0].Dst); err == nil && fi.IsDir() {
				return i18n.T("ops.action.new_folder")
			}
		}
		return i18n.T("ops.action.new_file")
	}
	return e.verb
}

// snapshot records the identity of the items the undo will touch.
func (e undoEntry) snapshot() undoEntry {
	ids := map[string]os.FileInfo{}
	add := func(p string) {
		if fi, err := os.Lstat(p); err == nil {
			ids[p] = fi
		}
	}
	for _, p := range e.pairs {
		add(p.Dst)
	}
	for _, it := range e.trashed {
		add(it.FilePath())
	}
	e.ids = ids
	return e
}

// same reports whether p is still the item recorded by snapshot (no snapshot: yes).
func (e undoEntry) same(p string) bool {
	want, ok := e.ids[p]
	if !ok {
		return true
	}
	fi, err := os.Lstat(p)
	return err == nil && fi.Mode().Type() == want.Mode().Type() && os.SameFile(fi, want)
}

func (e undoEntry) changedErr(p string) error {
	return errors.New(i18n.T("ops.undo.err_replaced", "name", sanitizedBase(p)))
}

func (e undoEntry) label() string {
	s := strings.ToLower(e.actionName())
	if e.what != "" {
		s += " " + e.what
	}
	return s
}

// record pushes an action (without sharing the slice with older model copies).
func (m Model) record(e undoEntry) Model {
	j := m.ops.journal
	if len(j) >= undoLimit {
		j = j[len(j)-undoLimit+1:]
	}
	m.ops.journal = append(append(make([]undoEntry, 0, len(j)+1), j...), e.snapshot())
	return m
}

// undoDoneMsg: end of an undo.
type undoDoneMsg struct {
	label string
	focus string // path to highlight
	err   error
}

func free(p string) bool {
	_, err := os.Lstat(p)
	return errors.Is(err, os.ErrNotExist)
}

func present(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// check verifies that the disk is still as the action left it.
func (e undoEntry) check() error {
	leaving := map[string]bool{} // paths that will be freed before restoring
	switch e.kind {
	case undoRename, undoMove:
		for _, p := range e.pairs {
			if !present(p.Dst) {
				return errors.New(i18n.T("ops.undo.err_gone", "name", sanitizedBase(p.Dst)))
			}
			if !e.same(p.Dst) {
				return e.changedErr(p.Dst)
			}
			if !free(p.Src) {
				// case-only rename on a case-insensitive file system
				a, err1 := os.Lstat(p.Src)
				b, err2 := os.Lstat(p.Dst)
				if e.kind != undoRename || err1 != nil || err2 != nil || !os.SameFile(a, b) {
					return errors.New(i18n.T("ops.undo.err_exists", "path", ui.Sanitize(p.Src)))
				}
			}
			leaving[p.Dst] = true
		}
	case undoCopy, undoCreate:
		for _, p := range e.pairs {
			if !present(p.Dst) {
				return errors.New(i18n.T("ops.undo.err_gone", "name", sanitizedBase(p.Dst)))
			}
			if !e.same(p.Dst) {
				return e.changedErr(p.Dst)
			}
			leaving[p.Dst] = true
		}
	}
	for _, it := range e.trashed {
		if !present(it.FilePath()) {
			return errors.New(i18n.T("ops.undo.err_not_in_trash", "name", sanitizedBase(it.Orig)))
		}
		if !e.same(it.FilePath()) {
			return e.changedErr(it.Orig)
		}
		if !free(it.Orig) && !leaving[it.Orig] {
			return errors.New(i18n.T("ops.undo.err_exists", "path", ui.Sanitize(it.Orig)))
		}
	}
	return nil
}

// run undoes the action (in the background). Returns the path to highlight.
func (e undoEntry) run() (string, error) {
	var errs []error
	focus := ""
	note := func(err error, p string) {
		if err != nil {
			errs = append(errs, errors.New(filepath.Base(p)+": "+opsErrText(err)))
		}
	}
	switch e.kind {
	case undoRename:
		p := e.pairs[0]
		var err error
		if !e.same(p.Dst) {
			err = e.changedErr(p.Dst)
		} else if free(p.Src) {
			err = fileops.RenameNoReplace(p.Dst, p.Src)
		} else { // case-only change (verified in check)
			err = os.Rename(p.Dst, p.Src)
		}
		note(err, p.Dst)
		focus = p.Src
	case undoMove:
		for _, p := range e.pairs {
			if !e.same(p.Dst) { // checked again: check() ran earlier, on screen
				note(e.changedErr(p.Dst), p.Dst)
				continue
			}
			note(fileops.MoveTo(context.Background(), p.Dst, p.Src), p.Dst)
			if focus == "" {
				focus = p.Src
			}
		}
	case undoCopy, undoCreate:
		for _, p := range e.pairs {
			if !e.same(p.Dst) {
				note(e.changedErr(p.Dst), p.Dst)
				continue
			}
			_, err := opsTrash.Put(p.Dst)
			note(err, p.Dst)
		}
	}
	for _, it := range e.trashed {
		if !e.same(it.FilePath()) {
			note(e.changedErr(it.Orig), it.Orig)
			continue
		}
		note(opsTrash.Restore(it), it.Orig)
		if focus == "" {
			focus = it.Orig
		}
	}
	return focus, errors.Join(errs...)
}

// undo undoes the latest action in the journal.
func (m Model) undo() (Model, tea.Cmd) {
	if m.op != nil || m.deleting || m.ops.undoing {
		m.msg, m.msgErr = i18n.T("ops.undo.busy"), false
		return m, nil
	}
	n := len(m.ops.journal)
	if n == 0 {
		m.msg, m.msgErr = i18n.T("ops.undo.nothing"), false
		return m, nil
	}
	e := m.ops.journal[n-1]
	m.ops.journal = m.ops.journal[: n-1 : n-1] // the next append does not overwrite older copies
	if err := e.check(); err != nil {
		// the disk changed: touch nothing and drop the action from the history
		m.msg, m.msgErr = i18n.T("ops.undo.failed", "action", e.label(), "error", err.Error()), true
		return m, nil
	}
	m.ops.undoing = true
	m.msg, m.msgErr = i18n.T("ops.undo.running", "action", e.label()), false
	return m, func() tea.Msg {
		focus, err := e.run()
		return undoDoneMsg{label: e.label(), focus: focus, err: err}
	}
}

func (m Model) handleUndoDone(r undoDoneMsg) Model {
	m.ops.undoing = false
	m = m.pruneClip()
	m.tree.Reload()
	focus := ""
	if r.focus != "" {
		if rel, err := filepath.Rel(m.dir, r.focus); err == nil && !strings.HasPrefix(rel, "..") {
			if m.searching() {
				focus = rel
			} else {
				focus = strings.SplitN(rel, string(filepath.Separator), 2)[0]
			}
		}
	}
	m = m.refreshList(focus)
	if r.err != nil {
		first := strings.SplitN(r.err.Error(), "\n", 2)[0]
		m.msg, m.msgErr = i18n.T("ops.undo.partial", "action", r.label, "error", ui.Sanitize(first)), true
		return m
	}
	m.msg, m.msgErr = i18n.T("ops.undo.done", "action", r.label), false
	return m
}
