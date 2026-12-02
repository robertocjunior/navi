package opener

// Desktop integration: open a terminal, the file manager and VS Code.
//
// Detection (DetectWith) and command building (Terminal, FileManager, VSCode)
// are pure functions over an injectable Env, so tests know the exact command
// without running anything. Only StartDetached actually runs something.
//
// Security: "sh -c" with an interpolated path is never used; arguments are
// passed separately (exec). Paths are always absolute (they start with "/",
// never with "-"). For Windows executables (whose command-line parser is
// specific to each program) characters that would change the meaning of the
// command are refused.

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// Kind is the kind of environment navi is running in.
type Kind int

const (
	KindCLI Kind = iota // Linux, terminal only (no graphical session)
	KindGUI             // Linux with a graphical session (X11/Wayland)
	KindWSL             // WSL with Windows interop
)

func (k Kind) String() string {
	switch k {
	case KindWSL:
		return "wsl"
	case KindGUI:
		return "gui"
	}
	return "cli"
}

// Env gathers the system dependencies used by detection (injectable in tests).
type Env struct {
	Getenv   func(string) string
	LookPath func(string) (string, error)
	IsWSL    func() bool
	Glob     func(string) ([]string, error)
	// WSLPath converts an absolute Linux path into a Windows path (wslpath -w).
	WSLPath func(string) (string, error)
}

// RealEnv returns the Env of the real system.
func RealEnv() Env {
	return Env{Getenv: os.Getenv, LookPath: exec.LookPath, IsWSL: IsWSL, Glob: filepath.Glob, WSLPath: wslPath}
}

func wslPath(p string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/bin/wslpath", "-w", p).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimRight(string(out), "\r\n"), nil
}

// Sys is the detection result: environment and tools found
// (absolute paths; "" = missing).
type Sys struct {
	Kind     Kind
	Distro   string // WSL_DISTRO_NAME (validated)
	WT       string // wt.exe (Windows Terminal)
	Cmd      string // cmd.exe
	Explorer string // explorer.exe
	Code     string // VS Code (CLI "code")
	XdgOpen  string // xdg-open
	Term     string // Linux graphical terminal
	TermName string // base name of the graphical terminal (selects the arguments)
	Shell    string // shell for the terminal-only mode
	ClipTool string // Linux clipboard tool (wl-copy, xclip, xsel)
	ClipArgs []string
	wslPath  func(string) (string, error)
}

// linuxTerms: graphical terminals in order of preference.
var linuxTerms = []string{
	"x-terminal-emulator", "gnome-terminal", "konsole", "xfce4-terminal",
	"kitty", "alacritty", "wezterm", "xterm",
}

// vscodeWinGlobs: Windows VS Code installations (as seen from WSL).
var vscodeWinGlobs = []string{
	"/mnt/c/Users/*/AppData/Local/Programs/Microsoft VS Code/bin/code",
	"/mnt/c/Program Files/Microsoft VS Code/bin/code",
}

// look returns the absolute path of name in PATH ("" if missing).
func (e Env) look(name string) string {
	if e.LookPath == nil {
		return ""
	}
	p, err := e.LookPath(name)
	if err != nil || !filepath.IsAbs(p) {
		return ""
	}
	return p
}

