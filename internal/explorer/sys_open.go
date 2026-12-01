package explorer

// sys group: open a terminal, the file manager and VS Code from the context
// menu. Environment detection and command building live in internal/opener
// (Sys); here they are wired to the menu and the results are handled.

import (
	"errors"
	"os/exec"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
	"github.com/robertocjunior/navi/internal/ui"
)

// Injection points (replaced in tests: nothing actually runs).
var (
	sysDetect = opener.Detect
	sysStart  = opener.StartDetached
	sysExec   = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd { return tea.ExecProcess(c, fn) }
)

// sysApp identifies the program being launched (for the footer messages).
type sysApp int

const (
	sysTerminal sysApp = iota
	sysExplorer
	sysFileManager
	sysVSCode
)

// name: the program's name as shown in "Opening in {app}…".
func (a sysApp) name() string {
	switch a {
	case sysExplorer:
		return i18n.T("sys.app_explorer")
	case sysFileManager:
		return i18n.T("sys.app_file_manager")
	case sysVSCode:
		return i18n.T("sys.app_vscode")
	}
	return i18n.T("sys.app_terminal")
}

// sysLaunchedMsg: result of starting a detached external program.
type sysLaunchedMsg struct {
	app  sysApp
	path string
	err  error
}

// sysShellDoneMsg: the shell opened in the same terminal has exited.
type sysShellDoneMsg struct{ err error }

// sysMenu builds the items for path (current folder or clicked item).
func (m Model) sysMenu(path string, isDir bool) []menuItemDef {
	s := sysDetect()
	termDir := path
	if !isDir {
		termDir = filepath.Dir(path)
	}
	items := []menuItemDef{{label: i18n.T("sys.open_terminal"), action: func(m Model) (Model, tea.Cmd) {
		return m.sysRun(sysTerminal, termDir, func() (opener.Launch, error) { return s.Terminal(termDir) })
	}}}
	if s.HasFileManager() {
		app, label := sysFileManager, i18n.T("sys.open_file_manager")
		if s.Kind == opener.KindWSL {
			app, label = sysExplorer, i18n.T("sys.open_explorer")
		}
		items = append(items, menuItemDef{label: label, action: func(m Model) (Model, tea.Cmd) {
			return m.sysRun(app, path, func() (opener.Launch, error) { return s.FileManager(path, isDir) })
		}})
	}
	if s.HasVSCode() {
		items = append(items, menuItemDef{label: i18n.T("sys.open_vscode"), action: func(m Model) (Model, tea.Cmd) {
			return m.sysRun(sysVSCode, path, func() (opener.Launch, error) { return s.VSCode(path, isDir) })
		}})
	}
	return items
}

// sysRun builds the command and starts it: detached in the background
// (graphical programs) or suspending the TUI (shell in the same terminal).
func (m Model) sysRun(app sysApp, path string, build func() (opener.Launch, error)) (Model, tea.Cmd) {
	name := ui.Sanitize(filepath.Base(path))
	// building may call wslpath (slow): it goes into the async command,
	// except for the interactive case, which needs tea.ExecProcess right away.
	if app == sysTerminal {
		l, err := build()
		if err != nil {
			m.msg, m.msgErr = i18n.T("sys.open_failed", "app", app.name(), "error", sysErrText(err)), true
			return m, nil
		}
		if l.Inline {
			m.msg, m.msgErr = "", false
			return m, sysExec(l.Command(), func(err error) tea.Msg { return sysShellDoneMsg{err: err} })
		}
		m.msg, m.msgErr = i18n.T("sys.opening_terminal", "name", name), false
		return m, func() tea.Msg { return sysLaunchedMsg{app: app, path: path, err: sysStart(l)} }
	}
	m.msg, m.msgErr = i18n.T("sys.opening_in", "app", app.name(), "name", name), false
	return m, func() tea.Msg {
		l, err := build()
		if err == nil {
			err = sysStart(l)
		}
		return sysLaunchedMsg{app: app, path: path, err: err}
	}
}

func (m Model) handleSysLaunched(r sysLaunchedMsg) Model {
	name := ui.Sanitize(filepath.Base(r.path))
	switch {
	case r.err != nil:
		m.msg, m.msgErr = i18n.T("sys.open_failed", "app", r.app.name(), "error", sysErrText(r.err)), true
	case r.app == sysTerminal:
		m.msg, m.msgErr = i18n.T("sys.terminal_opened", "name", name), false
	default:
		m.msg, m.msgErr = i18n.T("sys.opened_in", "app", r.app.name(), "name", name), false
	}
	return m
}

// handleSysShellDone: back from the shell — the folder may have changed; reload.
func (m Model) handleSysShellDone(r sysShellDoneMsg) Model {
	focus := ""
	if m.cursor < len(m.entries) && !m.entries[m.cursor].Parent {
		focus = m.entries[m.cursor].Name
	}
	m = m.refreshList(focus)
	var ee *exec.ExitError
	if r.err != nil && !errors.As(r.err, &ee) {
		m.msg, m.msgErr = i18n.T("sys.shell_error", "error", ui.Sanitize(r.err.Error())), true
	} else if !m.msgErr {
		m.msg, m.msgErr = i18n.T("sys.back_from_shell"), false
	}
	return m
}

// sysErrText translates the errors of package opener for the footer; other
// errors (from the system) keep their own text. The result is sanitized.
// open.go can use it for the editor / Windows errors as well.
func sysErrText(err error) string {
	for _, e := range []struct {
		err error
		key string
	}{
		{opener.ErrBadPath, "sys.err_bad_path"},
		{opener.ErrNoTool, "sys.err_no_tool"},
		{opener.ErrUnsafeWin, "sys.err_unsafe_windows"},
		{opener.ErrDangerous, "sys.err_dangerous"},
		{opener.ErrNoPowerShell, "sys.err_no_powershell"},
		{opener.ErrNoEditor, "sys.err_no_editor"},
		{opener.ErrInline, "sys.err_inline"},
	} {
		if errors.Is(err, e.err) {
			return i18n.T(e.key)
		}
	}
	return ui.Sanitize(err.Error())
}
