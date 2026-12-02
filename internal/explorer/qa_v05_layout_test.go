package explorer

// QA v0.5: layout of the two-row top bar and consistency between what is drawn
// and where the zones (click targets) are registered.

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/i18n"
)

var qaSizes = [][2]int{{40, 10}, {60, 15}, {80, 24}, {100, 30}, {120, 35}, {200, 50}}

func qaFits(t *testing.T, name, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Errorf("%s %dx%d: %d lines, want exactly %d", name, w, h, len(lines), h)
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%s %dx%d: line %d has width %d > %d: %q", name, w, h, i, lw, w, ansi.Strip(l))
		}
	}
}

// The base screen, the help popup and the file menu fill exactly the terminal.
func TestQAV05LayoutFitsExactly(t *testing.T) {
	for _, sz := range qaSizes {
		w, h := sz[0], sz[1]
		m := sized(New(mkTree(t)), w, h)
		qaFits(t, "base", render(m), w, h)
		m.helpOpen = true
		qaFits(t, "help", render(m), w, h)
		m.helpOpen = false
		m.menu = m.fileMenu(8, 1)
		qaFits(t, "filemenu", render(m), w, h)
	}
}

// The two-row top bar: row 0 = title + File menu, row 1 = history/path/search.
func TestQAV05TopBarRows(t *testing.T) {
	for _, sz := range qaSizes[1:] {
		m := sized(New(mkTree(t)), sz[0], sz[1])
		lines := strings.Split(render(m), "\n")
		if !strings.Contains(lines[0], "navi") || !strings.Contains(lines[0], "File") {
			t.Errorf("%dx%d: row 0 should hold title + File menu: %q", sz[0], sz[1], lines[0])
		}
		if strings.Contains(lines[1], "File ▾") {
			t.Errorf("%dx%d: File menu duplicated in row 1", sz[0], sz[1])
		}
		z := zone.Get(m.fileMenuBtnID())
		if z.IsZero() || z.StartY != 0 {
			t.Errorf("%dx%d: File button zone not on row 0: %+v", sz[0], sz[1], z)
		}
	}
}

// What is drawn must be where the zone says (a mismatch makes clicks miss).
func TestQAV05HelpCloseZoneMatchesDisplay(t *testing.T) {
	for _, sz := range qaSizes {
		for _, lang := range []string{"en", "pt-BR"} {
			i18n.SetLanguage(lang)
			t.Cleanup(func() { i18n.SetLanguage("en") })
			w, h := sz[0], sz[1]
			m := sized(New(mkTree(t)), w, h)
			m.helpOpen = true
			lines := strings.Split(render(m), "\n")
			label := "Close"
			if lang == "pt-BR" {
				label = "Fechar"
			}
			row, col := -1, -1
			for i, l := range lines {
				if c := strings.Index(l, label+"  Esc"); c >= 0 {
					row, col = i, ansi.StringWidth(l[:c])
				}
			}
			if row < 0 {
				t.Errorf("%s %dx%d: Close button not drawn", lang, w, h)
				continue
			}
			z := zone.Get(m.helpCloseID())
			if z.IsZero() || z.StartY != row || col < z.StartX || col > z.EndX {
				t.Errorf("%s %dx%d: drawn at (%d,%d) but zone is %+v", lang, w, h, col, row, z)
			}
		}
	}
}
