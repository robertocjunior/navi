package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
)

func TestHelpKeys(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 30)
	for _, k := range []tea.KeyMsg{
		{Type: tea.KeyRunes, Runes: []rune("?")},
		{Type: tea.KeyF1},
	} {
		m, _ = m.Update(k)
		if !m.helpOpen {
			t.Fatalf("%q did not open help", k.String())
		}
		if !strings.Contains(ansi.Strip(m.View()), "navi — Help") {
			t.Fatal("popup not rendered")
		}
		m = key(m, "q") // with help open, q closes it (does not quit)
		if m.helpOpen {
			t.Fatal("q did not close help")
		}
	}
	// navigation keys are blocked while help is open
	m = key(m, "?")
	dir := m.dir
	m = key(m, "backspace")
	if m.dir != dir {
		t.Error("navigated with help open")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.helpOpen {
		t.Error("Esc did not close")
	}
}

func TestHelpMouse(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 40)
	render(m)
	m = click(t, m, m.helpBtnID())
	if !m.helpOpen {
		t.Fatal("button did not open help")
	}
	render(m)
	m = click(t, m, m.helpCloseID())
	if m.helpOpen {
		t.Fatal("Close did not close")
	}
	m = key(m, "?")
	render(m)
	m, _ = m.Update(tea.MouseMsg{X: 0, Y: 39, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.helpOpen {
		t.Error("click outside the popup did not close")
	}
	// click inside the popup (off the button) keeps it open
	m = key(m, "?")
	render(m)
	z := zone.Get(m.helpBoxID())
	m, _ = m.Update(tea.MouseMsg{X: z.StartX + 3, Y: z.StartY + 3, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if !m.helpOpen {
		t.Error("click inside the popup closed it")
	}
}

func TestFooterDetails(t *testing.T) {
	d := mkTree(t)
	if err := os.Symlink("file.txt", filepath.Join(d, "atalho")); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 30)
	sel := func(name string) string {
		m.cursor = IndexOf(m.entries, name)
		m.fix()
		return ansi.Strip(m.renderDetails(120))
	}
	if s := sel("file.txt"); !strings.Contains(s, "file.txt · 5 B · -rw") || !strings.Contains(s, "modified") {
		t.Errorf("file: %q", s)
	}
	if s := sel("alpha"); !strings.Contains(s, "alpha/ · folder · d") {
		t.Errorf("folder: %q", s)
	}
	if s := sel("atalho"); !strings.Contains(s, "→ file.txt") {
		t.Errorf("link: %q", s)
	}
	m.cursor = 0
	if s := ansi.Strip(m.renderDetails(120)); !strings.Contains(s, "parent folder") {
		t.Errorf("..: %q", s)
	}
	if s := ansi.Strip(m.renderDetails(120)); !strings.HasSuffix(strings.TrimRight(s, " "), helpLabel()) {
		t.Errorf("help button not in the corner: %q", s)
	}
}

func TestHelpFitsScreen(t *testing.T) {
	m := key(New(mkTree(t)), "?")
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {40, 10}, {20, 5}, {5, 2}} {
		m = sized(m, sz[0], sz[1])
		checkFits(t, zone.Scan(m.View()), sz[0], sz[1])
	}
}

// TestHelpOverlayKeepsZones ensures rendering the help overlay does not clear
// the modal's zones between mouse press and release (or on a double-click).
func TestHelpOverlayKeepsZones(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 30)
	m = key(m, "?")
	render(m)
	z := zone.Get(m.helpBoxID())
	if z.IsZero() {
		t.Fatal("help box zone missing")
	}
	inX, inY := z.StartX+3, z.StartY+3
	for i := 0; i < 2; i++ {
		m, _ = m.Update(tea.MouseMsg{X: inX, Y: inY, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		zone.Scan(m.View()) // simulate Bubble Tea's View() before Release without waiting
		m, _ = m.Update(tea.MouseMsg{X: inX, Y: inY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
		zone.Scan(m.View())
		if !m.helpOpen {
			t.Fatalf("click %d inside help box closed help", i+1)
		}
	}
}
