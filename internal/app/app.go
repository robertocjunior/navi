// Package app is the root model: it runs the explorer and applies the
// bubblezone zone.Scan to its view.
package app

import (
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/explorer"
)

// Model wraps the explorer.
type Model struct {
	explorer explorer.Model
}

// New creates the root model starting at startDir.
func New(startDir string) Model { return Model{explorer: explorer.New(startDir)} }

// Init implements tea.Model.
func (m Model) Init() tea.Cmd { return m.explorer.Init() }

// Update implements tea.Model.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.explorer, cmd = m.explorer.Update(msg)
	return m, cmd
}

// View implements tea.Model.
func (m Model) View() string { return zone.Scan(m.explorer.View()) }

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
