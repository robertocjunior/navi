package settings

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// newPanel creates a panel saving to a temporary config dir and restores the
// language afterwards (the panel previews language changes globally).
func newPanel(t *testing.T, w, h int) Model {
	t.Helper()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Cleanup(func() { i18n.SetLanguage("en") })
	m := New(config.Path(), config.Defaults(), nil)
	return update(m, tea.WindowSizeMsg{Width: w, Height: h})
}

func update(m Model, msg tea.Msg) Model {
	nm, _ := m.Update(msg)
	return nm.(Model)
}

func press(m Model, k string) Model {
	var msg tea.KeyMsg
	switch k {
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "space":
		msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
	case "esc":
		msg = tea.KeyMsg{Type: tea.KeyEsc}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	case "ctrl+s":
		msg = tea.KeyMsg{Type: tea.KeyCtrlS}
	case "ctrl+u":
		msg = tea.KeyMsg{Type: tea.KeyCtrlU}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	return update(m, msg)
}

// pressCmd is press that also returns the command.
func pressCmd(m Model, msg tea.KeyMsg) (Model, tea.Cmd) {
	nm, cmd := m.Update(msg)
	return nm.(Model), cmd
}

func focusOn(t *testing.T, m Model, key string) Model {
	t.Helper()
	i := m.fieldIndex(key)
	if i < 0 {
		t.Fatalf("no field %q", key)
	}
	m.setFocus(i)
	return m
}

// view renders like the program does and waits for the zones to register.
func view(m Model) string {
	v := m.View()
	time.Sleep(40 * time.Millisecond)
	return v
}

func clickAt(t *testing.T, m Model, id string) (Model, tea.Cmd) {
	t.Helper()
	view(m)
	z := zone.Get(id)
	if z.IsZero() {
		t.Fatalf("zone %q not registered", id)
	}
	nm, cmd := m.Update(tea.MouseMsg{X: z.StartX, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	return nm.(Model), cmd
}

func isQuit(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestEveryConfigFieldHasAControl(t *testing.T) {
	orig := isWSL
	t.Cleanup(func() { isWSL = orig })

	for _, tc := range []struct {
		wsl  bool
		want int
	}{
		{false, 18},
		{true, 19},
	} {
		isWSL = func() bool { return tc.wsl }
		m := New("", config.Defaults(), nil)
		if len(m.fields) != tc.want {
			t.Fatalf("wsl=%v: %d fields, want %d", tc.wsl, len(m.fields), tc.want)
		}
		hasCopyFmt := false
		for _, f := range m.fields {
			if f.key == "copy_path_format" {
				hasCopyFmt = true
			}
			for _, k := range []string{"settings." + f.key, "settings." + f.key + "_desc"} {
				if i18n.T(k) == k {
					t.Errorf("missing translation %q", k)
				}
			}
			if f.kind == kindChoice {
				for _, o := range f.opts(*f.s(&m.cfg)) {
					if strings.HasPrefix(o.label, "settings.") {
						t.Errorf("missing translation for option %q of %s", o.value, f.key)
					}
				}
			}
		}
		if hasCopyFmt != tc.wsl {
			t.Errorf("wsl=%v: copy_path_format present = %v", tc.wsl, hasCopyFmt)
		}
	}
}

func TestKeyboardEditsEveryKind(t *testing.T) {
	m := newPanel(t, 80, 24)

	m = focusOn(t, m, "show_hidden")
	m = press(m, "space")
	if !m.cfg.ShowHidden || !m.Dirty() {
		t.Error("space should toggle a bool")
	}

	m = focusOn(t, m, "sort_by")
	m = press(m, "right")
	if m.cfg.SortBy != "size" {
		t.Errorf("right: sort_by = %q", m.cfg.SortBy)
	}
	m = press(m, "left")
	m = press(m, "left")
	if m.cfg.SortBy != "modified" {
		t.Errorf("left wraps around: sort_by = %q", m.cfg.SortBy)
	}

	m = focusOn(t, m, "sidebar_width")
	m = press(m, "right")
	if m.cfg.SidebarWidth != 35 {
		t.Errorf("step: %d", m.cfg.SidebarWidth)
	}
	for i := 0; i < 10; i++ {
		m = press(m, "right")
	}
	if m.cfg.SidebarWidth != 50 {
		t.Errorf("upper bound: %d", m.cfg.SidebarWidth)
	}
	m = press(m, "ctrl+u")
	m = press(m, "9")
	if m.cfg.SidebarWidth != 50 || m.bufValid(m.fields[m.focus]) {
		t.Error("out-of-range typed value must not be applied")
	}
	if !strings.Contains(view(m), "Enter a value from 15 to 50") {
		t.Error("out-of-range value should show the allowed range")
	}
	m = press(m, "backspace")
	m = press(m, "2")
	m = press(m, "0")
	if m.cfg.SidebarWidth != 20 {
		t.Errorf("typed value: %d", m.cfg.SidebarWidth)
	}
	m = press(m, "ctrl+u")
	m = press(m, "7")
	m = press(m, "down") // leaving reverts the invalid buffer
	if m.bufs["sidebar_width"] != "20" {
		t.Errorf("buffer after blur = %q", m.bufs["sidebar_width"])
	}

	m = focusOn(t, m, "editor")
	for _, r := range "micro" {
		m = press(m, string(r))
	}
	m = press(m, "space")
	m = press(m, "-x")
	if m.cfg.Editor != "micro -x" {
		t.Errorf("editor = %q", m.cfg.Editor)
	}
	m = press(m, "ctrl+u")
	if m.cfg.Editor != "" {
		t.Errorf("ctrl+u should clear: %q", m.cfg.Editor)
	}
}

func TestAccentColorValidation(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "accent_color")
	m = press(m, "ctrl+u")
	m = press(m, "#12ab")
	if m.cfg.AccentColor != config.Defaults().AccentColor {
		t.Error("partial color must not be applied")
	}
	if !strings.Contains(view(m), "#RRGGBB") {
		t.Error("invalid color should show the expected format")
	}
	// saving with an invalid color is refused
	m = press(m, "ctrl+s")
	if _, err := os.Stat(m.path); err == nil {
		t.Error("an invalid color must not be saved")
	}
	m = press(m, "ef")
	if m.cfg.AccentColor != "#12ABEF" {
		t.Errorf("color = %q", m.cfg.AccentColor)
	}
	if !strings.Contains(view(m), "███") {
		t.Error("valid color should show a swatch")
	}
}

func TestSaveWritesTheFile(t *testing.T) {
	m := newPanel(t, 80, 24)
	want := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "navi", "config.json")
	if m.path != want {
		t.Fatalf("path = %q, want %q", m.path, want)
	}
	m = focusOn(t, m, "show_hidden")
	m = press(m, "space")
	m = focusOn(t, m, "start_dir")
	m = press(m, "right")
	m = press(m, "ctrl+s")
	if m.Dirty() || m.msgErr {
		t.Fatalf("save failed: %q", m.msg)
	}
	fi, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode %v", fi.Mode().Perm())
	}
	got, err := config.Load(want)
	if err != nil {
		t.Fatal(err)
	}
	if !got.ShowHidden || got.StartDir != "home" {
		t.Errorf("saved %+v", got)
	}
	if !strings.Contains(view(m), "Settings saved") {
		t.Error("save should be confirmed in the status line")
	}
	// clean panel: Esc quits immediately
	if _, cmd := pressCmd(m, tea.KeyMsg{Type: tea.KeyEsc}); !isQuit(cmd) {
		t.Error("Esc without changes should quit")
	}
}

func TestEscAsksBeforeDiscarding(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "type_ahead")
	m = press(m, "space")
	m, cmd := pressCmd(m, tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.dialog != dialogDiscard {
		t.Fatal("Esc with changes should ask first")
	}
	if m.dialogYes {
		t.Error(`"No" must be focused by default`)
	}
	v := view(m)
	if !strings.Contains(v, "Discard changes?") || !strings.Contains(v, "Yes") || !strings.Contains(v, "No") {
		t.Errorf("dialog not shown:\n%s", v)
	}
	// Enter answers the focused button ("No"): stays open
	m, cmd = pressCmd(m, tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil || m.dialog != dialogNone || !m.Dirty() {
		t.Fatal(`"No" should keep the panel and the changes`)
	}
	m = press(m, "esc")
	if _, cmd = pressCmd(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")}); !isQuit(cmd) {
		t.Error(`"y" should discard and quit`)
	}
}

func TestResetToDefaultsAsksConfirmation(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "show_sidebar")
	m = press(m, "space")
	m.setFocus(len(m.fields) + btnReset)
	m = press(m, "enter")
	if m.dialog != dialogReset {
		t.Fatal("reset should ask for confirmation")
	}
	m = press(m, "n")
	if m.cfg.ShowSidebar {
		t.Fatal(`"No" must keep the values`)
	}
	m = press(m, "enter")
	m = press(m, "left") // focus "Yes"
	m = press(m, "enter")
	if m.cfg != config.Defaults() {
		t.Errorf("after reset: %+v", m.cfg)
	}
	if m.Dirty() {
		t.Error("the panel started from the defaults, so nothing should be pending")
	}
}

func TestLanguagePreview(t *testing.T) {
	m := newPanel(t, 80, 24)
	m = focusOn(t, m, "language")
	// auto → en → pt-BR
	for m.cfg.Language != "pt-BR" {
		m = press(m, "right")
		if m.cfg.Language == "auto" {
			t.Fatal("pt-BR is not among the languages")
		}
	}
	if i18n.Language() != "pt-BR" {
		t.Fatalf("language in use = %q", i18n.Language())
	}
	title := i18n.T("settings.title")
	i18n.SetLanguage("en")
	if title == i18n.T("settings.title") {
		t.Fatal("pt-BR title should differ from the English one")
	}
	i18n.SetLanguage("pt-BR")
	if v := view(m); !strings.Contains(v, title) {
		t.Errorf("panel not shown in Portuguese:\n%s", v)
	}
}

func TestMouse(t *testing.T) {
	m := newPanel(t, 80, 24)
	sh := m.fieldIndex("show_sidebar")
	m, _ = clickAt(t, m, m.ctlID(sh))
	if m.focus != sh || m.cfg.ShowSidebar {
		t.Error("clicking a toggle should focus and flip it")
	}
	lang := m.fieldIndex("language")
	m, _ = clickAt(t, m, m.nextID(lang))
	if m.cfg.Language == "auto" {
		t.Error("clicking › should change the choice")
	}
	m, _ = clickAt(t, m, m.prevID(lang))
	if m.cfg.Language != "auto" {
		t.Errorf("clicking ‹ should go back: %q", m.cfg.Language)
	}
	w := m.fieldIndex("sidebar_width")
	m, _ = clickAt(t, m, m.prevID(w))
	if m.cfg.SidebarWidth != 25 {
		t.Errorf("clicking ‹ on a number: %d", m.cfg.SidebarWidth)
	}

	// the wheel scrolls; a field further down becomes clickable
	for i := 0; i < 10; i++ {
		m = update(m, tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	}
	if m.scroll == 0 {
		t.Fatal("the wheel did not scroll")
	}
	hover := m.fieldIndex("mouse_hover")
	m, _ = clickAt(t, m, m.ctlID(hover))
	if m.cfg.MouseHover {
		t.Error("clicking the last toggle after scrolling should flip it")
	}

	m, _ = clickAt(t, m, m.buttonID(btnSave))
	if m.Dirty() {
		t.Fatalf("Save button did not save: %q", m.msg)
	}
	if _, err := os.Stat(m.path); err != nil {
		t.Fatal(err)
	}

	m = focusOn(t, m, "confirm_trash")
	m = press(m, "space")
	m, _ = clickAt(t, m, m.buttonID(btnCancel))
	if m.dialog != dialogDiscard {
		t.Fatal("Cancel with changes should ask")
	}
	_, cmd := clickAt(t, m, m.dialogYesID())
	if !isQuit(cmd) {
		t.Error(`clicking "Yes" should quit`)
	}
}

func TestKeyboardReachesEverythingAndScrolls(t *testing.T) {
	m := newPanel(t, 80, 24)
	seen := map[int]bool{}
	for i := 0; i < m.total(); i++ {
		seen[m.focus] = true
		if m.focus < len(m.fields) {
			first, last := m.visibleFields()
			if m.focus < first || m.focus > last {
				t.Errorf("focused field %d not visible (%d–%d)", m.focus, first, last)
			}
		}
		m = press(m, "tab")
	}
	if len(seen) != m.total() || m.focus != 0 {
		t.Errorf("tab cycle: %d of %d, focus %d", len(seen), m.total(), m.focus)
	}
	m = press(m, "up") // wraps to the last button
	if m.focus != len(m.fields)+btnCancel {
		t.Errorf("up from the first field: focus %d", m.focus)
	}
	m = press(m, "left")
	if m.focus != len(m.fields)+btnReset {
		t.Errorf("left between buttons: focus %d", m.focus)
	}
}

// checkSize asserts the view has exactly h lines of at most w columns.
func checkSize(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) != h {
		t.Errorf("%dx%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%dx%d: line %d has %d columns: %q", w, h, i, lw, ansi.Strip(l))
		}
	}
}

