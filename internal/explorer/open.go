package explorer

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
	"github.com/robertocjunior/navi/internal/ui"
)

// Injection points (replaced in tests).
var (
	isWSL         = opener.IsWSL
	openOnWindows = opener.OpenOnWindows
	editorCommand = opener.EditorCommand
)

// winOpenedMsg: result of the attempt to open on Windows.
type winOpenedMsg struct {
	path string
	err  error
}

// editorDoneMsg: the terminal editor was closed.
type editorDoneMsg struct {
	path string
	err  error
}

// takeOpen turns a pending open request into a command.
func takeOpen(m2 Model, cmd tea.Cmd) (Model, tea.Cmd) {
	if m2.openReq == "" {
		return m2, cmd
	}
	path := m2.openReq
	m2.openReq = ""
	return m2, tea.Batch(cmd, m2.openCmd(path))
}

// isDangerousPath reports whether path or its symlink target is dangerous to
// execute on Windows.
func isDangerousPath(path string) bool {
	if opener.IsDangerousOnWindows(path) {
		return true
	}
	if realPath, err := filepath.EvalSymlinks(path); err == nil && opener.IsDangerousOnWindows(realPath) {
		return true
	}
	return false
}

// openCmd: on WSL it tries the Windows default app (async) unless the
// open_with_windows setting is off; otherwise (and outside WSL) the editor.
func (m *Model) openCmd(path string) tea.Cmd {
	name := ui.Sanitize(filepath.Base(path))
	wsl := isWSL() && config.Get().OpenWithWindows
	if wsl && !isDangerousPath(path) {
		m.msg, m.msgErr = i18n.T("status.opening_windows", "name", name), false
		return func() tea.Msg {
			return winOpenedMsg{path: path, err: openOnWindows(context.Background(), path)}
		}
	}
	if wsl {
		m.msg, m.msgErr = i18n.T("status.unsafe_windows_exe"), false
	}
	return m.editorCmd(path)
}

// editorCmd suspends the TUI and opens path in the terminal editor (nano preferred).
func (m *Model) editorCmd(path string) tea.Cmd {
	c, err := editorCommand(path)
	if err != nil {
		m.msg, m.msgErr = errText(err), true
		return nil
	}
	return tea.ExecProcess(c, func(err error) tea.Msg { return editorDoneMsg{path: path, err: err} })
}

func (m Model) handleOpenResult(msg tea.Msg) (Model, tea.Cmd) {
	switch r := msg.(type) {
	case winOpenedMsg:
		name := ui.Sanitize(filepath.Base(r.path))
		if r.err == nil {
			m.msg, m.msgErr = i18n.T("status.opened_windows", "name", name), false
			return m, nil
		}
		cmd := m.editorCmd(r.path)
		if cmd != nil {
			if errors.Is(r.err, opener.ErrDangerous) {
				m.msg, m.msgErr = i18n.T("status.unsafe_windows_exe"), false
			} else {
				m.msg, m.msgErr = i18n.T("status.windows_failed", "err", ui.Sanitize(r.err.Error())), true
			}
		}
		return m, cmd
	case editorDoneMsg:
		// the file may have changed: reload keeping the selection
		rel, err := filepath.Rel(m.dir, r.path)
		if err != nil {
			rel = filepath.Base(r.path)
		}
		m = m.refreshList(rel)
		var ee *exec.ExitError
		if r.err != nil && !errors.As(r.err, &ee) {
			m.msg, m.msgErr = i18n.T("status.editor_error", "err", ui.Sanitize(r.err.Error())), true
		}
	}
	return m, nil
}
