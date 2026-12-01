package explorer

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// addrState: the address bar being edited (Ctrl+L or a click next to the path).
type addrState struct {
	input textInput
}

func (m Model) addrAreaID() string  { return m.prefix + "addr:area" }
func (m Model) addrFieldID() string { return m.prefix + "addr:field" }

// Injection points (tests): WSL detection and Windows path conversion.
var (
	navIsWSL = func() bool {
		if os.Getenv("WSL_DISTRO_NAME") != "" {
			return true
		}
		b, _ := os.ReadFile("/proc/sys/kernel/osrelease")
		return strings.Contains(strings.ToLower(string(b)), "microsoft")
	}
	navWslpath = func(p string) (string, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/wslpath", "-u", p).Output()
		if err != nil {
			return "", err
		}
		s := strings.TrimRight(string(out), "\r\n")
		if s == "" {
			return "", errors.New("wslpath returned no output")
		}
		return s, nil
	}
)

// openAddr replaces the path with a text field holding the whole path, selected.
func (m Model) openAddr() Model {
	in := newInput(m.dir, len([]rune(m.dir)))
	in.selA, in.selB = 0, len(in.r)
	m.nav.addr = &addrState{input: in}
	if m.search != nil && m.search.focused {
		s := *m.search
		s.focused = false
		m.search = &s
	}
	m.msg, m.msgErr = "", false
	return m
}

func (m Model) closeAddr() Model {
	m.nav.addr = nil
	return m
}

// isWinPath recognizes "C:\...", "C:/...", "C:" and "\\server\...".
func isWinPath(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	if len(p) < 2 || p[1] != ':' {
		return false
	}
	c := p[0] | 0x20
	if c < 'a' || c > 'z' {
		return false
	}
	return len(p) == 2 || p[2] == '\\' || p[2] == '/'
}

