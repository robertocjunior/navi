// Package cli parses navi's command line.
package cli

import (
	"errors"
	"strings"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// Options are the command-line options.
type Options struct {
	Dir     string // start folder ("" = default from the settings)
	Help    bool
	Version bool
	Config  bool // open the settings panel instead of the explorer
	Update  bool // check for and install updates interactively
}

// Usage returns the --help text; configPath is the settings file location.
func Usage(configPath string) string {
	if configPath == "" {
		configPath = i18n.T("cli.no_config_path")
	} else {
		configPath = ui.Sanitize(configPath)
	}
	return i18n.T("cli.usage", "path", configPath) + "\n"
}

// ErrUsage marks invalid arguments (the error message explains why).
var ErrUsage = errors.New("invalid usage")

// usageError carries a translated message and matches ErrUsage.
type usageError struct{ msg string }

func (e usageError) Error() string        { return e.msg }
func (e usageError) Is(target error) bool { return target == ErrUsage }

// Parse interprets the arguments (without the program name).
func Parse(args []string) (Options, error) {
	var o Options
	var pos []string
	for i, a := range args {
		switch {
		case a == "--":
			pos = append(pos, args[i+1:]...)
		case a == "-h" || a == "--help":
			o.Help = true
			continue
		case a == "-v" || a == "--version":
			o.Version = true
			continue
		case a == "--config":
			o.Config = true
			continue
		case a == "--update":
			o.Update = true
			continue
		case strings.HasPrefix(a, "-") && a != "-":
			return o, usageError{i18n.T("cli.unknown_option", "option", a)}
		default:
			pos = append(pos, a)
			continue
		}
		break
	}
	if len(pos) > 1 {
		return o, usageError{i18n.T("cli.too_many_folders")}
	}
	if len(pos) == 1 {
		o.Dir = pos[0]
	}
	return o, nil
}