func (e Env) getenv(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

// DetectWith detects the environment and the available tools using e.
func DetectWith(e Env) Sys {
	s := Sys{wslPath: e.WSLPath}
	switch {
	case e.IsWSL != nil && e.IsWSL():
		s.Kind = KindWSL
	case e.getenv("DISPLAY") != "" || e.getenv("WAYLAND_DISPLAY") != "":
		s.Kind = KindGUI
	default:
		s.Kind = KindCLI
	}
	// $SHELL only if it is a clean absolute path; otherwise /bin/sh
	if sh := e.getenv("SHELL"); filepath.IsAbs(sh) && filepath.Clean(sh) == sh {
		s.Shell = sh
	} else {
		s.Shell = "/bin/sh"
	}
	switch s.Kind {
	case KindWSL:
		if d := e.getenv("WSL_DISTRO_NAME"); validDistro(d) {
			s.Distro = d
		}
		s.WT = e.look("wt.exe")
		s.Cmd = e.look("cmd.exe")
		s.Explorer = e.look("explorer.exe")
		s.Code = e.look("code")
		if s.Code == "" && e.Glob != nil {
			for _, g := range vscodeWinGlobs {
				if ms, err := e.Glob(g); err == nil {
					if c := pickWinCode(ms, e.getenv("USER"), e.getenv("LOGNAME")); c != "" {
						s.Code = c
						break
					}
				}
			}
		}
	case KindGUI:
		s.XdgOpen = e.look("xdg-open")
		s.Code = e.look("code")
		for _, t := range linuxTerms {
			if p := e.look(t); p != "" {
				s.Term, s.TermName = p, t
				break
			}
		}
		if e.getenv("WAYLAND_DISPLAY") != "" {
			if p := e.look("wl-copy"); p != "" {
				s.ClipTool = p
			}
		}
		if s.ClipTool == "" {
			if p := e.look("xclip"); p != "" {
				s.ClipTool, s.ClipArgs = p, []string{"-selection", "clipboard"}
			} else if p := e.look("xsel"); p != "" {
				s.ClipTool, s.ClipArgs = p, []string{"--clipboard", "--input"}
			} else if p := e.look("wl-copy"); p != "" {
				s.ClipTool = p
			}
		}
	}
	return s
}

var (
	detectOnce sync.Once
	detected   Sys
)

// Detect detects the real environment only once (searching the Windows PATH
// through /mnt/c is slow) and reuses the result.
func Detect() Sys {
	detectOnce.Do(func() { detected = DetectWith(RealEnv()) })
	return detected
}

// sharedProfiles: C:\Users folders writable by everyone (or not belonging to
// a user). A "code" planted there would run with our rights.
var sharedProfiles = map[string]bool{"public": true, "default": true, "default user": true, "all users": true}

// pickWinCode picks the Windows VS Code installation among those found by the
// glob. Under /mnt/c/Users/<profile>/..., it never uses shared profiles and,
// with several profiles, only the current user's: the "code" of ANOTHER
// Windows user (which they control) is never run by us. Outside C:\Users
// (Program Files, writable only by the administrator) the first one wins.
func pickWinCode(ms []string, users ...string) string {
	var cands []string
	for _, m := range ms {
		rest, ok := strings.CutPrefix(m, "/mnt/c/Users/")
		if !ok {
			return m
		}
		prof, _, _ := strings.Cut(rest, "/")
		if sharedProfiles[strings.ToLower(prof)] {
			continue
		}
		cands = append(cands, m)
	}
	if len(cands) == 1 {
		return cands[0]
	}
	for _, c := range cands {
		prof, _, _ := strings.Cut(strings.TrimPrefix(c, "/mnt/c/Users/"), "/")
		for _, u := range users {
			if u != "" && strings.EqualFold(prof, u) {
				return c
			}
		}
	}
	return ""
}

// validDistro accepts only simple distribution names (letters, digits, . _ -).
func validDistro(d string) bool {
	if d == "" || strings.HasPrefix(d, "-") {
		return false
	}
	for _, r := range d {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// Launch describes a process to start.
type Launch struct {
	Path   string   // executable (absolute)
	Args   []string // arguments (without argv[0])
	Dir    string   // working directory ("" = inherited)
	Inline bool     // runs in the SAME terminal (navi suspends the TUI and waits)
}

// Command builds the matching *exec.Cmd.
func (l Launch) Command() *exec.Cmd {
	c := exec.Command(l.Path, l.Args...)
	c.Dir = l.Dir
	return c
}

var (
	ErrBadPath = errors.New("invalid path")
	// ErrUnsafeText: the text has control or bidi characters and is not copied.
	ErrUnsafeText  = errors.New("text contains control characters")
	ErrNoTool      = errors.New("no program available for this action")
	ErrNoClipboard = errors.New("no clipboard tool found (install wl-copy or xclip)")
	ErrUnsafeWin   = errors.New("the path has characters that cannot be passed safely to Windows")
)

// checkPath requires a clean absolute path (so it starts with "/" and never with "-").
func checkPath(p string) error {
	if p == "" || !filepath.IsAbs(p) || !strings.HasPrefix(p, "/") || strings.ContainsRune(p, 0) {
		return ErrBadPath
	}
	if filepath.Clean(p) != p {
		return ErrBadPath
	}
	return nil
}

// hasControl reports whether s has control characters.
func hasControl(s string) bool {
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return true
		}
	}
	return false
}

// HasUnsafeChars reports whether s contains characters that must not be placed
// on the clipboard or passed through a command line: invalid UTF-8, C0 and C1
// controls, DEL, line/paragraph separators and every Unicode format character
// (Cf: zero-width characters, BOM, bidirectional controls). A pasted path with
// such characters could run commands or visually spoof another path.
func HasUnsafeChars(s string) bool {
	if !utf8.ValidString(s) {
		return true
	}
	for _, r := range s {
		// ZWNJ/ZWJ (U+200C/U+200D) are format characters but are required by
		// composed emoji and some scripts; they are harmless and ui.Sanitize
		// keeps them too.
		if r == 0x200c || r == 0x200d {
			continue
		}
		if r < 0x20 || r >= 0x7f && r <= 0x9f || r == 0x2028 || r == 0x2029 || unicode.Is(unicode.Cf, r) {
			return true
		}
	}
	return false
}

// hasSmartQuote reports whether s contains a Unicode typographic single quote
// (U+2018..U+201B). Windows programs and PowerShell treat them like ASCII
// single quotes, so such paths are not handed to explorer.exe's own parser.
func hasSmartQuote(s string) bool {
	return strings.ContainsAny(s, "\u2018\u2019\u201a\u201b")
}

// safeForWT: wt.exe uses ";" to separate subcommands, WSL interop escapes
// quotes in a way wt does not understand, and Windows Terminal expands %VAR%
// variables in the tab's command line; those cases are refused.
func safeForWT(p string) bool {
	return !hasControl(p) && !strings.ContainsAny(p, `;"%`)
}

// safeForCmd: cmd.exe interprets metacharacters; only paths without them are passed.
func safeForCmd(p string) bool {
	return !hasControl(p) && !strings.ContainsAny(p, "\"%^&|<>()!;,=`")
}

// HasFileManager / HasVSCode: whether the option should appear in the menu.
func (s Sys) HasFileManager() bool {
	switch s.Kind {
	case KindWSL:
		return s.Explorer != ""
	case KindGUI:
		return s.XdgOpen != ""
	}
	return false
}

func (s Sys) HasVSCode() bool { return s.Kind != KindCLI && s.Code != "" }

// Terminal builds the command that opens a terminal in folder dir.
//   - WSL: a new Windows Terminal tab running this distro in the folder;
//     without wt.exe, a new console window via "cmd.exe /c start wsl.exe --cd";
//     with neither, falls back to the shell in the same terminal.
//   - Graphical Linux: the first available terminal emulator.
//   - Terminal only: the user's shell in the same terminal (Inline).
func (s Sys) Terminal(dir string) (Launch, error) {
	if err := checkPath(dir); err != nil {
		return Launch{}, err
	}
	switch s.Kind {
	case KindWSL:
		if s.WT != "" && safeForWT(dir) {
			args := []string{"-w", "0", "nt", "wsl.exe"}
			if s.Distro != "" {
				args = append(args, "-d", s.Distro)
			}
			return Launch{Path: s.WT, Args: append(args, "--cd", dir)}, nil
		}
		if s.Cmd != "" && safeForCmd(dir) {
			args := []string{"/c", "start", "wsl.exe"}
			if s.Distro != "" {
				args = append(args, "-d", s.Distro)
			}
			// a cwd under /mnt/c avoids cmd.exe's UNC path warning
			return Launch{Path: s.Cmd, Args: append(args, "--cd", dir), Dir: "/mnt/c"}, nil
		}
		if s.WT != "" || s.Cmd != "" {
			return Launch{}, ErrUnsafeWin
		}
	case KindGUI:
		if s.Term != "" {
			return Launch{Path: s.Term, Args: termArgs(s.TermName, dir), Dir: dir}, nil
		}
		return Launch{}, ErrNoTool
	}
	return Launch{Path: s.Shell, Dir: dir, Inline: true}, nil
}

// termArgs: each terminal's arguments to start in dir (besides cmd.Dir).
func termArgs(name, dir string) []string {
	switch name {
	case "gnome-terminal", "xfce4-terminal":
		return []string{"--working-directory=" + dir}
	case "konsole":
		return []string{"--workdir", dir}
	case "kitty":
		return []string{"--directory", dir}
	case "alacritty":
		return []string{"--working-directory", dir}
	case "wezterm":
		return []string{"start", "--cwd", dir}
	}
	return nil // x-terminal-emulator, xterm: cmd.Dir only
}

// FileManager builds the command that shows path in the file manager.
// Folder: opens the folder. File: on WSL opens Explorer with the file
// selected; on Linux opens the folder that contains it.
func (s Sys) FileManager(path string, isDir bool) (Launch, error) {
	if err := checkPath(path); err != nil {
		return Launch{}, err
	}
	switch s.Kind {
	case KindWSL:
		if s.Explorer == "" {
			return Launch{}, ErrNoTool
		}
		dir := path
		if !isDir {
			dir = filepath.Dir(path)
		}
		// explorer.exe hands the request to the already running Explorer, which
		// would resolve a relative path (".") from ITS folder — so the absolute
		// Windows path (C:\… or \\wsl.localhost\…) is always passed.
		// explorer.exe has its own parser ("," separates options and interop
		// adds no quotes without a space): the path is used only when it is
		// unambiguous.
		if s.wslPath != nil {
			if win, err := s.wslPath(path); err == nil && win != "" && !hasControl(win) && !strings.ContainsAny(win, `,;"`) && !hasSmartQuote(win) {
				if isDir {
					return Launch{Path: s.Explorer, Args: []string{win}, Dir: dir}, nil
				}
				return Launch{Path: s.Explorer, Args: []string{"/select," + win}, Dir: dir}, nil
			}
		}
		// path with "," ";" or quotes: last resort "." with the cwd in the folder
		return Launch{Path: s.Explorer, Args: []string{"."}, Dir: dir}, nil
	case KindGUI:
		if s.XdgOpen == "" {
			return Launch{}, ErrNoTool
		}
		if !isDir {
			path = filepath.Dir(path)
		}
		return Launch{Path: s.XdgOpen, Args: []string{path}, Dir: path}, nil
	}
	return Launch{}, ErrNoTool
}

// VSCode builds the command that opens path (file or folder) in VS Code.
func (s Sys) VSCode(path string, isDir bool) (Launch, error) {
	if err := checkPath(path); err != nil {
		return Launch{}, err
	}
	if !s.HasVSCode() {
		return Launch{}, ErrNoTool
	}
	dir := path
	if !isDir {
		dir = filepath.Dir(path)
	}
	return Launch{Path: s.Code, Args: []string{path}, Dir: dir}, nil
}

// WindowsPath converts an absolute Linux path into its Windows equivalent on WSL.
func (s Sys) WindowsPath(path string) (string, error) {
	if err := checkPath(path); err != nil {
		return "", err
	}
	if s.Kind != KindWSL || s.wslPath == nil {
		return "", ErrNoTool
	}
	return s.wslPath(path)
}

// SetClipboard writes text to the system clipboard (Windows clipboard on WSL,
// or wl-copy / xclip / xsel on Linux GUI).
//
// Text with control or bidi characters is refused with ErrUnsafeText; newline
// is accepted only as the separator between plain lines (several paths).
func (s Sys) SetClipboard(ctx context.Context, text string) error {
	for _, line := range strings.Split(text, "\n") {
		if HasUnsafeChars(line) {
			return ErrUnsafeText
		}
	}
	if s.Kind == KindWSL {
		return SetWindowsClipboard(ctx, text)
	}
	if s.ClipTool == "" {
		return ErrNoClipboard
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, s.ClipTool, s.ClipArgs...)
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run()
}
