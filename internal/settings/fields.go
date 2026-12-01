package settings

import (
	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

// Injection point (replaced in tests).
var isWSL = opener.IsWSL

// kind is the control used to edit a field.
type kind int

const (
	kindToggle kind = iota // bool
	kindChoice             // enum, cycled with ←/→
	kindNumber             // int with bounds
	kindText               // free text
	kindColor              // #RRGGBB
)

// option is one value of a choice field.
type option struct {
	value string
	label string
}

// field describes one setting. Exactly one of b, s, n is set, depending on
// kind (s for choice, text and color).
type field struct {
	key     string // JSON name; also the i18n key suffix (settings.<key>)
	section string // i18n key of the section title
	kind    kind
	b       func(*config.Config) *bool
	s       func(*config.Config) *string
	n       func(*config.Config) *int
	opts    func(value string) []option // choice values (value = current one)
	min     int
	max     int
	step    int
	unit    string // suffix shown after numbers ("%", " ms")
}

const (
	secAppearance = "settings.section_appearance"
	secFiles      = "settings.section_files"
	secBehavior   = "settings.section_behavior"
)

// fixedOptions builds a choice list whose labels are settings.<key>_<value>.
func fixedOptions(key string, values ...string) func(string) []option {
	return func(string) []option {
		out := make([]option, len(values))
		for i, v := range values {
			out[i] = option{value: v, label: i18n.T("settings." + key + "_" + v)}
		}
		return out
	}
}

// languageOptions lists "auto" plus every available language by name. A code
// that is not available (e.g. typed by hand in the file) is kept as an option.
func languageOptions(cur string) []option {
	out := []option{{value: "auto", label: i18n.T("settings.language_auto")}}
	found := cur == "auto"
	for _, l := range i18n.Languages() {
		out = append(out, option{value: l.Code, label: l.Name})
		if l.Code == cur {
			found = true
		}
	}
	if !found && cur != "" {
		out = append(out, option{value: cur, label: cur})
	}
	return out
}

// allFields lists every setting of config.Config, in display order.
func allFields() []field {
	fields := []field{
		// Appearance
		{key: "language", section: secAppearance, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.Language }, opts: languageOptions},
		{key: "accent_color", section: secAppearance, kind: kindColor,
			s: func(c *config.Config) *string { return &c.AccentColor }},
		{key: "show_sidebar", section: secAppearance, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.ShowSidebar }},
		{key: "sidebar_width", section: secAppearance, kind: kindNumber,
			n: func(c *config.Config) *int { return &c.SidebarWidth }, min: 15, max: 50, step: 5, unit: "%"},

		// Files and lists
		{key: "show_hidden", section: secFiles, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.ShowHidden }},
		{key: "sort_by", section: secFiles, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.SortBy }, opts: fixedOptions("sort_by", "name", "size", "modified")},
		{key: "sort_desc", section: secFiles, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.SortDesc }},
		{key: "date_format", section: secFiles, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.DateFormat }, opts: fixedOptions("date_format", "locale", "iso")},
		{key: "size_units", section: secFiles, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.SizeUnits }, opts: fixedOptions("size_units", "binary", "decimal")},

		// Behavior
		{key: "start_dir", section: secBehavior, kind: kindChoice,
			s: func(c *config.Config) *string { return &c.StartDir }, opts: fixedOptions("start_dir", "current", "home", "last")},
		{key: "confirm_trash", section: secBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.ConfirmTrash }},
		{key: "type_ahead", section: secBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.TypeAhead }},
		{key: "open_with_windows", section: secBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.OpenWithWindows }},
	}
	if isWSL() {
		fields = append(fields, field{
			key: "copy_path_format", section: secBehavior, kind: kindChoice,
			s:    func(c *config.Config) *string { return &c.CopyPathFormat },
			opts: fixedOptions("copy_path_format", "linux", "windows"),
		})
	}
	return append(fields,
		field{key: "editor", section: secBehavior, kind: kindText,
			s: func(c *config.Config) *string { return &c.Editor }},
		field{key: "double_click_ms", section: secBehavior, kind: kindNumber,
			n: func(c *config.Config) *int { return &c.DoubleClickMs }, min: 200, max: 1000, step: 50, unit: " ms"},
		field{key: "search_max_results", section: secBehavior, kind: kindNumber,
			n: func(c *config.Config) *int { return &c.SearchMaxResults }, min: 100, max: 50000, step: 500},
		field{key: "mouse_hover", section: secBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.MouseHover }},
		field{key: "check_updates", section: secBehavior, kind: kindToggle,
			b: func(c *config.Config) *bool { return &c.CheckUpdates }},
	)
}