func TestFitsSmallTerminals(t *testing.T) {
	for _, sz := range [][2]int{{80, 24}, {40, 12}, {30, 8}, {120, 40}} {
		for _, lang := range []string{"en", "pt-BR"} {
			m := newPanel(t, sz[0], sz[1])
			i18n.SetLanguage(lang)
			for i := 0; i < m.total(); i++ {
				checkSize(t, m.View(), sz[0], sz[1])
				m = press(m, "tab")
			}
			m = focusOn(t, m, "accent_color")
			m = press(m, "ctrl+u")
			m = press(m, "x") // invalid → error line
			checkSize(t, m.View(), sz[0], sz[1])
			m.dialog = dialogReset
			checkSize(t, m.View(), sz[0], sz[1])
			m.dialog = dialogDiscard
			checkSize(t, m.View(), sz[0], sz[1])
		}
	}
	i18n.SetLanguage("en")
	m := newPanel(t, 80, 24)
	if v := view(m); !strings.Contains(v, m.path) || !strings.Contains(v, "Appearance") {
		t.Errorf("80x24 should show the file path and the first section:\n%s", v)
	}
}

func TestLoadErrorIsShown(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	m := New(config.Path(), config.Defaults(), os.ErrInvalid)
	m = update(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(view(m), "could not be read") {
		t.Error("a load error should be shown")
	}
}
