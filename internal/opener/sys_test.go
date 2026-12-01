package opener

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// fakeEnv builds an Env with variables and programs "installed" at /bin/<name>.
func fakeEnv(wsl bool, env map[string]string, progs ...string) Env {
	have := map[string]bool{}
	for _, p := range progs {
		have[p] = true
	}
	return Env{
		Getenv: func(k string) string { return env[k] },
		LookPath: func(n string) (string, error) {
			if have[n] {
				return "/bin/" + n, nil
			}
			return "", errors.New("not found")
		},
		IsWSL: func() bool { return wsl },
		Glob:  func(string) ([]string, error) { return nil, nil },
		WSLPath: func(p string) (string, error) {
			return `\\wsl.localhost\Ubuntu` + strings.ReplaceAll(p, "/", `\`), nil
		},
	}
}

func TestEnvironmentDetection(t *testing.T) {
	cases := []struct {
		name string
		e    Env
		want Kind
	}{
		{"wsl even with DISPLAY (WSLg)", fakeEnv(true, map[string]string{"DISPLAY": ":0"}), KindWSL},
		{"x11", fakeEnv(false, map[string]string{"DISPLAY": ":0"}), KindGUI},
		{"wayland", fakeEnv(false, map[string]string{"WAYLAND_DISPLAY": "wayland-0"}), KindGUI},
		{"cli", fakeEnv(false, nil), KindCLI},
	}
	for _, c := range cases {
		if got := DetectWith(c.e).Kind; got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestDefaultShell(t *testing.T) {
	if s := DetectWith(fakeEnv(false, map[string]string{"SHELL": "/usr/bin/zsh"})); s.Shell != "/usr/bin/zsh" {
		t.Errorf("SHELL: %q", s.Shell)
	}
	for _, sh := range []string{"", "zsh", "-x", "/a/../bin/sh"} {
		if s := DetectWith(fakeEnv(false, map[string]string{"SHELL": sh})); s.Shell != "/bin/sh" {
			t.Errorf("SHELL=%q should fall back to /bin/sh, got %q", sh, s.Shell)
		}
	}
}

func eqLaunch(t *testing.T, what string, got Launch, err error, want Launch) {
	t.Helper()
	if err != nil {
		t.Fatalf("%s: error %v", what, err)
	}
	if got.Path != want.Path || !reflect.DeepEqual(got.Args, want.Args) || got.Dir != want.Dir || got.Inline != want.Inline {
		t.Errorf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func TestWSLCommands(t *testing.T) {
	env := map[string]string{"WSL_DISTRO_NAME": "Ubuntu-22.04", "DISPLAY": ":0"}
	s := DetectWith(fakeEnv(true, env, "wt.exe", "cmd.exe", "explorer.exe", "code"))
	dir := "/home/u/my projects/ação"

	l, err := s.Terminal(dir)
	eqLaunch(t, "wt", l, err, Launch{Path: "/bin/wt.exe",
		Args: []string{"-w", "0", "nt", "wsl.exe", "-d", "Ubuntu-22.04", "--cd", dir}})

	l, err = s.FileManager(dir, true)
	eqLaunch(t, "explorer folder", l, err, Launch{Path: "/bin/explorer.exe",
		Args: []string{`\\wsl.localhost\Ubuntu\home\u\my projects\ação`}, Dir: dir})

	l, err = s.FileManager(dir+"/a b.txt", false)
	eqLaunch(t, "explorer file", l, err, Launch{Path: "/bin/explorer.exe",
		Args: []string{`/select,\\wsl.localhost\Ubuntu\home\u\my projects\ação\a b.txt`}, Dir: dir})

	// a comma would confuse explorer.exe's parser: open just the folder
	l, err = s.FileManager(dir+"/a,b.txt", false)
	eqLaunch(t, "explorer comma", l, err, Launch{Path: "/bin/explorer.exe", Args: []string{"."}, Dir: dir})

	l, err = s.VSCode(dir+"/x.go", false)
	eqLaunch(t, "code file", l, err, Launch{Path: "/bin/code", Args: []string{dir + "/x.go"}, Dir: dir})
	l, err = s.VSCode(dir, true)
	eqLaunch(t, "code folder", l, err, Launch{Path: "/bin/code", Args: []string{dir}, Dir: dir})

	if !s.HasFileManager() || !s.HasVSCode() {
		t.Error("availability on WSL")
	}
}

func TestWSLWithoutWT(t *testing.T) {
	s := DetectWith(fakeEnv(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "cmd.exe"))
	l, err := s.Terminal("/home/u/a b")
	eqLaunch(t, "cmd start", l, err, Launch{Path: "/bin/cmd.exe",
		Args: []string{"/c", "start", "wsl.exe", "-d", "Ubuntu", "--cd", "/home/u/a b"}, Dir: "/mnt/c"})
	// cmd.exe metacharacters: refused (never becomes an injection)
	for _, p := range []string{"/home/a&calc", "/home/a|b", "/home/%PATH%", `/home/a"b`, "/home/a^b", "/home/a(b)"} {
		if _, err := s.Terminal(p); !errors.Is(err, ErrUnsafeWin) {
			t.Errorf("%q: %v", p, err)
		}
	}
	if s.HasFileManager() || s.HasVSCode() {
		t.Error("without explorer.exe/code the items should not appear")
	}
}

func TestWSLSemicolonInWT(t *testing.T) {
	// ";" separates wt.exe subcommands: cmd.exe refuses ";" too — error.
	s := DetectWith(fakeEnv(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "wt.exe", "cmd.exe"))
	if _, err := s.Terminal("/home/a; nt calc.exe"); !errors.Is(err, ErrUnsafeWin) {
		t.Errorf("';' in wt: %v", err)
	}
	// a distro with odd characters is ignored (no -d)
	s = DetectWith(fakeEnv(true, map[string]string{"WSL_DISTRO_NAME": "x; nt calc"}, "wt.exe"))
	l, err := s.Terminal("/home")
	eqLaunch(t, "invalid distro", l, err, Launch{Path: "/bin/wt.exe", Args: []string{"-w", "0", "nt", "wsl.exe", "--cd", "/home"}})
}

func TestWSLWithoutWindowsFallsBackToShell(t *testing.T) {
	s := DetectWith(fakeEnv(true, map[string]string{"SHELL": "/bin/bash"}))
	l, err := s.Terminal("/home")
	eqLaunch(t, "shell", l, err, Launch{Path: "/bin/bash", Dir: "/home", Inline: true})
}

func TestWSLWindowsCodeByGlob(t *testing.T) {
	e := fakeEnv(true, nil)
	win := "/mnt/c/Users/alice/AppData/Local/Programs/Microsoft VS Code/bin/code"
	e.Glob = func(g string) ([]string, error) {
		if g == vscodeWinGlobs[0] {
			return []string{win}, nil
		}
		return nil, nil
	}
	if s := DetectWith(e); s.Code != win || !s.HasVSCode() {
		t.Errorf("code via glob: %q", s.Code)
	}
}

func TestLinuxGUICommands(t *testing.T) {
	env := map[string]string{"DISPLAY": ":0"}
	dir := "/home/u/proj"
	cases := map[string][]string{
		"x-terminal-emulator": nil,
		"gnome-terminal":      {"--working-directory=" + dir},
		"konsole":             {"--workdir", dir},
		"xfce4-terminal":      {"--working-directory=" + dir},
		"kitty":               {"--directory", dir},
		"alacritty":           {"--working-directory", dir},
		"wezterm":             {"start", "--cwd", dir},
		"xterm":               nil,
	}
	for term, args := range cases {
		s := DetectWith(fakeEnv(false, env, term, "xdg-open"))
		l, err := s.Terminal(dir)
		eqLaunch(t, term, l, err, Launch{Path: "/bin/" + term, Args: args, Dir: dir})
	}
	// preference: the first in the list
	s := DetectWith(fakeEnv(false, env, "xterm", "konsole", "gnome-terminal", "xdg-open", "code"))
	if s.TermName != "gnome-terminal" {
		t.Errorf("preference: %q", s.TermName)
	}
	l, err := s.FileManager(dir, true)
	eqLaunch(t, "xdg-open folder", l, err, Launch{Path: "/bin/xdg-open", Args: []string{dir}, Dir: dir})
	l, err = s.FileManager(dir+"/a.txt", false)
	eqLaunch(t, "xdg-open file", l, err, Launch{Path: "/bin/xdg-open", Args: []string{dir}, Dir: dir})
	l, err = s.VSCode(dir+"/a.txt", false)
	eqLaunch(t, "code", l, err, Launch{Path: "/bin/code", Args: []string{dir + "/a.txt"}, Dir: dir})
	// no graphical terminal: error (no hidden shell is opened)
	s = DetectWith(fakeEnv(false, env))
	if _, err := s.Terminal(dir); !errors.Is(err, ErrNoTool) {
		t.Errorf("no terminal: %v", err)
	}
	if s.HasFileManager() || s.HasVSCode() {
		t.Error("without xdg-open/code the items should not appear")
	}
}

func TestLinuxCLI(t *testing.T) {
	s := DetectWith(fakeEnv(false, map[string]string{"SHELL": "/usr/bin/fish"}, "code", "xdg-open", "xterm"))
	l, err := s.Terminal("/srv/x")
	eqLaunch(t, "shell inline", l, err, Launch{Path: "/usr/bin/fish", Dir: "/srv/x", Inline: true})
	if s.HasFileManager() || s.HasVSCode() {
		t.Error("in CLI mode only the terminal appears")
	}
	if _, err := s.FileManager("/srv", true); err == nil {
		t.Error("file manager in CLI mode")
	}
}

func TestInvalidPaths(t *testing.T) {
	s := DetectWith(fakeEnv(true, nil, "wt.exe", "explorer.exe", "code"))
	for _, p := range []string{"", "-rf", "rel/x", "/a/../b", "/a/", "/a\x00b"} {
		if _, err := s.Terminal(p); !errors.Is(err, ErrBadPath) {
			t.Errorf("Terminal(%q) = %v", p, err)
		}
		if _, err := s.FileManager(p, true); !errors.Is(err, ErrBadPath) {
			t.Errorf("FileManager(%q) = %v", p, err)
		}
		if _, err := s.VSCode(p, true); !errors.Is(err, ErrBadPath) {
			t.Errorf("VSCode(%q) = %v", p, err)
		}
	}
}

func TestStartDetached(t *testing.T) {
	if err := StartDetached(Launch{Path: "/bin/sh", Inline: true}); !errors.Is(err, ErrInline) {
		t.Errorf("inline cannot be detached: %v", err)
	}
	if err := StartDetached(Launch{Path: "sh"}); err == nil {
		t.Error("relative path accepted")
	}
	// harmless real process: "true" exits and is reaped in the background
	if err := StartDetached(Launch{Path: "/bin/true", Dir: "/"}); err != nil {
		t.Error(err)
	}
	if err := StartDetached(Launch{Path: "/does/not/exist"}); err == nil {
		t.Error("a missing executable should fail")
	}
}
