package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/explorer"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
	"github.com/robertocjunior/navi/internal/updater"
	"github.com/robertocjunior/navi/locales"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// Dir follows navigation.
func TestDirFollowsNavigation(t *testing.T) {
	d := t.TempDir()
	sub := filepath.Join(d, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(sub)
	if m.(Model).Dir() != sub {
		t.Fatalf("initial Dir = %q", m.(Model).Dir())
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if got := m.(Model).Dir(); got != d {
		t.Errorf("Dir after going up = %q, want %q", got, d)
	}
	// in the list, letters jump to items (type-ahead); quitting is Ctrl+Q
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlQ})
	if cmd == nil {
		t.Fatal("Ctrl+Q did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+Q did not produce a QuitMsg")
	}
}

func TestResolveStart(t *testing.T) {
	cwd, home, last := t.TempDir(), t.TempDir(), t.TempDir()
	arg := t.TempDir()
	env := Env{
		Getwd:       func() (string, error) { return cwd, nil },
		UserHomeDir: func() (string, error) { return home, nil },
		LastDir:     func() string { return last },
	}
	cases := []struct {
		arg, mode, want string
	}{
		{"", "current", cwd},
		{"", "home", home},
		{"", "last", last},
		{arg, "home", arg}, // an explicit folder always wins
		{arg, "last", arg},
		{filepath.Join(arg, "missing"), "home", cwd}, // invalid argument → current folder
	}
	for _, c := range cases {
		if got := ResolveStart(c.arg, c.mode, env); got != c.want {
			t.Errorf("ResolveStart(%q, %q) = %q, want %q", c.arg, c.mode, got, c.want)
		}
	}
	// no last folder recorded → current folder
	env.LastDir = func() string { return "" }
	if got := ResolveStart("", "last", env); got != cwd {
		t.Errorf("last without state = %q, want %q", got, cwd)
	}
	// current folder unavailable → home
	env.Getwd = func() (string, error) { return "", errors.New("gone") }
	if got := ResolveStart("", "current", env); got != home {
		t.Errorf("without cwd = %q, want %q", got, home)
	}
}

type fakeAppUpdater struct {
	rel   updater.Release
	err   error
	calls int
}

func (f *fakeAppUpdater) CheckLatest(context.Context) (updater.Release, error) {
	f.calls++
	return f.rel, f.err
}

func (f *fakeAppUpdater) DownloadAndInstall(context.Context, updater.Release, func(updater.Stage)) (string, error) {
	return "/tmp/navi", nil
}

func TestInAppSettingsAndUpdateBadge(t *testing.T) {
	_ = i18n.Init(locales.FS, "", "en")
	origCfg := config.Get()
	t.Cleanup(func() {
		config.Set(origCfg)
		_ = i18n.Init(locales.FS, "", "en")
		ui.ApplyAccent(origCfg.AccentColor)
	})

	d := t.TempDir()
	cfgPath := filepath.Join(t.TempDir(), "config.json")
	cachePath := filepath.Join(t.TempDir(), "update_check.json")
	svc := &fakeAppUpdater{rel: updater.Release{TagName: "v0.5.0", Name: "navi v0.5.0 (Link)", Codename: "Link"}}

	var m tea.Model = NewWithOptions(d, Options{
		Version:      "v0.4.0",
		Codename:     "Link",
		ConfigPath:   cfgPath,
		CheckUpdates: true,
		UpdateSvc:    svc,
		CachePath:    cachePath,
	})
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})

	// Background check populates update badge without blocking
	if initCmd := m.Init(); initCmd != nil {
		switch msg := initCmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				if c != nil {
					if sub := c(); sub != nil {
						m, _ = m.Update(sub)
					}
				}
			}
		default:
			if msg != nil {
				m, _ = m.Update(msg)
			}
		}
	}
	if !strings.Contains(ansi.Strip(m.View()), "v0.5.0") {
		t.Fatalf("expected update badge v0.5.0 in view:\n%s", ansi.Strip(m.View()))
	}

	// Open settings in-app, save changes, and verify live reload without quitting
	m, _ = m.Update(explorer.OpenSettingsMsg{})
	if m.(Model).settings == nil {
		t.Fatal("settings modal did not open")
	}
	// Change language to pt-BR (auto -> en -> pt-BR) and save with Ctrl+S then Esc
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlS})
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil {
		t.Fatalf("closing in-app settings should not emit tea.Quit, got %v", cmd())
	}
	if m.(Model).settings != nil {
		t.Fatal("settings modal should be closed")
	}
	if i18n.Language() != "pt-BR" {
		t.Errorf("expected live language switch to pt-BR, got %q", i18n.Language())
	}

	// Open updater in-app via cached badge and close with Esc
	m, _ = m.Update(explorer.OpenUpdaterMsg{UseCached: true})
	if m.(Model).updater == nil {
		t.Fatal("updater modal did not open")
	}
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.(Model).updater != nil {
		t.Fatal("closing in-app updater should return to explorer without quitting")
	}
}

func TestMouseModeCmdAppliesHoverLive(t *testing.T) {
	if got := mouseModeCmd(true)(); fmt.Sprintf("%T", got) != fmt.Sprintf("%T", tea.EnableMouseAllMotion()) {
		t.Errorf("hover on: %T", got)
	}
	if got := mouseModeCmd(false)(); fmt.Sprintf("%T", got) != fmt.Sprintf("%T", tea.EnableMouseCellMotion()) {
		t.Errorf("hover off: %T", got)
	}
}

func TestDevBuildNeverChecksForUpdates(t *testing.T) {
	_ = i18n.Init(locales.FS, "", "en")
	for _, v := range []string{"dev", "", "not-a-version"} {
		svc := &fakeAppUpdater{rel: updater.Release{TagName: "v9.9.9"}}
		m := NewWithOptions(t.TempDir(), Options{Version: v, CheckUpdates: true, UpdateSvc: svc})
		if cmd := m.Init(); cmd != nil {
			if batch, ok := cmd().(tea.BatchMsg); ok {
				for _, c := range batch {
					if c != nil {
						_ = c()
					}
				}
			}
		}
		if svc.calls != 0 {
			t.Errorf("version %q: background check ran", v)
		}
	}
}
