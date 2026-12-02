package explorer

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// withConfig installs the defaults changed by f for the duration of the test.
func withConfig(t *testing.T, f func(*config.Config)) {
	t.Helper()
	c := config.Defaults()
	f(&c)
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
}

// withLanguage switches the UI language for the duration of the test.
func withLanguage(t *testing.T, code string) {
	t.Helper()
	i18n.SetLanguage(code)
	t.Cleanup(func() { i18n.SetLanguage("en") })
}

func TestCoreShowHiddenSetting(t *testing.T) {
	d := mkTree(t)
	if err := os.WriteFile(filepath.Join(d, ".secret"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if IndexOf(New(d).entries, ".secret") >= 0 {
		t.Fatal("hidden file shown with the default settings")
	}
	withConfig(t, func(c *config.Config) { c.ShowHidden = true })
	m := New(d)
	if !m.showHidden || !m.tree.ShowHidden || IndexOf(m.entries, ".secret") < 0 {
		t.Fatal("show_hidden=true should show hidden files from the start")
	}
}

func TestCoreSidebarSettings(t *testing.T) {
	d := mkTree(t)
	if sw := sized(New(d), 100, 30).sideWidth(); sw != 30 {
		t.Fatalf("default sidebar width = %d, want 30", sw)
	}
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 50 })
	m := sized(New(d), 100, 30)
	if sw := m.sideWidth(); sw != 50 {
		t.Fatalf("sidebar_width=50 on 100 columns = %d, want 50", sw)
	}
	if m.listWidth() < 30 {
		t.Fatalf("list too narrow: %d", m.listWidth())
	}
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 15 })
	if sw := sized(New(d), 200, 30).sideWidth(); sw != 30 {
		t.Fatalf("sidebar_width=15 on 200 columns = %d, want 30", sw)
	}
	withConfig(t, func(c *config.Config) { c.ShowSidebar = false })
	m = sized(New(d), 120, 30)
	if m.sideWidth() != 0 || m.listWidth() != 120 {
		t.Fatalf("show_sidebar=false: side %d list %d", m.sideWidth(), m.listWidth())
	}
	if v := ansi.Strip(m.View()); strings.Contains(v, "Folders") {
		t.Error("the tree title should not render without the sidebar")
	}
}

func TestCoreDateFormatSetting(t *testing.T) {
	ts := time.Date(2026, time.December, 1, 9, 29, 0, 0, time.Local)
	if got := fmtListDate(ts); got != "Dec 1, 2026 09:29" {
		t.Errorf("en locale date = %q", got)
	}
	withLanguage(t, "pt-BR")
	if got := fmtListDate(ts); got != "01/12/2026 09:29" {
		t.Errorf("pt-BR locale date = %q", got)
	}
	if dateCol() != 17 {
		t.Errorf("pt-BR date column = %d, want 17", dateCol())
	}
	withConfig(t, func(c *config.Config) { c.DateFormat = "iso" })
	if got := fmtListDate(ts); got != "2026-12-01 09:29" {
		t.Errorf("iso date = %q", got)
	}
	i18n.SetLanguage("en")
	if got := fmtListDate(ts); got != "2026-12-01 09:29" {
		t.Errorf("iso date (en) = %q", got)
	}
}

// TestCoreDateColumnFits checks that the date column of every format fits
// the widest date and the list rows keep the screen width.
func TestCoreDateColumnFits(t *testing.T) {
	d := mkTree(t)
	for _, lang := range []string{"en", "pt-BR"} {
		for _, df := range []string{"locale", "iso"} {
			i18n.SetLanguage(lang)
			c := config.Defaults()
			c.DateFormat = df
			config.Set(c)
			wide := time.Date(2026, time.September, 28, 23, 59, 0, 0, time.Local).Format(listDateLayout())
			if lipgloss.Width(wide)+1 > dateCol() {
				t.Errorf("%s/%s: %q doesn't fit in %d", lang, df, wide, dateCol())
			}
			m := sized(New(d), 100, 20)
			for i, l := range strings.Split(m.View(), "\n") {
				if w := ansi.StringWidth(l); w > 100 {
					t.Errorf("%s/%s: line %d has width %d", lang, df, i, w)
				}
			}
		}
	}
	i18n.SetLanguage("en")
	config.Set(config.Defaults())
}