// winToLinux converts a Windows path to the WSL path, without wslpath:
// "C:\dev\x" → "/mnt/c/dev/x"; "\\wsl.localhost\<distro>\home" → "/home".
func winToLinux(p string) (string, error) {
	if strings.HasPrefix(p, `\\`) {
		parts := strings.Split(strings.ReplaceAll(p[2:], `\`, "/"), "/")
		host := strings.ToLower(parts[0])
		if host != "wsl.localhost" && host != "wsl$" {
			return "", errors.New(i18n.T("nav.addr.err_network"))
		}
		if len(parts) < 2 || parts[1] == "" {
			return "", errors.New(i18n.T("nav.addr.err_no_distro"))
		}
		if cur := os.Getenv("WSL_DISTRO_NAME"); cur != "" && !strings.EqualFold(cur, parts[1]) {
			return "", errors.New(i18n.T("nav.addr.err_other_distro", "name", parts[1]))
		}
		return "/" + strings.Join(parts[2:], "/"), nil
	}
	rest := strings.ReplaceAll(p[2:], `\`, "/")
	return "/mnt/" + string(p[0]|0x20) + "/" + strings.TrimLeft(rest, "/"), nil
}

// resolveAddr interprets the typed text: an absolute path, "~", "~/x", a path
// relative to the current folder or (on WSL) a Windows path.
func (m Model) resolveAddr(s string) (string, error) {
	// names may end with a space: if the exact text exists, it wins
	if filepath.IsAbs(s) {
		if _, err := os.Lstat(s); err == nil {
			return filepath.Clean(s), nil
		}
	} else if s != "" && !strings.HasPrefix(s, "~") && !isWinPath(s) {
		if p := filepath.Join(m.dir, s); exists0(p) {
			return p, nil
		}
	}
	s = strings.TrimSpace(s)
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		s = strings.TrimSpace(s[1 : len(s)-1]) // Windows "Copy as path" adds quotes
	}
	switch {
	case s == "":
		return "", errors.New(i18n.T("nav.addr.err_empty"))
	case s == "~" || strings.HasPrefix(s, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, s[1:]), nil
	case isWinPath(s) && navIsWSL():
		if p, err := navWslpath(s); err == nil {
			return filepath.Clean(p), nil
		}
		p, err := winToLinux(s)
		if err != nil {
			return "", err
		}
		return filepath.Clean(p), nil
	case !filepath.IsAbs(s):
		return filepath.Join(m.dir, s), nil
	}
	return filepath.Clean(s), nil
}

func (m Model) addrError(text string) Model {
	m.msg, m.msgErr = text, true
	return m
}

// addrGo navigates to the typed address. For a file, it opens the file's
// folder with the file focused. On error, it shows the message and stays in
// the field.
func (m Model) addrGo() Model {
	text := m.nav.addr.input.String()
	p, err := m.resolveAddr(text)
	if err != nil {
		return m.addrError(i18n.T("nav.addr.error", "error", ui.Sanitize(err.Error())))
	}
	fi, err := os.Stat(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return m.addrError(i18n.T("nav.addr.not_found", "path", ui.Sanitize(text)))
		}
		return m.addrError(i18n.T("nav.addr.failed", "error", ui.Sanitize(err.Error())))
	}
	dir, focus := p, ""
	if !fi.IsDir() {
		dir, focus = filepath.Dir(p), filepath.Base(p)
	}
	nm := m.closeAddr().navigate(dir, focus, false)
	if nm.dir != dir { // no permission etc.: stay in the field with the error
		m.msg, m.msgErr = nm.msg, nm.msgErr
		return m
	}
	return nm
}

// addrComplete (Tab) completes the folder name at the end of the text.
func (m Model) addrComplete() Model {
	a := *m.nav.addr
	text := a.input.String()
	i := strings.LastIndexAny(text, `/\`)
	dirPart, pre := text[:i+1], text[i+1:]
	base := m.dir
	if dirPart != "" {
		p, err := m.resolveAddr(dirPart)
		if err != nil {
			return m
		}
		base = p
	}
	des, err := os.ReadDir(base)
	if err != nil {
		return m
	}
	fp := fold(pre)
	var found []string
	for _, de := range des {
		name := de.Name()
		if isHidden(name) && !m.showHidden && !strings.HasPrefix(pre, ".") {
			continue
		}
		if !strings.HasPrefix(fold(name), fp) {
			continue
		}
		if fi, err := os.Stat(filepath.Join(base, name)); err != nil || !fi.IsDir() {
			continue
		}
		found = append(found, name)
	}
	if len(found) == 0 {
		return m
	}
	sort.Strings(found)
	sep := "/"
	if strings.Contains(dirPart, `\`) && !strings.Contains(dirPart, "/") {
		sep = `\`
	}
	var out string
	switch {
	case len(found) == 1:
		out = dirPart + found[0] + sep
	default:
		lcp := []rune(found[0])
		for _, f := range found[1:] {
			r := []rune(f)
			n := 0
			for n < len(lcp) && n < len(r) && lcp[n] == r[n] {
				n++
			}
			lcp = lcp[:n]
		}
		if len(lcp) <= len([]rune(pre)) {
			list := strings.Join(found, ", ")
			m.msg, m.msgErr = ui.Sanitize(i18n.N("nav.addr.matches", len(found), "list", list)), false
			return m
		}
		out = dirPart + string(lcp)
	}
	a.input = newInput(out, len([]rune(out)))
	m.nav.addr = &a
	m.msg, m.msgErr = "", false
	return m
}

// addrKey: keyboard while the address bar is being edited.
func (m Model) addrKey(k tea.KeyMsg) (Model, tea.Cmd) {
	if !k.Paste {
		switch k.String() {
		case "esc":
			m.msg, m.msgErr = "", false
			return m.closeAddr(), nil
		case "enter":
			return m.addrGo(), nil
		case "tab":
			return m.addrComplete(), nil
		case "ctrl+l":
			a := *m.nav.addr
			a.input.selA, a.input.selB, a.input.pos = 0, len(a.input.r), len(a.input.r)
			m.nav.addr = &a
			return m, nil
		}
	}
	a := *m.nav.addr
	a.input.r = append([]rune(nil), a.input.r...)
	before := a.input.String()
	if k.Paste {
		a.input.insert(string(k.Runes))
	} else {
		a.input.key(k)
	}
	m.nav.addr = &a
	if a.input.String() != before {
		m.msg, m.msgErr = "", false
	}
	return m, nil
}

// addrMouse: clicking outside the field cancels editing and the click is
// handled normally (ok=false); clicking inside the field does nothing.
func (m Model) addrMouse(e tea.MouseMsg) (Model, tea.Cmd, bool) {
	if inZone(m.addrFieldID(), e) {
		return m, nil, true
	}
	press := e.Action == tea.MouseActionPress &&
		(e.Button == tea.MouseButtonLeft || e.Button == tea.MouseButtonRight || e.Button == tea.MouseButtonMiddle)
	if press || isClick(e) {
		m.msg, m.msgErr = "", false
		return m.closeAddr(), nil, false
	}
	return m, nil, false
}

// renderAddrHeader: header with the address field in place of the path.
func (m Model) renderAddrHeader(avail int) string {
	left := ui.Title.Render(appName) + " " + m.renderHistBtns()
	field := zone.Mark(m.addrFieldID(), m.nav.addr.input.view(avail))
	box := m.renderSearchBox()
	return ansi.Truncate(left+field+" "+box, m.layoutW(), "")
}

func exists0(p string) bool { _, err := os.Lstat(p); return err == nil }
