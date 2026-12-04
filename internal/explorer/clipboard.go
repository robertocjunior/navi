package explorer

import (
	"context"
	"path/filepath"
	"sort"
	"strconv"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
	"github.com/robertocjunior/navi/internal/trash"
	"github.com/robertocjunior/navi/internal/ui"
)

var (
	markStyle = lipgloss.NewStyle().Foreground(ui.Good).Bold(true)
	cutStyle  = lipgloss.NewStyle().Foreground(ui.Muted).Italic(true)
)

// Injection point: puts a text on the Windows clipboard (WSL).
var setWinClipboard = func(text string) {
	if !opener.IsWSL() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = opener.SetWindowsClipboard(ctx, text)
}

// clipboard is navi's internal clipboard.
type clipboard struct {
	mode  fileops.Mode
	paths []string
}

// opProgressMsg / opDoneMsg: progress and end of a background paste.
type opProgressMsg struct {
	done, total int64
	current     string
}

type opDoneMsg struct {
	mode    fileops.Mode
	res     fileops.Result
	trashed []trash.Item // replaced items (sent to the Trash)
	srcs    []string
}

// op: paste in progress.
type op struct {
	ch     chan tea.Msg
	cancel context.CancelFunc
	mode   fileops.Mode
	text   string // progress text
}

func waitOp(ch chan tea.Msg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

// ---------- selection ----------

func (m Model) isMarked(name string) bool { return m.marked[name] }

func (m *Model) cloneMarked() map[string]bool {
	cp := make(map[string]bool, len(m.marked))
	for k, v := range m.marked {
		cp[k] = v
	}
	return cp
}

func (m *Model) setMark(idx int, on bool) {
	if idx < 0 || idx >= len(m.entries) || m.entries[idx].Parent {
		return
	}
	m.marked = m.cloneMarked()
	if on {
		m.marked[m.entries[idx].Name] = true
	} else {
		delete(m.marked, m.entries[idx].Name)
	}
}

func (m Model) toggleMark(idx int) Model {
	if idx >= 0 && idx < len(m.entries) {
		m.setMark(idx, !m.isMarked(m.entries[idx].Name))
	}
	m.anchor = idx
	return m
}

// markRange marks from anchor to idx (inclusive), clearing the rest.
func (m Model) markRange(idx int) Model {
	if m.anchor < 0 || m.anchor >= len(m.entries) {
		m.anchor = m.cursor
	}
	a, b := min(m.anchor, idx), max(m.anchor, idx)
	m.marked = make(map[string]bool, max(b-a+1, 0))
	for i := a; i <= b; i++ {
		if i >= 0 && i < len(m.entries) && !m.entries[i].Parent {
			m.marked[m.entries[i].Name] = true
		}
	}
	return m
}

func (m Model) markAll() Model {
	m.marked = make(map[string]bool, len(m.entries))
	for i := range m.entries {
		if !m.entries[i].Parent {
			m.marked[m.entries[i].Name] = true
		}
	}
	return m
}

func (m Model) clearMarks() Model {
	m.marked = nil
	m.anchor = -1
	return m
}

// targets: the items Ctrl+C/Ctrl+X act on — the marked ones (in list order);
// otherwise the item under the cursor; with the tree focused, the tree folder.
func (m Model) targets() []string {
	if m.focus == paneTree {
		r, ok := m.sideRowAt(m.tcursor)
		if !ok {
			return nil
		}
		switch r.kind {
		case sidePin:
			return []string{m.nav.pins[r.pinIdx]}
		case sideTree:
			if r.node.Parent != nil {
				return []string{r.node.Path}
			}
		}
		return nil
	}
	var out []string
	for _, e := range m.entries {
		if !e.Parent && m.marked[e.Name] {
			out = append(out, filepath.Join(m.dir, e.Name))
		}
	}
	if len(out) == 0 && m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		out = append(out, filepath.Join(m.dir, m.entries[m.cursor].Name))
	}
	return out
}

// itemsLabel is "1 item" / "3 items" in the current language.
func itemsLabel(n int) string { return i18n.N("core.items", n) }

// ---------- copy / cut / paste ----------

func (m Model) copyOrCut(mode fileops.Mode) (Model, tea.Cmd) {
	return m.copyPaths(mode, m.targets())
}

// copyPaths puts paths on navi's clipboard (copy or cut).
func (m Model) copyPaths(mode fileops.Mode, paths []string) (Model, tea.Cmd) {
	if len(paths) == 0 {
		m.msg, m.msgErr = i18n.T("status.nothing_selected"), false
		return m, nil
	}
	m.clip = &clipboard{mode: mode, paths: paths}
	msgKey, clipKey := "status.copied", "core.clip_text_copied"
	if mode == fileops.Move {
		msgKey, clipKey = "status.cut", "core.clip_text_cut"
	}
	m.msg, m.msgErr = i18n.N(msgKey, len(paths)), false
	m = m.clearMarks()
	// a single line, so the Windows Terminal Ctrl+V doesn't ask for confirmation
	text := i18n.N(clipKey, len(paths), "app", appName)
	return m, func() tea.Msg { setWinClipboard(text); return nil }
}

func (m Model) paste() (Model, tea.Cmd) {
	if m.op != nil {
		m.msg, m.msgErr = i18n.T("status.paste_busy"), false
		return m, nil
	}
	if m.clip == nil || len(m.clip.paths) == 0 {
		m.msg, m.msgErr = i18n.T("status.nothing_to_paste"), false
		return m, nil
	}
	mode, paths, dest := m.clip.mode, append([]string(nil), m.clip.paths...), m.dir
	if names := pasteConflicts(mode, paths, dest); len(names) > 0 {
		m.modal = newConflictModal(mode, paths, dest, names)
		return m, nil
	}
	return m.startPaste(mode, paths, dest, fileops.KeepBoth)
}

