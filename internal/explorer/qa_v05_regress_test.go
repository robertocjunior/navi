package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

// Copy path end to end with real files: control characters in a name are
// refused with a translated message (both formats, both languages); smart
// quotes and accents are plain text and are copied verbatim.
func TestQAV05CopyPathRealNames(t *testing.T) {
	origCfg := config.Get()
	t.Cleanup(func() { config.Set(origCfg); i18n.SetLanguage("en") })
	d := t.TempDir()
	names := map[string]bool{ // name -> must be refused
		"it’s “quoted”.txt": false,
		"a‘b.txt":           false,
		"café ç.txt":        false,
		"new\nline.txt":     true,
		"esc\x1b[31m.txt":   true,
		"bidi‮gnp.txt":      true,
		"c1\u0085.txt":      true,
	}
	for n := range names {
		if err := os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644); err != nil {
			t.Skipf("filesystem refuses %q: %v", n, err)
		}
	}
	checks := 0
	for _, wsl := range []bool{false, true} {
		for _, winFmt := range []bool{false, true} {
			if winFmt && !wsl {
				continue
			}
			for _, lang := range []string{"en", "pt-BR"} {
				i18n.SetLanguage(lang)
				c := config.Defaults()
				if winFmt {
					c.CopyPathFormat = "windows"
				}
				config.Set(c)
				env := envFor(wsl, map[string]string{"DISPLAY": ":0"}, "xclip", "wt.exe", "explorer.exe")
				installSys(t, opener.DetectWith(env))
				copied := installFakeClipboard(t, nil)
				m := sized(New(d), 100, 30)
				for n, refuse := range names {
					before := len(*copied)
					m.cursor = IndexOf(m.entries, n)
					if m.cursor < 0 {
						t.Fatalf("%q not listed", n)
					}
					m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
					m = drain(m, cmd)
					got := len(*copied) - before
					checks++
					switch {
					case refuse && (got != 0 || !m.msgErr || !strings.Contains(m.msg, i18n.T("sys.err_unsafe_text"))):
						t.Errorf("wsl=%v win=%v %s %q: copied=%d msg=%q err=%v, want translated refusal", wsl, winFmt, lang, n, got, m.msg, m.msgErr)
					case !refuse && (got != 1 || m.msgErr || !strings.Contains((*copied)[len(*copied)-1], n)):
						t.Errorf("wsl=%v win=%v %s %q: copied=%d msg=%q err=%v, want verbatim copy", wsl, winFmt, lang, n, got, m.msg, m.msgErr)
					}
				}
			}
		}
	}
	if checks != 3*7*2 {
		t.Errorf("ran %d checks, want %d", checks, 3*7*2)
	}
	if i18n.T("sys.err_unsafe_text") == "sys.err_unsafe_text" {
		t.Error("refusal key missing")
	}
	i18n.SetLanguage("pt-BR")
	if got := i18n.T("sys.err_unsafe_text"); got == "the path has control or invisible characters" {
		t.Error("refusal not translated to pt-BR")
	}
}
