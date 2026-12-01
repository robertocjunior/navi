package explorer

// Permission editing in the Properties window (arch group): a
// Read/Write/Execute × Owner/Group/Others grid, with OK / Cancel / Apply buttons.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"
	"syscall"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// Injection points (tests): chmod and reading the actual mode.
var (
	permChmod = chmodNoFollow // never follows links (chmod on a link changes the target)
	permLstat = os.Lstat
)

// grid focus: 0..8 = boxes (row*3+column); then the buttons.
const (
	permOK = 9 + iota
	permCancel
	permApply
	permFocusN
)

// permEdit: state of the permission grid.
type permEdit struct {
	path  string
	orig  os.FileMode // actual current mode of the file (includes setuid etc.)
	cur   os.FileMode // pending rwx (the 9 bits only)
	focus int
	err   string      // error of the last chmod (translated)
	note  string      // warning (e.g. the file system ignored the change)
	id    os.FileInfo // item identity when the window opened (TOCTOU)
}

func newPermEdit(path string, mode os.FileMode) *permEdit {
	pe := &permEdit{path: path, orig: mode, cur: mode.Perm()}
	if fi, err := permLstat(path); err == nil {
		pe.id = fi
	}
	return pe
}

// permChangedText: the item was swapped (e.g. for a link) since the window opened.
func permChangedText() string { return i18n.T("arch.perm_changed") }

// permWho / permWhat: i18n keys of the grid rows and columns.
var (
	permWho  = [3]string{"arch.perm_owner", "arch.perm_group", "arch.perm_others"}
	permWhat = [3]string{"arch.perm_read", "arch.perm_write", "arch.perm_execute"}
)

// permBit: bit of box i (row = who, column = read/write/execute).
func permBit(i int) os.FileMode { return 1 << (8 - uint(i)) }

func (pe *permEdit) dirty() bool { return pe.cur != pe.orig.Perm() }

// octal: "644" (or "4755" with the special bits preserved).
func (pe *permEdit) octal() string {
	special := 0
	if pe.orig&fs.ModeSetuid != 0 {
		special |= 4
	}
	if pe.orig&fs.ModeSetgid != 0 {
		special |= 2
	}
	if pe.orig&fs.ModeSticky != 0 {
		special |= 1
	}
	if special != 0 {
		return fmt.Sprintf("%d%03o", special, uint32(pe.cur))
	}
	return fmt.Sprintf("%03o", uint32(pe.cur))
}

func (m Model) permBoxID(i int) string { return m.prefix + "props:pb:" + strconv.Itoa(i) }
func (m Model) permCancelID() string   { return m.prefix + "props:cancel" }
func (m Model) permApplyID() string    { return m.prefix + "props:apply" }

// withPerm applies f to a copy of the state (Model is a value).
func (m Model) withPerm(f func(p *propsState, pe *permEdit)) Model {
	p := *m.props
	pe := *p.perm
	f(&p, &pe)
	p.perm = &pe
	m.props = &p
	return m
}

// apply runs the chmod (preserving setuid/setgid/sticky) and re-reads the
// actual mode; returns false on error or when the result is not the requested
// one.
func (pe *permEdit) apply() bool {
	pe.err, pe.note = "", ""
	if !pe.dirty() {
		return true
	}
	want := pe.cur
	special := pe.orig & (fs.ModeSetuid | fs.ModeSetgid | fs.ModeSticky)
	if pe.id != nil {
		if fi, err := permLstat(pe.path); err != nil || fi.Mode()&fs.ModeSymlink != 0 || !os.SameFile(fi, pe.id) {
			pe.err = permChangedText()
			return false
		}
	}
	if err := permChmod(pe.path, special|want); err != nil {
		var pathErr *fs.PathError
		if errors.As(err, &pathErr) {
			err = pathErr.Err
		}
		if errors.Is(err, syscall.ELOOP) {
			pe.err = permChangedText()
		} else if errors.Is(err, fs.ErrPermission) {
			pe.err = i18n.T("arch.perm_denied")
		} else {
			pe.err = i18n.T("arch.perm_error", "error", ui.Sanitize(err.Error()))
		}
		return false
	}
	fi, err := permLstat(pe.path)
	if err != nil {
		pe.err = i18n.T("arch.perm_reread_error", "error", ui.Sanitize(err.Error()))
		return false
	}
	pe.orig = fi.Mode()
	pe.cur = fi.Mode().Perm()
	pe.id = fi
	if pe.cur != want {
		pe.note = i18n.T("arch.perm_partial", "got", fmt.Sprintf("%03o", uint32(pe.cur)), "want", fmt.Sprintf("%03o", uint32(want)))
		return false
	}
	return true
}

// permOKAction: OK applies when a change is pending; on error/warning the
// window stays open showing what happened.
func (m Model) permOKAction() Model {
	ok := true
	m = m.withPerm(func(_ *propsState, pe *permEdit) {
		if pe.dirty() {
			ok = pe.apply()
		}
	})
	if !ok {
		return m
	}
	return m.closeProps()
}