func TestCoreSizeUnitsSetting(t *testing.T) {
	cases := map[int64]string{500: "500 B", 1536: "1.5 KB", 1048576: "1.0 MB"}
	for in, want := range cases {
		if got := HumanSize(in); got != want {
			t.Errorf("binary HumanSize(%d) = %q, want %q", in, got, want)
		}
	}
	withConfig(t, func(c *config.Config) { c.SizeUnits = "decimal" })
	cases = map[int64]string{999: "999 B", 1000: "1.0 kB", 1536: "1.5 kB", 1500000: "1.5 MB", 25000: "25 kB"}
	for in, want := range cases {
		if got := HumanSize(in); got != want {
			t.Errorf("decimal HumanSize(%d) = %q, want %q", in, got, want)
		}
	}
	if got := sizeText(1500); got != "1.5 kB (1,500 bytes)" {
		t.Errorf("decimal sizeText = %q", got)
	}
	withLanguage(t, "pt-BR")
	if got := sizeText(1500); got != "1,5 kB (1.500 bytes)" {
		t.Errorf("pt-BR sizeText = %q", got)
	}
}

func TestCoreLongDateIsLocaleAware(t *testing.T) {
	ts := time.Date(2026, time.December, 1, 9, 29, 12, 0, time.Local)
	if got := fmtDate(ts); got != "December 1, 2026, 09:29:12" {
		t.Errorf("en = %q", got)
	}
	withLanguage(t, "pt-BR")
	if got := fmtDate(ts); got != "1 de dezembro de 2026, 09:29:12" {
		t.Errorf("pt-BR = %q", got)
	}
	if got := fmtDate(time.Time{}); got != "—" {
		t.Errorf("zero = %q", got)
	}
}

func TestCoreOpenWithWindowsSetting(t *testing.T) {
	f := &fakeOpen{wsl: true}
	installFake(t, f)
	withConfig(t, func(c *config.Config) { c.OpenWithWindows = false })
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m.fix()
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || f.edPath != filepath.Join(d, "file.txt") || f.winPath != "" {
		t.Fatalf("open_with_windows=false should open the editor: editor=%q win=%q", f.edPath, f.winPath)
	}
	if m.msg != "" {
		t.Errorf("unexpected message %q", m.msg)
	}
}

func TestCoreDoubleClickSetting(t *testing.T) {
	if doubleClickWindow() != 500*time.Millisecond {
		t.Fatalf("default = %v", doubleClickWindow())
	}
	withConfig(t, func(c *config.Config) { c.DoubleClickMs = 200 })
	m := New(mkTree(t))
	now := time.Now()
	m.now = func() time.Time { return now }
	m.remember("x")
	now = now.Add(300 * time.Millisecond)
	if m.isDouble("x") {
		t.Error("300ms must not be a double click with double_click_ms=200")
	}
	config.Set(config.Defaults())
	if !m.isDouble("x") {
		t.Error("300ms must be a double click with the default 500ms")
	}
}