// startPaste runs the paste in the background with the conflict policy.
// Replaced items go to the Trash (Ctrl+Z brings them back).
func (m Model) startPaste(mode fileops.Mode, paths []string, dest string, pol fileops.Policy) (Model, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 4)
	go func() {
		defer close(ch)
		last := time.Time{}
		var trashed []trash.Item
		opts := fileops.Options{Policy: pol, Discard: func(p string) error {
			it, err := opsTrash.Put(p)
			if err == nil {
				trashed = append(trashed, it)
			}
			return err
		}}
		res := fileops.RunOpts(ctx, mode, paths, dest, func(done, total int64, cur string) {
			if time.Since(last) < 100*time.Millisecond {
				return
			}
			last = time.Now()
			select { // never block the copy because of the screen
			case ch <- opProgressMsg{done, total, cur}:
			default:
			}
		}, opts)
		ch <- opDoneMsg{mode: mode, res: res, trashed: trashed, srcs: paths}
	}()
	key := "status.copying"
	if mode == fileops.Move {
		key = "status.moving"
	}
	m.op = &op{ch: ch, cancel: cancel, mode: mode, text: i18n.N(key, len(paths))}
	m.msg, m.msgErr = "", false
	return m, waitOp(ch)
}

func (m Model) handleOpMsg(msg tea.Msg) (Model, tea.Cmd) {
	if m.op == nil {
		return m, nil
	}
	switch r := msg.(type) {
	case opProgressMsg:
		key := "status.copying_progress"
		if m.op.mode == fileops.Move {
			key = "status.moving_progress"
		}
		pct := 100
		if r.total > 0 {
			pct = int(r.done * 100 / r.total)
		}
		cp := *m.op
		cp.text = i18n.T(key, "pct", strconv.Itoa(pct), "name", ui.Sanitize(r.current))
		m.op = &cp
		return m, waitOp(m.op.ch)
	case opDoneMsg:
		m.op.cancel()
		m.op = nil
		if len(r.res.Changes) > 0 || len(r.trashed) > 0 {
			e := undoEntry{kind: undoCopy, verb: i18n.T("core.undo_copy"), what: itemsLabel(len(r.res.Created)),
				pairs: r.res.Changes, trashed: r.trashed}
			if r.mode == fileops.Move {
				e.kind, e.verb = undoMove, i18n.T("core.undo_move")
			}
			m = m.record(e)
		}
		if r.mode == fileops.Move {
			m.clip = nil // like Windows: cut + paste consumes the clipboard
		}
		focus := ""
		if len(r.res.Created) > 0 {
			focus = filepath.Base(r.res.Created[len(r.res.Created)-1])
		}
		m.tree.Reload()
		m = m.refreshList(focus)
		m = m.clearMarks()
		key := "status.pasted"
		if r.mode == fileops.Move {
			key = "status.moved"
		}
		n := len(r.res.Created)
		s := i18n.N(key, n)
		switch {
		case len(r.res.Errors) > 0:
			m.msg = s + " · " + errorsText(len(r.res.Errors), r.res.Errors[0])
			m.msgErr = true
		case n == 0 && r.res.Skipped > 0 && r.mode == fileops.Move && allIn(r.srcs, m.dir):
			m.msg, m.msgErr = i18n.T("status.already_here"), false
		case r.res.Skipped > 0:
			m.msg, m.msgErr = s+" · "+i18n.N("status.skipped", r.res.Skipped), false
		default:
			m.msg, m.msgErr = s, false
		}
	}
	return m, nil
}

// errorsText is "2 errors: <first error>" for the status bar.
func errorsText(n int, first error) string {
	return i18n.N("status.errors", n, "err", ui.Sanitize(first.Error()))
}

// cancelOp cancels the paste in progress (Esc).
func (m Model) cancelOp() Model {
	if m.op != nil {
		m.op.cancel()
		cp := *m.op
		cp.text = i18n.T("status.canceling")
		m.op = &cp
	}
	return m
}

// isCut reports whether name (in the current folder) is cut and waiting to be pasted.
func (m Model) isCut(name string) bool {
	if m.clip == nil || m.clip.mode != fileops.Move {
		return false
	}
	p := filepath.Join(m.dir, name)
	for _, c := range m.clip.paths {
		if c == p {
			return true
		}
	}
	return false
}

// selectionSummary describes the marked items (for the footer).
func (m Model) selectionSummary() string {
	if len(m.marked) == 0 {
		return ""
	}
	var size int64
	names := make([]string, 0, len(m.marked))
	for i := range m.entries {
		e := &m.entries[i]
		if e.Parent || !m.marked[e.Name] {
			continue
		}
		names = append(names, e.Name)
		e.loadInfo(m.dir)
		if !e.IsDir {
			size += e.Size
		}
	}
	sort.Strings(names)
	s := " " + i18n.N("status.selected", len(names))
	if size > 0 {
		s += " · " + i18n.T("status.selected_size", "size", HumanSize(size))
	}
	return s + " · " + i18n.T("status.selection_hint")
}

// allIn reports whether every path is directly inside dir.
func allIn(paths []string, dir string) bool {
	for _, p := range paths {
		if filepath.Dir(p) != dir {
			return false
		}
	}
	return true
}
