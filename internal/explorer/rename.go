package explorer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

var (
	inputStyle  = lipgloss.NewStyle().Background(lipgloss.Color("#15202B")).Foreground(lipgloss.Color("#FFFFFF"))
	caretStyle  = lipgloss.NewStyle().Reverse(true)
	btnNeutral  = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(lipgloss.Color("#444455")).Padding(0, 1)
	dialogStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Accent).Padding(0, 2)
)

// textInput is a single-line text field. It may have a selected range
// [selA, selB): typing replaces the selection (like Windows).
type textInput struct {
	r          []rune
	pos        int
	selA, selB int
}

var selStyle = lipgloss.NewStyle().Background(ui.Accent).Foreground(lipgloss.Color("#FFFFFF"))

func (t *textInput) hasSel() bool { return t.selB > t.selA }

// deleteSel deletes the selected range (if any) and puts the cursor in its place.
func (t *textInput) deleteSel() bool {
	if !t.hasSel() {
		return false
	}
	t.r = append(t.r[:t.selA:t.selA], t.r[t.selB:]...)
	t.pos = t.selA
	t.selA, t.selB = 0, 0
	return true
}

func newInput(s string, pos int) textInput {
	r := []rune(s)
	return textInput{r: r, pos: min(max(pos, 0), len(r))}
}

func (t *textInput) String() string { return string(t.r) }

// insert adds typed/pasted text (without control characters or line breaks).
func (t *textInput) insert(s string) {
	var add []rune
	for _, c := range s {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			continue
		}
		add = append(add, c)
	}
	t.deleteSel()
	r := make([]rune, 0, len(t.r)+len(add))
	r = append(r, t.r[:t.pos]...)
	r = append(r, add...)
	r = append(r, t.r[t.pos:]...)
	t.r = r
	t.pos += len(add)
}

func (t *textInput) key(k tea.KeyMsg) {
	if t.hasSel() {
		switch k.Type {
		case tea.KeyBackspace, tea.KeyDelete:
			t.deleteSel()
			return
		case tea.KeyLeft:
			t.pos, t.selA, t.selB = t.selA, 0, 0
			return
		case tea.KeyRight:
			t.pos, t.selA, t.selB = t.selB, 0, 0
			return
		case tea.KeyRunes, tea.KeySpace:
			// insert replaces the selection
		default:
			t.selA, t.selB = 0, 0
		}
	}
	switch k.Type {
	case tea.KeyLeft:
		t.pos = max(t.pos-1, 0)
	case tea.KeyRight:
		t.pos = min(t.pos+1, len(t.r))
	case tea.KeyHome, tea.KeyCtrlA:
		t.pos = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		t.pos = len(t.r)
	case tea.KeyBackspace:
		if t.pos > 0 {
			t.r = append(t.r[:t.pos-1], t.r[t.pos:]...)
			t.pos--
		}
	case tea.KeyDelete:
		if t.pos < len(t.r) {
			t.r = append(t.r[:t.pos], t.r[t.pos+1:]...)
		}
	case tea.KeyCtrlU:
		t.r, t.pos = t.r[t.pos:], 0
	case tea.KeyRunes, tea.KeySpace:
		t.insert(string(k.Runes))
	}
}

// view shows the field in width columns, scrolling to keep the cursor visible.
// Characters that can't go to the terminal show as "?".
func (t *textInput) view(width int) string {
	disp := make([]string, len(t.r)+1)
	for i, c := range t.r {
		s := string(c)
		if ui.Sanitize(s) != s {
			s = "?"
		}
		disp[i] = s
	}
	disp[len(t.r)] = " " // cursor cell at the end
	start := 0
	for {
		w := 0
		for i := start; i <= t.pos; i++ {
			w += lipgloss.Width(disp[i])
		}
		if w <= width || start >= t.pos {
			break
		}
		start++
	}
	var b strings.Builder
	used := 0
	for i := start; i < len(disp); i++ {
		cw := lipgloss.Width(disp[i])
		if used+cw > width {
			break
		}
		switch {
		case i >= t.selA && i < t.selB:
			b.WriteString(selStyle.Render(disp[i]))
		case i == t.pos && !t.hasSel():
			b.WriteString(caretStyle.Render(disp[i]))
		default:
			b.WriteString(inputStyle.Render(disp[i]))
		}
		used += cw
	}
	b.WriteString(inputStyle.Render(strings.Repeat(" ", max(width-used, 0))))
	return b.String()
}

// renameState: the "Rename" dialog.
type renameState struct {
	path  string // original path
	input textInput
	err   string
}

func (m Model) renameOKID() string     { return m.prefix + "ren:ok" }
func (m Model) renameCancelID() string { return m.prefix + "ren:cancel" }

// openRename opens the dialog with the cursor before the extension (like Windows).
func (m Model) openRename(path string) Model {
	name := filepath.Base(path)
	pos := len([]rune(name))
	if ext := filepath.Ext(name); ext != "" && ext != name {
		if fi, err := os.Lstat(path); err == nil && !fi.IsDir() {
			pos -= len([]rune(ext))
		}
	}
	m.rename = &renameState{path: path, input: newInput(name, pos)}
	return m
}

