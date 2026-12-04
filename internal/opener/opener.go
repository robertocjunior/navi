// Package opener opens files: on WSL it tries the Windows default app for the
// format; otherwise (or if that fails) it uses a Linux terminal editor — the
// one set in the settings, else nano.
//
// The package never produces UI text: failures are sentinel errors (ErrXxx)
// that the caller translates. Error() strings are English.
package opener

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/robertocjunior/navi/internal/config"
)

// IsWSL reports whether the process runs inside WSL with Windows interop enabled.
func IsWSL() bool {
	if _, err := os.Stat("/proc/sys/fs/binfmt_misc/WSLInterop"); err == nil {
		return true
	}
	b, err := os.ReadFile("/proc/sys/kernel/osrelease")
	return err == nil && strings.Contains(strings.ToLower(string(b)), "microsoft")
}

// dangerousExt are extensions that Windows EXECUTES when "opening". For safety
// these files are never opened on Windows by a double click.
var dangerousExt = map[string]bool{
	".exe": true, ".com": true, ".bat": true, ".cmd": true, ".ps1": true, ".psm1": true,
	".vbs": true, ".vbe": true, ".js": true, ".jse": true, ".wsf": true, ".wsh": true,
	".msi": true, ".msp": true, ".scr": true, ".pif": true, ".lnk": true, ".url": true,
	".hta": true, ".cpl": true, ".jar": true, ".reg": true, ".appref-ms": true,
	".application": true, ".msc": true, ".gadget": true, ".inf": true, ".scf": true,
	".sct": true, ".chm": true, ".settingcontent-ms": true, ".library-ms": true,
	// script interpreters commonly associated on developer machines
	".py": true, ".pyw": true, ".pyz": true, ".pyzw": true, ".pyc": true, ".pyo": true,
	".pl": true, ".rb": true, ".tcl": true, ".ws": true, ".ps1xml": true, ".psc1": true,
	".psd1": true, ".pssc": true, ".cdxml": true, ".mshxml": true, ".msh": true, ".msh1": true,
	".msh2": true, ".mshxml1": true, ".msh1xml": true, ".msh2xml": true,
	// installers, packages and shortcuts
	".appx": true, ".appxbundle": true, ".msix": true, ".msixbundle": true,
	".appinstaller": true, ".mst": true, ".diagcab": true, ".vsix": true, ".xbap": true,
	".website": true, ".application-ms": true, ".ins": true, ".isp": true, ".job": true,
	// disk images (mounting bypasses Mark-of-the-Web) and remote sessions
	".iso": true, ".img": true, ".vhd": true, ".vhdx": true, ".rdp": true,
	// themes and search connectors (can leak NTLM credentials)
	".theme": true, ".themepack": true, ".deskthemepack": true,
	".search-ms": true, ".searchconnector-ms": true,
	// Office add-ins, macro-enabled formats and Access executables
	".xll": true, ".xlam": true, ".ppam": true, ".mde": true, ".accde": true, ".ade": true, ".adp": true,
	".docm": true, ".xlsm": true, ".pptm": true, ".dotm": true, ".xltm": true, ".potm": true,
	// other handlers, scriptlets and libraries that run code
	".hlp": true, ".mmc": true, ".shb": true, ".shs": true, ".vb": true, ".jnlp": true,
	".wsc": true, ".ps2": true, ".ps2xml": true, ".dll": true, ".ocx": true,
}

// baseComponent returns the final path component of name, splitting on both
// POSIX '/' and Windows '\' separators.
func baseComponent(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		return name[i+1:]
	}
	return name
}

// IsDangerousOnWindows reports whether opening name on Windows would run code.
// NTFS Alternate Data Stream suffixes (":...") and trailing dots/spaces are
// stripped first because Win32 strips them ("a.exe::$DATA" or "a.exe." opens
// "a.exe").
func IsDangerousOnWindows(name string) bool {
	base := baseComponent(name)
	if i := strings.IndexByte(base, ':'); i >= 0 {
		base = base[:i]
	}
	base = strings.TrimRight(base, ". ")
	return dangerousExt[strings.ToLower(filepath.Ext(base))]
}

// Errors returned by this package (match with errors.Is).
var (
	// ErrDangerous: the file was not opened on Windows because it is executable.
	ErrDangerous = errors.New("Windows executable type: not opened for safety")
	// ErrNoPowerShell: powershell.exe was not found.
	ErrNoPowerShell = errors.New("powershell.exe not found")
	// ErrNoEditor: no terminal editor was found.
	ErrNoEditor = errors.New("no editor found (install nano)")
	// ErrInline: an interactive command cannot be detached.
	ErrInline = errors.New("interactive command cannot be detached")
)

// Untrusted text (file names, paths) is never embedded in a PowerShell script:
// PowerShell treats the Unicode quotes U+2018..U+201B like ASCII single quotes,
// so escaping cannot be relied upon. The text travels in an environment
// variable (WSLENV carries it to Windows as UTF-16) and the script only reads
// $env:NAVI_TXT. This also works in PowerShell's ConstrainedLanguage mode,
// where .NET method calls (e.g. base64 decoding) are blocked by policy.
const (
	psTextVar = "NAVI_TXT"

	// psOpenScript opens $env:NAVI_TXT with the associated app and exits with
	// code 0 on success and 1 if Windows cannot open it.
	psOpenScript = "$ErrorActionPreference='Stop'; try { Start-Process -FilePath $env:" + psTextVar +
		" ; exit 0 } catch { [Console]::Error.WriteLine($_.Exception.Message); exit 1 }"

	psClipboardScript = "$ErrorActionPreference='Stop'; Set-Clipboard -Value $env:" + psTextVar
)

