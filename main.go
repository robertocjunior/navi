package main

import (
	"fmt"
	"os"
	"path/filepath"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/app"
	"github.com/robertocjunior/navi/internal/cli"
	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/settings"
	"github.com/robertocjunior/navi/internal/ui"
	"github.com/robertocjunior/navi/internal/updater"
	"github.com/robertocjunior/navi/locales"
)

// version and codename are set by the release build (-ldflags).
var (
	version  = "dev"
	codename = ""
)

func main() { os.Exit(run()) }

func run() int {
	// Settings first: they choose the language of every message below.
	cfgPath := config.Path()
	cfg, loadErr := config.Load(cfgPath)
	config.Set(cfg)
	cfg = config.Get()

	var warnings []string
	localesDir := ""
	if d := config.Dir(); d != "" {
		localesDir = filepath.Join(d, "locales")
	}
	if err := i18n.Init(locales.FS, localesDir, cfg.Language); err != nil {
		// a broken user catalog must not hide the built-in languages
		_ = i18n.Init(locales.FS, "", cfg.Language)
		warnings = append(warnings, i18n.T("config.locales_failed", "path", localesDir, "error", err))
	}
	if loadErr != nil {
		warnings = append(warnings, i18n.T("config.load_failed", "path", cfgPath, "error", loadErr))
	}
	// Warnings go to stderr after the full-screen interface exits (the
	// alternate screen would hide them).
	defer func() {
		for _, w := range warnings {
			fmt.Fprintln(os.Stderr, "navi:", ui.Sanitize(w))
		}
	}()

	ui.ApplyAccent(cfg.AccentColor)

	opts, err := cli.Parse(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "navi:", ui.Sanitize(err.Error()))
		fmt.Fprint(os.Stderr, "\n", cli.Usage(cfgPath))
		return 2
	}
	if opts.Help {
		fmt.Print(cli.Usage(cfgPath))
		return 0
	}
	if opts.Version {
		if codename != "" {
			fmt.Printf("navi %s (%s)\n", version, codename)
		} else {
			fmt.Println("navi", version)
		}
		return 0
	}

	zone.NewGlobal()
	defer zone.Close()

	if opts.Config {
		p := tea.NewProgram(settings.New(cfgPath, cfg, loadErr), tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err := p.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "navi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
			return 1
		}
		return 0
	}
	if opts.Update {
		p := tea.NewProgram(updater.New(version, codename, updater.DefaultService(version)), tea.WithAltScreen(), tea.WithMouseCellMotion())
		if _, err := p.Run(); err != nil {
			fmt.Fprintln(os.Stderr, "navi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
			return 1
		}
		return 0
	}

	start := app.ResolveStart(opts.Dir, cfg.StartDir, app.OSEnv())

	mouse := tea.WithMouseCellMotion()
	if cfg.MouseHover {
		mouse = tea.WithMouseAllMotion()
	}
	final, err := tea.NewProgram(app.NewWithOptions(start, app.Options{
		Version:      version,
		Codename:     codename,
		ConfigPath:   cfgPath,
		PinsPath:     config.PinsPath(),
		CheckUpdates: cfg.CheckUpdates && version != "dev",
		CachePath:    config.UpdateCheckPath(),
	}), tea.WithAltScreen(), mouse).Run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "navi:", ui.Sanitize(i18n.T("cli.error", "error", err)))
		return 1
	}
	if config.Get().StartDir == "last" {
		if m, ok := final.(app.Model); ok && m.Dir() != "" {
			if err := config.WriteLastDir(config.LastDirPath(), m.Dir()); err != nil {
				warnings = append(warnings, i18n.T("config.last_dir_failed", "error", err))
			}
		}
	}
	return 0
}