func TestCoreSearchMaxResultsSetting(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < 150; i++ {
		if err := os.WriteFile(filepath.Join(d, fmt.Sprintf("f%03d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	withConfig(t, func(c *config.Config) { c.SearchMaxResults = 100 })
	if searchLimit() != 100 {
		t.Fatalf("searchLimit = %d", searchLimit())
	}
	q, err := parseQuery("f")
	if err != nil {
		t.Fatal(err)
	}
	ch := make(chan tea.Msg, 4)
	go searchWalk(context.Background(), 1, d, q, false, searchLimit(), ch)
	n, truncated := 0, false
	for msg := range ch {
		b := msg.(searchBatchMsg)
		n += len(b.entries)
		truncated = truncated || b.truncated
	}
	if n != 100 || !truncated {
		t.Fatalf("results %d truncated %v, want 100 and true", n, truncated)
	}
}

func TestCoreAccentRebuildsStyles(t *testing.T) {
	t.Cleanup(func() { ui.ApplyAccent(ui.DefaultAccent) })
	ui.ApplyAccent("#AA0000")
	if got := iconStyle.GetForeground(); got != lipgloss.Color("#AA0000") {
		t.Errorf("iconStyle foreground = %v", got)
	}
	if got := menuHot.GetBackground(); got != lipgloss.Color("#AA0000") {
		t.Errorf("menuHot background = %v", got)
	}
	if got := popupStyle.GetBorderTopForeground(); got != lipgloss.Color("#AA0000") {
		t.Errorf("popupStyle border = %v", got)
	}
	if got := bandFill.GetBackground(); got != lipgloss.Color(ui.Darken("#AA0000", 0.75)) {
		t.Errorf("bandFill background = %v", got)
	}
	if got := markedRow.GetBackground(); got != lipgloss.Color(ui.Darken("#AA0000", 0.5)) {
		t.Errorf("markedRow background = %v", got)
	}
	ui.ApplyAccent(ui.DefaultAccent)
	if got := bandFill.GetBackground(); got != lipgloss.Color(bandDefault) {
		t.Errorf("default bandFill background = %v", got)
	}
	if got := markedRow.GetBackground(); got != lipgloss.Color(markedDefault) {
		t.Errorf("default markedRow background = %v", got)
	}
}

// TestCorePortugueseUI renders the main screen in pt-BR as a smoke test of
// the catalog wiring.
func TestCorePortugueseUI(t *testing.T) {
	withLanguage(t, "pt-BR")
	m := sized(New(mkTree(t)), 120, 30)
	v := ansi.Strip(m.View())
	for _, want := range []string{"Pastas", "Nome", "Tamanho", "Modificado", "F1 Ajuda", "Pesquisar em"} {
		if !strings.Contains(v, want) {
			t.Errorf("pt-BR screen without %q", want)
		}
	}
	m.helpOpen = true
	if v := ansi.Strip(m.View()); !strings.Contains(v, "tipo:pasta") {
		t.Error("pt-BR help should document the Portuguese search keywords")
	}
	i18n.SetLanguage("en")
	if v := ansi.Strip(m.View()); !strings.Contains(v, "type:folder") {
		t.Error("English help should document the English search keywords")
	}
}

// TestCoreSearchKeywordsBothLanguages: the filters work in both languages
// regardless of the UI language.
func TestCoreSearchKeywordsBothLanguages(t *testing.T) {
	for _, lang := range []string{"en", "pt-BR"} {
		i18n.SetLanguage(lang)
		for _, q := range []string{"type:folder", "tipo:pasta", "kind:dir"} {
			if mt, err := parseQuery(q); err != nil || mt.kind != "dir" {
				t.Errorf("%s %q: kind %q err %v", lang, q, mt.kind, err)
			}
		}
		for _, q := range []string{"type:file", "tipo:arquivo"} {
			if mt, err := parseQuery(q); err != nil || mt.kind != "file" {
				t.Errorf("%s %q: kind %q err %v", lang, q, mt.kind, err)
			}
		}
		for _, q := range []string{"size:>1KB", "tamanho:>1KB"} {
			if mt, err := parseQuery(q); err != nil || mt.minSize != 1024 {
				t.Errorf("%s %q: min %d err %v", lang, q, mt.minSize, err)
			}
		}
	}
	i18n.SetLanguage("en")
	if _, err := parseQuery("type:x"); err == nil || err.Error() != "type: use folder or file" {
		t.Errorf("English error = %v", err)
	}
}
