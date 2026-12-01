package explorer

import (
	"errors"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

// fakeSys injects the detection and captures what would run (nothing actually runs).
type fakeSys struct {
	started []opener.Launch
	execd   []*exec.Cmd
	err     error
}

func installSys(t *testing.T, s opener.Sys) *fakeSys {
	t.Helper()
	f := &fakeSys{}
	od, os_, oe := sysDetect, sysStart, sysExec
	t.Cleanup(func() { sysDetect, sysStart, sysExec = od, os_, oe })
	sysDetect = func() opener.Sys { return s }
	sysStart = func(l opener.Launch) error { f.started = append(f.started, l); return f.err }
	sysExec = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		f.execd = append(f.execd, c)
		return func() tea.Msg { return fn(nil) }
	}
	return f
}

func envFor(wsl bool, vars map[string]string, progs ...string) opener.Env {
	have := map[string]bool{}
	for _, p := range progs {
		have[p] = true
	}
	return opener.Env{
		Getenv: func(k string) string { return vars[k] },
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("x")
		},
		IsWSL:   func() bool { return wsl },
		WSLPath: func(p string) (string, error) { return `C:\fake` + strings.ReplaceAll(p, "/", `\`), nil },
	}
}

func sysLabels(m Model) []string {
	var out []string
	for _, l := range menuLabels(m) {
		if strings.HasPrefix(l, "Open ") && l != "Open" {
			out = append(out, l)
		}
	}
	return out
}

func TestSysMenuByEnvironment(t *testing.T) {
	cases := []struct {
		name string
		s    opener.Sys
		want []string
	}{
		{"wsl", opener.DetectWith(envFor(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "wt.exe", "explorer.exe", "code")),
			[]string{"Open terminal here", "Open in Windows Explorer", "Open in VS Code"}},
		{"wsl without code", opener.DetectWith(envFor(true, nil, "wt.exe", "explorer.exe")),
			[]string{"Open terminal here", "Open in Windows Explorer"}},
		{"gui", opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xterm", "xdg-open", "code")),
			[]string{"Open terminal here", "Open in file manager", "Open in VS Code"}},
		{"cli", opener.DetectWith(envFor(false, nil, "code", "xdg-open")),
			[]string{"Open terminal here"}},
	}
	for _, c := range cases {
		installSys(t, c.s)
		m := sized(New(mkTree(t)), 100, 30)
		render(m)
		m = rclick(m, m.sideWidth()+6, rowY(m, len(m.entries)-1)+3) // empty area
		if m.menu == nil || !reflect.DeepEqual(sysLabels(m), c.want) {
			t.Errorf("%s folder: %v", c.name, menuLabels(m))
		}
		m.menu = nil
		m = rclickItem(m, "file.txt") // the cursor is not on it: folder menu
		m.cursor = IndexOf(m.entries, "file.txt")
		m = rclickItem(m, "file.txt")
		if m.menu == nil || !reflect.DeepEqual(sysLabels(m), c.want) {
			t.Errorf("%s item: %v", c.name, menuLabels(m))
		}
	}
}

func TestSysWSLMenuCommands(t *testing.T) {
	s := opener.DetectWith(envFor(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "wt.exe", "explorer.exe", "code"))
	f := installSys(t, s)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	render(m)
	m.cursor = IndexOf(m.entries, "file.txt")
	filePath := filepath.Join(d, "file.txt")

	// terminal on a file item → its folder
	m = rclickItem(m, "file.txt")
	m2, cmd := choose(t, m, "Open terminal here")
	m2 = drain(m2, cmd)
	if len(f.started) != 1 || !reflect.DeepEqual(f.started[0].Args, []string{"-w", "0", "nt", "wsl.exe", "-d", "Ubuntu", "--cd", d}) {
		t.Fatalf("terminal: %+v", f.started)
	}
	if m2.msgErr || !strings.Contains(m2.msg, "Terminal opened") {
		t.Errorf("footer: %q", m2.msg)
	}

	// Explorer with the file selected
	m = rclickItem(m, "file.txt")
	m2, cmd = choose(t, m, "Open in Windows Explorer")
	drain(m2, cmd)
	if l := f.started[1]; l.Path != "/bin/explorer.exe" || l.Args[0] != `/select,C:\fake`+strings.ReplaceAll(filePath, "/", `\`) {
		t.Errorf("explorer: %+v", l)
	}

	// VS Code opens the file itself
	m = rclickItem(m, "file.txt")
	m2, cmd = choose(t, m, "Open in VS Code")
	drain(m2, cmd)
	if l := f.started[2]; l.Path != "/bin/code" || !reflect.DeepEqual(l.Args, []string{filePath}) {
		t.Errorf("code: %+v", l)
	}

	// current folder (folder menu) → explorer with the absolute Windows path
	m = rclick(m, m.sideWidth()+6, rowY(m, len(m.entries)-1)+3)
	m2, cmd = choose(t, m, "Open in Windows Explorer")
	drain(m2, cmd)
	if l := f.started[3]; !reflect.DeepEqual(l.Args, []string{`C:\fake` + strings.ReplaceAll(d, "/", `\`)}) || l.Dir != d {
		t.Errorf("explorer folder: %+v", l)
	}
	if len(f.execd) != 0 {
		t.Error("nothing should run in the same terminal")
	}
}

func TestSysErrorInFooter(t *testing.T) {
	s := opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xterm"))
	f := installSys(t, s)
	f.err = errors.New("failed\x1b[31m")
	m := sized(New(mkTree(t)), 100, 30)
	render(m)
	m = rclick(m, m.sideWidth()+6, rowY(m, len(m.entries)-1)+3)
	m, cmd := choose(t, m, "Open terminal here")
	m = drain(m, cmd)
	if !m.msgErr || !strings.Contains(m.msg, "Could not open terminal") || strings.Contains(m.msg, "\x1b") {
		t.Errorf("footer: %q", m.msg)
	}
	// no graphical terminal: error, nothing started
	installSys(t, opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"})))
	m = rclick(m, m.sideWidth()+6, rowY(m, len(m.entries)-1)+3)
	m, _ = choose(t, m, "Open terminal here")
	if !m.msgErr || !strings.Contains(m.msg, "no program available") {
		t.Errorf("no terminal: %q", m.msg)
	}
}

func TestSysShellInSameTerminal(t *testing.T) {
	s := opener.DetectWith(envFor(false, map[string]string{"SHELL": "/bin/bash"}))
	f := installSys(t, s)
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	render(m)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha") // folder: the shell opens inside it
	m, cmd := choose(t, m, "Open terminal here")
	if cmd == nil || len(f.execd) != 1 {
		t.Fatal("shell was not requested")
	}
	if c := f.execd[0]; c.Path != "/bin/bash" || c.Dir != filepath.Join(d, "alpha") {
		t.Errorf("shell: path=%q dir=%q", c.Path, c.Dir)
	}
	// a file was created while the shell ran: coming back reloads
	if err := exec.Command("touch", filepath.Join(d, "new.txt")).Run(); err != nil {
		t.Fatal(err)
	}
	m = drain(m, cmd)
	if IndexOf(m.entries, "new.txt") < 0 || m.entries[m.cursor].Name != "alpha" {
		t.Errorf("list not reloaded / selection lost")
	}
	if m.msgErr || len(f.started) != 0 {
		t.Errorf("msg=%q started=%v", m.msg, f.started)
	}
}

func TestSysHelp(t *testing.T) {
	var found bool
	for _, l := range allHelpLines() {
		if d := i18n.T(l[1]); strings.Contains(d, "terminal") && strings.Contains(d, "VS Code") {
			found = true
		}
	}
	if !found {
		t.Error("help lacks the sys group options")
	}
}

// Opener errors are translated (typed errors, never package text).
func TestSysErrText(t *testing.T) {
	if got := sysErrText(opener.ErrUnsafeWin); got != i18n.T("sys.err_unsafe_windows") || strings.HasPrefix(got, "sys.") {
		t.Errorf("ErrUnsafeWin: %q", got)
	}
	if got := sysErrText(errors.New("boom\x1b[2J")); got == "" || strings.Contains(got, "\x1b") {
		t.Errorf("system error: %q", got)
	}
}
