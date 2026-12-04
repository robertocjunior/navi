package explorer

// sys group: open a terminal, the file manager and VS Code from the context
// menu. Environment detection and command building live in internal/opener
// (Sys); here they are wired to the menu and the results are handled.

import (
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
	"github.com/robertocjunior/navi/internal/ui"
)

// Injection points (replaced in tests: nothing actually runs).
var (
	sysDetect        = opener.Detect
	sysStart         = opener.StartDetached
	sysExec          = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd { return tea.ExecProcess(c, fn) }
	sysCopyClipboard = func(ctx context.Context, s opener.Sys, text string) error { return s.SetClipboard(ctx, text) }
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

// sysPathCopiedMsg: result of copying one or more paths to the system clipboard.
type sysPathCopiedMsg struct {
	paths []string
	err   error
}

// sysMenu builds the items for path (current folder or clicked item).
func (m Model) sysMenu(path string, isDir bool, targets []string) []menuItemDef {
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
	useWinShortcut := s.Kind == opener.KindWSL && config.Get().CopyPathFormat == "windows"
	linuxShortcut := "Ctrl+Shift+C"
	if useWinShortcut {
		linuxShortcut = ""
	}
	items = append(items, menuItemDef{
		label:    i18n.T("sys.copy_path"),
		shortcut: linuxShortcut,
		action:   func(m Model) (Model, tea.Cmd) { return m.copyPathsToClipboard(targets, false) },
	})
	if s.Kind == opener.KindWSL {
		winShortcut := ""
		if useWinShortcut {
			winShortcut = "Ctrl+Shift+C"
		}
		items = append(items, menuItemDef{
			label:    i18n.T("sys.copy_win_path"),
			shortcut: winShortcut,
			action:   func(m Model) (Model, tea.Cmd) { return m.copyPathsToClipboard(targets, true) },
		})
	}
	return items
}

func (m Model) copyPathShortcut() (Model, tea.Cmd) {
	var targets []string
	if m.focus == paneTree {
		if r, ok := m.sideRowAt(m.tcursor); ok {
			switch r.kind {
			case sidePin:
				targets = []string{m.nav.pins[r.pinIdx]}
			case sideTree:
				targets = []string{r.node.Path}
			}
		}
		if len(targets) == 0 {
			targets = []string{m.dir}
		}
	} else {
		targets = m.targets()
		if len(targets) == 0 {
			targets = []string{m.dir}
		}
	}
	s := sysDetect()
	win := s.Kind == opener.KindWSL && config.Get().CopyPathFormat == "windows"
	return m.copyPathsToClipboard(targets, win)
}

func (m Model) copyPathsToClipboard(paths []string, windows bool) (Model, tea.Cmd) {
	if len(paths) == 0 {
		paths = []string{m.dir}
	}
	cp := append([]string(nil), paths...)
	s := sysDetect()
	return m, func() tea.Msg {
		out := make([]string, 0, len(cp))
		for _, p := range cp {
			// each path is checked on its own: a newline inside a name must not
			// pass as the separator between two paths
			if opener.HasUnsafeChars(p) {
				return sysPathCopiedMsg{err: opener.ErrUnsafeText}
			}
			if windows {
				w, err := s.WindowsPath(p)
				if err != nil {
					return sysPathCopiedMsg{err: err}
				}
				if opener.HasUnsafeChars(w) {
					return sysPathCopiedMsg{err: opener.ErrUnsafeText}
				}
				out = append(out, w)
			} else {
				out = append(out, p)
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		err := sysCopyClipboard(ctx, s, strings.Join(out, "\n"))
		return sysPathCopiedMsg{paths: out, err: err}
	}
}

func (m Model) handleSysPathCopied(r sysPathCopiedMsg) Model {
	if r.err != nil {
		m.msg, m.msgErr = i18n.T("sys.copy_path_failed", "error", sysErrText(r.err)), true
		return m
	}
	first := ""
	if len(r.paths) > 0 {
		first = ui.Sanitize(r.paths[0])
	}
	m.msg, m.msgErr = i18n.N("sys.path_copied", len(r.paths), "path", first, "count", len(r.paths)), false
	return m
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
		{opener.ErrUnsafeText, "sys.err_unsafe_text"},
		{opener.ErrDangerous, "sys.err_dangerous"},
		{opener.ErrNoPowerShell, "sys.err_no_powershell"},
		{opener.ErrNoEditor, "sys.err_no_editor"},
		{opener.ErrNoClipboard, "sys.err_no_clipboard"},
		{opener.ErrInline, "sys.err_inline"},
	} {
		if errors.Is(err, e.err) {
			return i18n.T(e.key)
		}
	}
	return ui.Sanitize(err.Error())
}
