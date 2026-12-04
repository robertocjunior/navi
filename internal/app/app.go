// Package app is the root model: it runs the explorer and applies the
// bubblezone zone.Scan to its view.
package app

import (
	"context"
	"os"
	"path/filepath"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/explorer"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/settings"
	"github.com/robertocjunior/navi/internal/ui"
	"github.com/robertocjunior/navi/internal/updater"
)

// Options configures optional host features (in-app settings, update checks).
type Options struct {
	Version      string
	Codename     string
	ConfigPath   string
	PinsPath     string
	CheckUpdates bool
	UpdateSvc    updater.Service
	CachePath    string
}

type bgUpdateMsg struct {
	rel updater.Release
	err error
}

// Model wraps the explorer and hosts in-app Settings and Updater modals.
type Model struct {
	explorer    explorer.Model
	settings    *settings.Model
	updater     *updater.Model
	opts        Options
	width       int
	height      int
	availUpdate *updater.Release
}

// New creates the root model starting at startDir.
func New(startDir string) Model { return NewWithOptions(startDir, Options{}) }

// NewWithOptions creates the root model with host options.
func NewWithOptions(startDir string, opts Options) Model {
	exp := explorer.New(startDir)
	if opts.PinsPath != "" {
		exp = exp.WithPinsPath(opts.PinsPath)
	}
	return Model{
		explorer: exp,
		opts:     opts,
	}
}

func (m Model) updateSvc() updater.Service {
	if m.opts.UpdateSvc != nil {
		return m.opts.UpdateSvc
	}
	return updater.DefaultService(m.opts.Version)
}

// mouseModeCmd applies the mouse_hover setting live: all-motion tracking only
// when it is on, cell-motion tracking otherwise.
func mouseModeCmd(hover bool) tea.Cmd {
	if hover {
		return tea.EnableMouseAllMotion
	}
	return tea.EnableMouseCellMotion
}