// renameCursor opens the dialog for the item under the cursor (F2).
func (m Model) renameCursor() Model {
	if m.focus != paneList || m.cursor >= len(m.entries) || m.entries[m.cursor].Parent {
		return m
	}
	return m.openRename(filepath.Join(m.dir, m.entries[m.cursor].Name))
}

// validName validates a Linux file name (the error text is shown in the UI).
func validName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New(i18n.T("dialog.name_empty"))
	case name == "." || name == "..":
		return errors.New(i18n.T("dialog.name_reserved"))
	case strings.ContainsAny(name, "/\x00"):
		return errors.New(i18n.T("dialog.name_slash"))
	case len(name) > 255:
		return errors.New(i18n.T("dialog.name_too_long"))
	}
	return nil
}

func (m Model) confirmRename() Model {
	r := *m.rename
	name := r.input.String()
	if err := validName(name); err != nil {
		r.err = err.Error()
		m.rename = &r
		return m
	}
	if name == filepath.Base(r.path) {
		m.rename = nil
		return m
	}
	dst := filepath.Join(filepath.Dir(r.path), name)
	// never overwrite: os.Rename would silently replace an existing file.
	// (A case-only change on the same item is allowed.)
	sameItem := false
	if fi, err := os.Lstat(dst); err == nil {
		if src, serr := os.Lstat(r.path); serr != nil || !os.SameFile(fi, src) {
			r.err = i18n.T("dialog.name_exists")
			m.rename = &r
			return m
		}
		sameItem = true
	}
	rn := fileops.RenameNoReplace // atomic: something that appears at dst is never overwritten
	if sameItem {
		rn = os.Rename
	}
	if err := rn(r.path, dst); err != nil {
		if errors.Is(err, os.ErrExist) {
			r.err = i18n.T("dialog.name_exists")
			m.rename = &r
			return m
		}
		var le *os.LinkError
		if errors.As(err, &le) {
			err = le.Err
		}
		r.err = errText(err)
		m.rename = &r
		return m
	}
	m.rename = nil
	m = m.record(undoEntry{kind: undoRename, verb: i18n.T("core.undo_rename"), what: ui.Sanitize(name),
		pairs: []fileops.Change{{Src: r.path, Dst: dst}}})
	// keep the clipboard pointing to the new name
	if m.clip != nil {
		paths := append([]string(nil), m.clip.paths...)
		for i, p := range paths {
			if p == r.path {
				paths[i] = dst
			} else if strings.HasPrefix(p, r.path+string(filepath.Separator)) {
				paths[i] = dst + strings.TrimPrefix(p, r.path)
			}
		}
		m.clip = &clipboard{mode: m.clip.mode, paths: paths}
	}
	m = m.renamePins(r.path, dst)
	m.tree.Reload()
	focus := name
	if m.searching() { // in the results, the item stays in the list with its new name
		var entries []Entry
		for i := range m.entries {
			if filepath.Join(m.dir, m.entries[i].Name) == r.path {
				if rel, err := filepath.Rel(m.dir, dst); err == nil {
					if entries == nil {
						entries = append([]Entry(nil), m.entries...)
					}
					entries[i].Name = rel
					focus = rel
				}
			}
		}
		if entries != nil {
			m.entries = entries
		}
	}
	m = m.refreshList(focus)
	m.msg, m.msgErr = i18n.T("status.renamed", "name", ui.Sanitize(name)), false
	return m
}

func (m Model) renameKey(k tea.KeyMsg) Model {
	switch k.String() {
	case "esc":
		m.rename = nil
		return m
	case "enter":
		return m.confirmRename()
	}
	r := *m.rename
	r.input.r = append([]rune(nil), r.input.r...)
	if k.Paste {
		r.input.insert(string(k.Runes))
	} else {
		r.input.key(k)
	}
	r.err = ""
	m.rename = &r
	return m
}

func (m Model) renameMouse(e tea.MouseMsg) Model {
	if !isClick(e) {
		return m
	}
	switch {
	case inZone(m.renameOKID(), e):
		return m.confirmRename()
	case inZone(m.renameCancelID(), e):
		m.rename = nil
	}
	return m
}

func (m Model) renameView() string {
	W := m.layoutW()
	fw := min(max(W-12, 10), 60)
	r := m.rename
	rows := []string{
		popupTitle.Render(i18n.T("dialog.rename_title")),
		"",
		infoStyle.Render(ui.Truncate(i18n.T("dialog.current_name", "name", sanitizedBase(r.path)), fw)),
		"",
		r.input.view(fw),
	}
	if r.err != "" {
		rows = append(rows, ui.ErrStyle.Render(ui.Truncate(r.err, fw)))
	} else {
		rows = append(rows, "")
	}
	btns := zone.Mark(m.renameOKID(), ui.Button.Render(i18n.T("dialog.rename_button"))) + "  " +
		zone.Mark(m.renameCancelID(), btnNeutral.Render(i18n.T("dialog.cancel")))
	rows = append(rows, lipgloss.PlaceHorizontal(fw, lipgloss.Right, btns))
	return dialogStyle.Render(strings.Join(rows, "\n"))
}

// overlayCentered draws box centered on the screen.
func (m Model) overlayCentered(base, box string) string {
	W, H := m.layoutW(), m.layoutH()
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	return overlay(base, box, max((W-bw)/2, 0), max((H-bh)/2, 0), H)
}
