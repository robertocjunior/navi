package app

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/explorer"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/updater"
	"github.com/robertocjunior/navi/locales"
)

// Saving the in-app settings with mouse_hover flipped switches the mouse mode
// live; saving without touching it does not emit a mouse command.
func TestQAV05SaveTogglesMouseHoverLive(t *testing.T) {
	_ = i18n.Init(locales.FS, "", "en")
	orig := config.Get()
	t.Cleanup(func() { config.Set(orig); _ = i18n.Init(locales.FS, "", "en") })
	cell := fmt.Sprintf("%T", tea.EnableMouseCellMotion())
	all := fmt.Sprintf("%T", tea.EnableMouseAllMotion())

	for _, start := range []bool{true, false} {
		want := cell
		if !start {
			want = all
		}
		found := false
		for tab := 0; tab < 4 && !found; tab++ {
			for k := 0; k < 12 && !found; k++ {
				c := config.Defaults()
				c.MouseHover = start
				config.Set(c)
				var m tea.Model = NewWithOptions(t.TempDir(), Options{ConfigPath: filepath.Join(t.TempDir(), "c.json"), Version: "dev"})
				m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
				m, _ = m.Update(explorer.OpenSettingsMsg{})
				for tIdx := 0; tIdx < tab; tIdx++ {
					m, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
				}
				for i := 0; i < k; i++ {
					m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
				}
				m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
				m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
				m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
				if cmd != nil {
					if msg := cmd(); msg != nil && fmt.Sprintf("%T", msg) == want {
						found = config.Get().MouseHover == !start
					}
				}
			}
		}
		if !found {
			t.Errorf("mouse_hover %v->%v: no live mouse-mode command (want %s)", start, !start, want)
		}
	}
	// untouched save: no mouse command
	config.Set(config.Defaults())
	var m tea.Model = NewWithOptions(t.TempDir(), Options{ConfigPath: filepath.Join(t.TempDir(), "c.json"), Version: "dev"})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = m.Update(explorer.OpenSettingsMsg{})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc}); cmd != nil {
		if msg := cmd(); msg != nil && (fmt.Sprintf("%T", msg) == cell || fmt.Sprintf("%T", msg) == all) {
			t.Error("mouse command emitted although mouse_hover did not change")
		}
	}
}

// Development build: the in-app updater says updates are disabled and never
// calls the service (no network access at all).
func TestQAV05DevBuildUpdaterPopup(t *testing.T) {
	_ = i18n.Init(locales.FS, "", "en")
	for _, v := range []string{"dev", ""} {
		svc := &fakeAppUpdater{rel: updater.Release{TagName: "v9.9.9"}}
		var m tea.Model = NewWithOptions(t.TempDir(), Options{Version: v, CheckUpdates: true, UpdateSvc: svc})
		m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
		m, cmd := m.Update(explorer.OpenUpdaterMsg{})
		for i := 0; cmd != nil && i < 5; i++ {
			msg := cmd()
			if b, ok := msg.(tea.BatchMsg); ok {
				for _, c := range b {
					if c != nil {
						if s := c(); s != nil {
							m, _ = m.Update(s)
						}
					}
				}
				break
			}
			m, cmd = m.Update(msg)
		}
		scr := ansi.Strip(m.View())
		if !strings.Contains(scr, "development build") || strings.Contains(scr, "Do you want") {
			t.Errorf("version %q: wrong popup:\n%s", v, scr)
		}
		if svc.calls != 0 {
			t.Errorf("version %q: service called %d times", v, svc.calls)
		}
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
		if m.(Model).updater != nil {
			t.Errorf("version %q: Esc did not close the popup", v)
		}
	}
}
