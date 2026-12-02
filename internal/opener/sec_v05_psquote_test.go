package opener

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// SEC-1: PowerShell treats U+2018..U+201B as single quotes, so untrusted text
// must never be embedded in the script: it travels in an environment variable.
func TestSEC1_NoUntrustedTextInScript(t *testing.T) {
	evil := "/home/u/a’; Start-Process calc; ‘b.txt ‚x‛ 'y' \"z\" $(calc) `n"
	for name, script := range map[string]string{"clipboard": psClipboardScript, "open": psOpenScript} {
		for _, q := range []string{"‘", "’", "‚", "‛", "calc", "$(", "'y'"} {
			if strings.Contains(script, q) {
				t.Fatalf("%s script contains %q: %q", name, q, script)
			}
		}
		if !strings.Contains(script, "$env:NAVI_TXT") {
			t.Fatalf("%s script does not read the text from the environment", name)
		}
	}
	env := psEnv([]string{"A=1", "WSLENV=FOO/p", "NAVI_TXT=stale"}, evil)
	got := map[string]string{}
	for _, kv := range env {
		k, v, _ := strings.Cut(kv, "=")
		got[k] = v
	}
	if got["NAVI_TXT"] != evil || got["WSLENV"] != "NAVI_TXT:FOO/p" || got["A"] != "1" || len(env) != 3 {
		t.Fatalf("unexpected env: %q", env)
	}
	if env := psEnv(nil, "x"); env[0] != "WSLENV=NAVI_TXT" {
		t.Fatalf("unexpected env without WSLENV: %q", env)
	}
	if err := runPS(context.Background(), "exit 0", "a\x00b"); !errors.Is(err, ErrBadPath) {
		t.Errorf("NUL in the text: got %v, want ErrBadPath", err)
	}
}

func TestSmartQuoteWindowsPathChecks(t *testing.T) {
	for _, s := range []string{"a‘b", "a’b", "a‚b", "a‛b"} {
		if !hasSmartQuote(s) {
			t.Errorf("hasSmartQuote(%q) = false", s)
		}
	}
	if hasSmartQuote(`C:\Users\alex\file's.txt`) {
		t.Error("plain path flagged")
	}
	for _, name := range []string{"a’b", "a‘b", "a‚b", "a‛b"} {
		s := Sys{Kind: KindWSL, Explorer: "/mnt/c/Windows/explorer.exe",
			wslPath: func(string) (string, error) { return `\\wsl.localhost\U\home\` + name, nil }}
		l, err := s.FileManager("/home/"+name, true)
		if err != nil {
			t.Fatal(err)
		}
		if len(l.Args) != 1 || l.Args[0] != "." {
			t.Errorf("name %q: expected fallback to \".\", got %v", name, l.Args)
		}
	}
}

func TestHasUnsafeChars(t *testing.T) {
	for _, s := range []string{"a\nb", "a\rb", "a\x1bb", "a\x7fb", "a\u0085b", "a\u009bb", "a\u202eb", "a\u2066b", "a\u200fb", "a\u2028b"} {
		if !HasUnsafeChars(s) {
			t.Errorf("%q not flagged", s)
		}
	}
	for _, s := range []string{"/home/alex/café ação.txt", "日本語 [x] 'q' ‘q’"} {
		if HasUnsafeChars(s) {
			t.Errorf("%q flagged", s)
		}
	}
}

func TestSetClipboardRefusesControlChars(t *testing.T) {
	s := Sys{Kind: KindGUI, ClipTool: "/bin/true"}
	ctx := context.Background()
	for _, txt := range []string{"/a\x1b[31m", "/a\r/b", "/a\u202e/b", "/a\n/b\n\x07"} {
		if err := s.SetClipboard(ctx, txt); err != ErrUnsafeText {
			t.Errorf("%q: err = %v, want ErrUnsafeText", txt, err)
		}
	}
	if err := s.SetClipboard(ctx, "/a/b\n/c/d"); err != nil {
		t.Errorf("two plain paths refused: %v", err)
	}
}

// Integration (skipped without Windows PowerShell): the text reaches the script
// byte for byte through the environment, smart quotes included.
func TestSEC1_EnvRoundTripInPowerShell(t *testing.T) {
	if !IsWSL() {
		t.Skip("not WSL")
	}
	if _, err := powershell(); err != nil {
		t.Skip("no powershell.exe")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	txt := "a’; calc; ‘b ‚c‛ 'd' ação"
	if err := runPS(ctx, `if ($env:NAVI_TXT -ceq "a’; calc; ‘b ‚c‛ 'd' ação") { exit 0 } else { exit 4 }`, txt); err != nil {
		t.Fatalf("text did not round-trip: %v", err)
	}
}

func TestPsEnvDropsInheritedNaviTxtEntry(t *testing.T) {
	for _, in := range []string{"NAVI_TXT/p:FOO", "FOO:NAVI_TXT/p", "FOO:NAVI_TXT/l:BAR/u", "NAVI_TXT"} {
		env := psEnv([]string{"WSLENV=" + in}, "x")
		var w string
		for _, kv := range env {
			if v, ok := strings.CutPrefix(kv, "WSLENV="); ok {
				w = v
			}
		}
		n := 0
		for _, ent := range strings.Split(w, ":") {
			if name, _, _ := strings.Cut(ent, "/"); name == "NAVI_TXT" {
				n++
				if ent != "NAVI_TXT" {
					t.Errorf("%q: kept flagged entry %q", in, ent)
				}
			}
		}
		if n != 1 {
			t.Errorf("%q -> %q: NAVI_TXT appears %d times", in, w, n)
		}
	}
	if env := psEnv([]string{"WSLENV=FOO/p:BAR"}, "x"); env[len(env)-2] != "WSLENV=NAVI_TXT:FOO/p:BAR" {
		t.Errorf("other entries not preserved: %q", env)
	}
}

func TestHasUnsafeCharsInvisibleAndInvalidUTF8(t *testing.T) {
	for _, s := range []string{"a\u200bb", "a\u2060b", "a\ufeffb", "a\xffb", "a\xc3"} {
		if !HasUnsafeChars(s) {
			t.Errorf("%q not flagged", s)
		}
	}
	if HasUnsafeChars("/home/alex/café 日本語.txt") {
		t.Error("plain name flagged")
	}
}

// ZWNJ/ZWJ are allowed: composed emoji (family, flags with ZWJ) and some
// scripts need them, and they cannot change what a terminal or shell does.
func TestHasUnsafeCharsAllowsJoiners(t *testing.T) {
	for _, s := range []string{"family \U0001F468\u200d\U0001F469\u200d\U0001F467.png", "a\u200cb"} {
		if HasUnsafeChars(s) {
			t.Errorf("%q should be allowed", s)
		}
	}
}