// psEnv returns env with text exported to PowerShell as NAVI_TXT.
func psEnv(env []string, text string) []string {
	out := make([]string, 0, len(env)+2)
	wslenv := psTextVar
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, psTextVar+"="):
		case strings.HasPrefix(kv, "WSLENV="):
			// drop any inherited entry for our variable (NAVI_TXT, NAVI_TXT/p, ...)
			// so the value is neither duplicated nor path-translated
			for _, ent := range strings.Split(strings.TrimPrefix(kv, "WSLENV="), ":") {
				name, _, _ := strings.Cut(ent, "/")
				if ent != "" && name != psTextVar {
					wslenv += ":" + ent
				}
			}
		default:
			out = append(out, kv)
		}
	}
	return append(out, "WSLENV="+wslenv, psTextVar+"="+text)
}

// encodePS encodes the script for -EncodedCommand (UTF-16LE + base64), which
// avoids any quoting/escaping issue on the Windows command line.
func encodePS(script string) string {
	u := utf16.Encode([]rune(script))
	b := make([]byte, len(u)*2)
	for i, c := range u {
		b[2*i], b[2*i+1] = byte(c), byte(c>>8)
	}
	return base64.StdEncoding.EncodeToString(b)
}

func powershell() (string, error) {
	if p, err := exec.LookPath("powershell.exe"); err == nil && filepath.IsAbs(p) {
		return p, nil
	}
	for _, p := range []string{
		"/mnt/c/Windows/System32/WindowsPowerShell/v1.0/powershell.exe",
		"/mnt/c/WINDOWS/System32/WindowsPowerShell/v1.0/powershell.exe",
	} {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", ErrNoPowerShell
}

// OpenOnWindows opens path (absolute Linux path) in the Windows default app.
// It blocks until Windows accepts or refuses to open it (it does not wait for
// the app to close).
func OpenOnWindows(ctx context.Context, path string) error {
	if !filepath.IsAbs(path) {
		return ErrBadPath
	}
	if IsDangerousOnWindows(path) {
		return ErrDangerous
	}
	realPath, err := filepath.EvalSymlinks(path)
	if err != nil {
		return err
	}
	fi, err := os.Stat(realPath)
	if err != nil {
		return err
	}
	if !fi.Mode().IsRegular() {
		return ErrBadPath
	}
	if IsDangerousOnWindows(realPath) {
		return ErrDangerous
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()

	out, err := exec.CommandContext(ctx, "/usr/bin/wslpath", "-w", realPath).Output()
	if err != nil {
		return fmt.Errorf("wslpath: %w", err)
	}
	winPath := strings.TrimRight(string(out), "\r\n")
	if IsDangerousOnWindows(baseComponent(winPath)) {
		return ErrDangerous
	}

	return runPS(ctx, psOpenScript, winPath)
}

// runPS runs script in Windows PowerShell; error if the exit code != 0. text
// (may be empty) is exposed to the script as $env:NAVI_TXT.
func runPS(ctx context.Context, script, text string) error {
	if strings.ContainsRune(text, 0) {
		return ErrBadPath
	}
	ps, err := powershell()
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, ps, "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass",
		"-EncodedCommand", encodePS(script))
	cmd.Env = psEnv(os.Environ(), text)
	cmd.Dir = "/mnt/c" // avoids the UNC warning when the cwd is on the Linux FS
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(firstLine(stderr.String()))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// EditorCommand returns the terminal editor command for path: the "editor"
// setting (config.Get().Editor) when set and found; else nano; else $VISUAL /
// $EDITOR; else vi. No shell is involved: the command line is split into
// fields and the program must resolve to an absolute path.
func EditorCommand(path string) (*exec.Cmd, error) {
	return editorCommand(config.Get().Editor, path)
}

func editorCommand(preferred, path string) (*exec.Cmd, error) {
	if c := fieldsCommand(preferred, path); c != nil {
		return c, nil
	}
	if c := fieldsCommand("nano", path); c != nil {
		return c, nil
	}
	for _, env := range []string{"VISUAL", "EDITOR"} {
		if c := fieldsCommand(os.Getenv(env), path); c != nil {
			return c, nil
		}
	}
	if c := fieldsCommand("vi", path); c != nil {
		return c, nil
	}
	return nil, ErrNoEditor
}

// fieldsCommand splits line into fields like $EDITOR ("micro -flag") and
// returns the command with path appended, or nil when line is empty or the
// program is not found as an absolute path.
func fieldsCommand(line, path string) *exec.Cmd {
	f := strings.Fields(line)
	if len(f) == 0 {
		return nil
	}
	p, err := exec.LookPath(f[0])
	if err != nil || !filepath.IsAbs(p) {
		return nil
	}
	return exec.Command(p, append(f[1:], path)...)
}

// SetWindowsClipboard puts text on the Windows clipboard (WSL).
func SetWindowsClipboard(ctx context.Context, text string) error {
	return runPS(ctx, psClipboardScript, text)
}
