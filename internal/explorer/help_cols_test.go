package explorer

import (
	"testing"

	"github.com/robertocjunior/navi/internal/i18n"
)

func TestColumnHeightsMatchRenderedColumns(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		i18n.SetLanguage(lang)
		lines := allHelpLines()
		for _, inner := range []int{40, 60, 80, 100, 140, 200} {
			for _, wrap := range []bool{false, true} {
				cw := (inner - 3) / 2
				lh, rh := columnHeights(lines, cw, wrap)
				for i := 1; i < len(lines); i++ {
					if got, want := lh[i], len(helpColumn(lines[:i], cw, wrap)); got != want {
						t.Fatalf("%s inner=%d wrap=%v cut=%d: left %d != %d", lang, inner, wrap, i, got, want)
					}
					if got, want := rh[i], len(helpColumn(lines[i:], cw, wrap)); got != want {
						t.Fatalf("%s inner=%d wrap=%v cut=%d: right %d != %d", lang, inner, wrap, i, got, want)
					}
				}
			}
		}
	}
	i18n.SetLanguage("en")
}

func TestHelpBoxCacheFollowsSizeAndLanguage(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 35)
	a := m.helpBox(118, 35)
	if b := m.helpBox(118, 35); a != b {
		t.Fatal("cached render differs")
	}
	if c := m.helpBox(80, 20); c == a {
		t.Error("size change served a stale box")
	}
	i18n.SetLanguage("pt-BR")
	defer i18n.SetLanguage("en")
	if d := m.helpBox(118, 35); d == a {
		t.Error("language change served a stale box")
	}
}