// Init implements tea.Model.
func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.explorer.Init()}
	if m.opts.CheckUpdates && !updater.IsDevBuild(m.opts.Version) {
		svc := m.updateSvc()
		cachePath := m.opts.CachePath
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			rel, err := updater.CheckCached(ctx, svc, cachePath, 24*time.Hour)
			return bgUpdateMsg{rel: rel, err: err}
		})
	}
	return tea.Batch(cmds...)
}

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if sz, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = sz.Width, sz.Height
		m.explorer, _ = m.explorer.Update(sz)
	}

	if bg, ok := msg.(bgUpdateMsg); ok {
		if bg.err == nil && updater.IsNewer(m.opts.Version, bg.rel.TagName) {
			rel := bg.rel
			m.availUpdate = &rel
			m.explorer = m.explorer.SetUpdateAvailable(rel.TagName)
		}
		return m, nil
	}

	if m.settings != nil {
		switch msg.(type) {
		case tea.WindowSizeMsg, tea.KeyMsg, tea.MouseMsg:
			var sm tea.Model
			var cmd tea.Cmd
			sm, cmd = m.settings.Update(msg)
			next := sm.(settings.Model)
			if next.Done() {
				var cmds []tea.Cmd
				mouseChanged := false
				if next.WasSaved() {
					saved := next.Saved()
					mouseChanged = saved.MouseHover != config.Get().MouseHover
					config.Set(saved)
					ui.ApplyAccent(saved.AccentColor)
					var applyCmd tea.Cmd
					m.explorer, applyCmd = m.explorer.ApplyConfig(saved)
					if applyCmd != nil {
						cmds = append(cmds, applyCmd)
					}
				}
				// Always sync i18n from active config on close (handles discard
				// after language preview or partial save + discard).
				code := config.Get().Language
				if code == "auto" {
					code = i18n.Detect(os.Getenv)
				}
				i18n.SetLanguage(code)
				m.settings = nil
				if mouseChanged {
					cmds = append(cmds, mouseModeCmd(config.Get().MouseHover))
				}
				return m, tea.Batch(cmds...)
			}
			m.settings = &next
			return m, cmd
		default:
			var cmd tea.Cmd
			m.explorer, cmd = m.explorer.Update(msg)
			return m, cmd
		}
	}

	if m.updater != nil {
		isUpdaterMsg := updater.Handles(msg)
		if !isUpdaterMsg {
			switch msg.(type) {
			case tea.WindowSizeMsg, tea.KeyMsg, tea.MouseMsg:
				isUpdaterMsg = true
			}
		}
		if isUpdaterMsg {
			var um tea.Model
			var cmd tea.Cmd
			um, cmd = m.updater.Update(msg)
			next := um.(updater.Model)
			if next.Done() {
				if next.Installed() {
					m.availUpdate = nil
					m.explorer = m.explorer.SetUpdateAvailable("")
				}
				m.updater = nil
				return m, nil
			}
			m.updater = &next
			return m, cmd
		}
		var cmd tea.Cmd
		m.explorer, cmd = m.explorer.Update(msg)
		return m, cmd
	}

	switch msg := msg.(type) {
	case explorer.OpenSettingsMsg:
		cfgPath := m.opts.ConfigPath
		if cfgPath == "" {
			cfgPath = config.Path()
		}
		sm := settings.New(cfgPath, config.Get(), nil)
		if m.width > 0 && m.height > 0 {
			var tm tea.Model
			tm, _ = sm.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
			sm = tm.(settings.Model)
		}
		m.settings = &sm
		return m, sm.Init()

	case explorer.OpenUpdaterMsg:
		svc := m.updateSvc()
		var um updater.Model
		if msg.UseCached && m.availUpdate != nil {
			um = updater.NewWithRelease(m.opts.Version, m.opts.Codename, svc, *m.availUpdate)
		} else {
			um = updater.New(m.opts.Version, m.opts.Codename, svc)
		}
		if m.width > 0 && m.height > 0 {
			var tm tea.Model
			tm, _ = um.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
			um = tm.(updater.Model)
		}
		m.updater = &um
		return m, um.Init()
	}

	var cmd tea.Cmd
	m.explorer, cmd = m.explorer.Update(msg)
	return m, cmd
}

// View implements tea.Model.
func (m Model) View() string {
	if m.settings != nil {
		return m.settings.View()
	}
	if m.updater != nil {
		return m.updater.View()
	}
	return zone.Scan(m.explorer.View())
}

// Dir returns the explorer's current folder.
func (m Model) Dir() string { return m.explorer.Dir() }

// Env is what ResolveStart needs from the environment (replaceable in tests).
type Env struct {
	Getwd       func() (string, error)
	UserHomeDir func() (string, error)
	LastDir     func() string // last folder visited ("" = none)
}

// OSEnv is the real environment.
func OSEnv() Env {
	return Env{
		Getwd:       os.Getwd,
		UserHomeDir: os.UserHomeDir,
		LastDir:     func() string { return config.ReadLastDir(config.LastDirPath()) },
	}
}

// ResolveStart picks the start folder: an explicit argument always wins;
// otherwise startDir ("current", "home" or "last") decides. Any choice that
// is not an existing directory falls back to the current folder and then to
// the home folder.
func ResolveStart(arg, startDir string, env Env) string {
	home, _ := env.UserHomeDir()
	cwd, cwdErr := env.Getwd()
	if cwdErr != nil {
		cwd = ""
	}
	var cands []string
	switch {
	case arg != "":
		cands = append(cands, arg)
	case startDir == "home":
		cands = append(cands, home)
	case startDir == "last":
		if env.LastDir != nil {
			cands = append(cands, env.LastDir())
		}
	}
	cands = append(cands, cwd, home)
	for _, c := range cands {
		if c == "" {
			continue
		}
		if abs, err := filepath.Abs(c); err == nil {
			c = abs
		}
		if fi, err := os.Stat(c); err == nil && fi.IsDir() {
			return c
		}
	}
	return home
}
