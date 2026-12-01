package explorer

// Paste conflict: "The destination already has N items with the same name", as
// in Windows, with Replace / Skip / Keep both / Cancel.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// pasteConflicts lists the names of paths that already exist in dest. Pasting
// into the source folder itself does not count (it becomes "name - Copy", as
// in Windows).
func pasteConflicts(mode fileops.Mode, paths []string, dest string) []string {
	var out []string
	seen := map[string]bool{}
	for _, p := range paths {
		p = filepath.Clean(p)
		if filepath.Dir(p) == filepath.Clean(dest) {
			continue
		}
		name := filepath.Base(p)
		if seen[name] {
			continue
		}
		if _, err := os.Lstat(filepath.Join(dest, name)); err == nil {
			out = append(out, name)
			seen[name] = true
		}
	}
	return out
}

// dialog options, in display order
const (
	cfReplace = iota
	cfSkip
	cfKeep
	cfCancel
	cfCount
)

// cfKeys: catalog keys of each option's label and keyboard accelerator (the
// accelerator letter depends on the language: "r"eplace / "s"ubstituir…).
var cfKeys = [cfCount][2]string{
	{"ops.conflict.replace", "ops.conflict.key_replace"},
	{"ops.conflict.skip", "ops.conflict.key_skip"},
	{"ops.conflict.keep", "ops.conflict.key_keep"},
	{"ops.conflict.cancel", "ops.conflict.key_cancel"},
}

func cfLabel(i int) string { return i18n.T(cfKeys[i][0]) }

// cfAccel returns the option whose accelerator letter is k (-1 if none).
func cfAccel(k string) int {
	for i := 0; i < cfCount; i++ {
		if a := i18n.T(cfKeys[i][1]); len([]rune(a)) == 1 && strings.EqualFold(a, k) {
			return i
		}
	}
	return -1
}

// conflictModal is the conflict dialog (Model.modal).
type conflictModal struct {
	mode  fileops.Mode
	paths []string
	dest  string
	names []string
	hot   int // focused option (default: Keep both, the safest)
}

func newConflictModal(mode fileops.Mode, paths []string, dest string, names []string) conflictModal {
	return conflictModal{mode: mode, paths: paths, dest: dest, names: names, hot: cfKeep}
}

func (m Model) cfOptID(i int) string { return m.prefix + "cfl:" + strconv.Itoa(i) }

func (c conflictModal) choose(m Model, opt int) (Model, tea.Cmd) {
	m.modal = nil
	switch opt {
	case cfReplace:
		return m.startPaste(c.mode, c.paths, c.dest, fileops.Replace)
	case cfSkip:
		return m.startPaste(c.mode, c.paths, c.dest, fileops.Skip)
	case cfKeep:
		return m.startPaste(c.mode, c.paths, c.dest, fileops.KeepBoth)
	}
	m.msg, m.msgErr = i18n.T("ops.conflict.cancelled"), false
	return m, nil
}

func (c conflictModal) modalKey(m Model, k tea.KeyMsg) (Model, tea.Cmd) {
	if k.Paste {
		return m, nil
	}
	if i := cfAccel(k.String()); i >= 0 {
		return c.choose(m, i)
	}
	switch k.String() {
	case "esc", "q":
		return c.choose(m, cfCancel)
	case "enter", " ":
		return c.choose(m, c.hot)
	case "up", "k", "shift+tab", "left":
		c.hot = (c.hot + cfCount - 1) % cfCount
	case "down", "j", "tab", "right":
		c.hot = (c.hot + 1) % cfCount
	}
	m.modal = c
	return m, nil
}

func (c conflictModal) modalMouse(m Model, e tea.MouseMsg) (Model, tea.Cmd) {
	for i := 0; i < cfCount; i++ {
		if !inZone(m.cfOptID(i), e) {
			continue
		}
		if isClick(e) {
			return c.choose(m, i)
		}
		if e.Action == tea.MouseActionMotion {
			c.hot = i
			m.modal = c
		}
		return m, nil
	}
	return m, nil
}

func (c conflictModal) modalView(m Model) string {
	W := m.layoutW()
	w := max(min(max(W-12, 16), 56, W-6), 1) // border + padding = 6
	n := len(c.names)
	head := i18n.N("ops.conflict.head", n)
	progress := "ops.conflict.copying"
	if c.mode == fileops.Move {
		progress = "ops.conflict.moving"
	}
	rows := []string{
		lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render(ui.Truncate(i18n.T("ops.conflict.title"), w)),
		"",
		lipgloss.NewStyle().Width(w).Render(head),
		infoStyle.Render(ui.Truncate(i18n.N(progress, len(c.paths), "dest", sanitizedBase(c.dest)), w)),
		"",
	}
	maxList := 4
	if m.layoutH() < 20 {
		maxList = 1
	}
	for i, name := range c.names {
		if i == maxList && n > maxList+1 {
			rows = append(rows, infoStyle.Render(ui.Truncate(i18n.T("ops.conflict.more", "count", n-maxList), w)))
			break
		}
		rows = append(rows, ui.Truncate("  "+ui.Sanitize(name), w))
	}
	rows = append(rows, "")
	for i := 0; i < cfCount; i++ {
		st := btnNeutral
		mark := "  "
		if i == c.hot {
			st, mark = ui.Button, "▸ "
		}
		label := ui.Truncate(mark+cfLabel(i), max(w-2, 1))
		rows = append(rows, zone.Mark(m.cfOptID(i), st.Render(padRight(label, max(w-2, 1)))))
	}
	if m.layoutH() >= 22 {
		rows = append(rows, "", infoStyle.Render(lipgloss.NewStyle().Width(w).Render(
			i18n.T("ops.conflict.note"))))
	}
	return warnStyle.Render(strings.Join(rows, "\n"))
}
