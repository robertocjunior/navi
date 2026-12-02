package explorer

// QA v0.5: shortcuts that depend on how the terminal encodes the key are fed
// through a real tea.Program input parser, not synthetic tea.KeyMsg values.

import (
	"io"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/opener"
)

type qaProbe struct {
	m    Model
	mu   *sync.Mutex
	seen *[]string
}

func (p qaProbe) Init() tea.Cmd { return nil }
func (p qaProbe) View() string  { return "" }
func (p qaProbe) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if _, ok := msg.(OpenSettingsMsg); ok {
		p.mu.Lock()
		*p.seen = append(*p.seen, "settings")
		p.mu.Unlock()
		return p, nil
	}
	if _, ok := msg.(tea.WindowSizeMsg); ok {
		var cmd tea.Cmd
		p.m, cmd = p.m.Update(msg)
		return p, cmd
	}
	var cmd tea.Cmd
	p.m, cmd = p.m.Update(msg)
	if cmd != nil {
		// run the command like the runtime would, to catch OpenSettingsMsg
		if r := cmd(); r != nil {
			if _, ok := r.(OpenSettingsMsg); ok {
				p.mu.Lock()
				*p.seen = append(*p.seen, "settings")
				p.mu.Unlock()
			}
		}
	}
	return p, nil
}

// qaFeed sends raw terminal bytes through bubbletea's input parser and reports
// whether the explorer asked to open the settings.
func qaFeed(t *testing.T, raw string) bool {
	t.Helper()
	pr, pw := io.Pipe()
	var mu sync.Mutex
	var seen []string
	prog := tea.NewProgram(qaProbe{m: sized(New(mkTree(t)), 100, 30), mu: &mu, seen: &seen},
		tea.WithInput(pr), tea.WithOutput(io.Discard))
	done := make(chan struct{})
	go func() { _, _ = prog.Run(); close(done) }()
	time.Sleep(200 * time.Millisecond)
	_, _ = pw.Write([]byte(raw))
	time.Sleep(300 * time.Millisecond)
	prog.Quit()
	<-done
	_ = pw.Close()
	mu.Lock()
	defer mu.Unlock()
	return len(seen) > 0
}

func TestQAV05SettingsShortcutEncodings(t *testing.T) {
	for name, raw := range map[string]string{
		"Alt+,":                      "\x1b,",
		"Ctrl+, (xterm modifyOther)": "\x1b[27;5;44~",
		"Ctrl+, (CSI u)":             "\x1b[44;5u",
	} {
		if !qaFeed(t, raw) {
			t.Errorf("%s (%q) did not open the settings", name, raw)
		}
	}
	if qaFeed(t, "x") {
		t.Error("a plain key opened the settings")
	}
}

// Copy path (Alt+C / Ctrl+Shift+C) in every encoding a terminal may use.
func TestQAV05CopyPathShortcutEncodings(t *testing.T) {
	for name, raw := range map[string]string{
		"Alt+C":                         "\x1bc",
		"Ctrl+Shift+C (modifyOther, c)": "\x1b[27;6;99~",
		"Ctrl+Shift+C (modifyOther, C)": "\x1b[27;6;67~",
		"Ctrl+Shift+C (CSI u, c)":       "\x1b[99;6u",
		"Ctrl+Shift+C (CSI u, C)":       "\x1b[67;6u",
	} {
		installSys(t, opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xclip")))
		copied := installFakeClipboard(t, nil)
		qaFeed(t, raw)
		if len(*copied) == 0 {
			t.Errorf("%s (%q) did not copy the path", name, raw)
		}
	}
}