func (m Model) permActivate(i int) Model {
	switch {
	case i < 9:
		return m.withPerm(func(_ *propsState, pe *permEdit) {
			pe.focus = i
			pe.cur ^= permBit(i)
			pe.err, pe.note = "", ""
		})
	case i == permOK:
		return m.permOKAction()
	case i == permCancel:
		return m.closeProps()
	case i == permApply:
		return m.withPerm(func(_ *propsState, pe *permEdit) { pe.focus = permApply; pe.apply() })
	}
	return m
}

func (m Model) permKey(k tea.KeyMsg) Model {
	pe := m.props.perm
	move := func(to int) Model {
		return m.withPerm(func(_ *propsState, pe *permEdit) { pe.focus = to })
	}
	f := pe.focus
	switch k.String() {
	case "esc", "q":
		return m.closeProps() // cancels without applying
	case "enter":
		if f == permApply || f == permCancel {
			return m.permActivate(f)
		}
		return m.permOKAction()
	case " ":
		return m.permActivate(f)
	case "tab":
		return move((f + 1) % permFocusN)
	case "shift+tab":
		return move((f + permFocusN - 1) % permFocusN)
	case "left", "h":
		switch {
		case f < 9 && f%3 > 0, f > permOK:
			return move(f - 1)
		}
	case "right", "l":
		switch {
		case f < 9 && f%3 < 2, f >= permOK && f < permApply:
			return move(f + 1)
		}
	case "up", "k":
		switch {
		case f >= 3 && f < 9:
			return move(f - 3)
		case f >= permOK:
			return move(6)
		}
	case "down", "j":
		switch {
		case f < 6:
			return move(f + 3)
		case f < 9:
			return move(permOK)
		}
	}
	return m
}

func (m Model) permMouse(e tea.MouseMsg) Model {
	if !isClick(e) {
		return m
	}
	for i := 0; i < 9; i++ {
		if inZone(m.permBoxID(i), e) {
			return m.permActivate(i)
		}
	}
	switch {
	case inZone(m.propsOKID(), e):
		return m.permActivate(permOK)
	case inZone(m.permCancelID(), e):
		return m.permActivate(permCancel)
	case inZone(m.permApplyID(), e):
		return m.permActivate(permApply)
	}
	return m
}

// permGridView: the grid lines (they replace the "Permissions" line).
func (m Model) permGridView(lw, inner int) []string {
	pe := m.props.perm
	vw := max(inner-lw-1, 4)
	// column widths follow the translated headers ("Read  " "Write  " "Execute ")
	var cols [3]int
	head := ""
	for c, k := range permWhat {
		t := i18n.T(k)
		cols[c] = max(lipgloss.Width(t)+2, 5)
		if c == 2 {
			cols[c] = max(lipgloss.Width(t)+1, 4)
		}
		head += padRight(t, cols[c])
	}
	modeStr := (pe.orig&^fs.ModePerm | pe.cur).String()
	value := propValue.Render(head) + "  " + propName.Render(modeStr+" ("+pe.octal()+")")
	if lipgloss.Width(head)+2+lipgloss.Width(modeStr)+lipgloss.Width(pe.octal())+3 > vw {
		value = propValue.Render(ui.Truncate(head+"  "+pe.octal(), vw))
	}
	rows := []string{propLabel.Render(padRight(i18n.T("arch.perm_label"), lw)) + " " + value}
	for r := 0; r < 3; r++ {
		line := propLabel.Render(padRight("  "+i18n.T(permWho[r]), lw)) + " "
		for c := 0; c < 3; c++ {
			i := r*3 + c
			box := "[ ]"
			if pe.cur&permBit(i) != 0 {
				box = "[x]"
			}
			st := propValue
			if pe.focus == i {
				st = menuHot
			}
			line += zone.Mark(m.permBoxID(i), st.Render(box)) + strings.Repeat(" ", cols[c]-3)
		}
		rows = append(rows, line)
	}
	if pe.err != "" {
		rows = append(rows, ui.ErrStyle.Render(ui.Truncate(pe.err, inner)))
	}
	if pe.note != "" {
		rows = append(rows, lipgloss.NewStyle().Foreground(ui.Warn).Render(ui.Truncate(pe.note, inner)))
	}
	return rows
}

// permButtons: OK  Cancel  Apply (as on Windows).
func (m Model) permButtons() string {
	pe := m.props.perm
	btn := func(i int, st lipgloss.Style, label string) string {
		if pe.focus == i {
			st = st.Underline(true)
			label = "›" + label + "‹"
		} else {
			label = " " + label + " "
		}
		return st.Render(label)
	}
	apply := ui.ButtonOff
	if pe.dirty() {
		apply = btnNeutral
	}
	return zone.Mark(m.propsOKID(), btn(permOK, ui.Button, " "+i18n.T("arch.btn_ok")+" ")) + "  " +
		zone.Mark(m.permCancelID(), btn(permCancel, btnNeutral, i18n.T("arch.btn_cancel"))) + "  " +
		zone.Mark(m.permApplyID(), btn(permApply, apply, i18n.T("arch.btn_apply")))
}
