package explorer

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

var (
	propLabel = lipgloss.NewStyle().Foreground(ui.Muted)
	propValue = lipgloss.NewStyle().Foreground(lipgloss.Color("#EEEEEE"))
	propName  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))
)

var propsSeq atomic.Int64

// propsState: the "Properties" window.
type propsState struct {
	id      int64
	title   string
	name    string
	icon    string
	rows    [][2]string // fixed rows (label, value); "" label = separator
	sizeRow int         // index of the "Size" row (updated by the sum)
	contRow int         // index of the "Contains" row (-1 if none)
	permRow int         // index of the "Permissions" row (-1 if none)
	attrRow int         // index of the "Attributes" row (-1 if none)
	hidden  bool        // hidden name ("Hidden" attribute)
	perm    *permEdit   // editable grid (nil: several items or a symbolic link)

	size, files, dirs int64
	counting          bool
	ch                chan tea.Msg
	cancel            context.CancelFunc
}

// propsProgressMsg: progress of the folder size sum.
type propsProgressMsg struct {
	id                int64
	size, files, dirs int64
	done              bool
}

func (m Model) propsOKID() string { return m.prefix + "props:ok" }

// monthName is the full month name in the current language (props.month_01…12).
func monthName(mo time.Month) string {
	return i18n.T(fmt.Sprintf("props.month_%02d", int(mo)))
}

// fmtDate is the long, locale-aware date of the Properties window
// ("December 1, 2026, 09:29:12" / "1 de dezembro de 2026, 09:29:12").
func fmtDate(t time.Time) string {
	if t.IsZero() {
		return "—"
	}
	return i18n.T("props.date_long",
		"day", strconv.Itoa(t.Day()), "month", monthName(t.Month()),
		"year", strconv.Itoa(t.Year()), "time", t.Format("15:04:05"))
}

// groupThousands: 1130 → "1,130" (the separator comes from core.thousands_sep).
func groupThousands(n int64) string {
	sep := i18n.T("core.thousands_sep")
	if sep == "core.thousands_sep" {
		sep = ","
	}
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteString(sep)
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// sizeText: "512 bytes" or "1.5 KB (1,536 bytes)".
func sizeText(n int64) string {
	b := i18n.T("props.bytes", "n", groupThousands(n))
	if float64(n) < sizeBase() {
		return b
	}
	return HumanSize(n) + " (" + b + ")"
}

// sizeBase is 1024 or 1000 depending on the size_units setting.
func sizeBase() float64 {
	if config.Get().SizeUnits == "decimal" {
		return 1000
	}
	return 1024
}

// typeName describes the item type like Windows does.
func typeName(name string, fi os.FileInfo) string {
	mode := fi.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		return i18n.T("props.type_symlink")
	case mode.IsDir():
		return i18n.T("props.type_folder")
	case mode&os.ModeNamedPipe != 0:
		return i18n.T("props.type_fifo")
	case mode&os.ModeSocket != 0:
		return i18n.T("props.type_socket")
	case mode&os.ModeDevice != 0:
		return i18n.T("props.type_device")
	}
	ext := strings.TrimPrefix(filepath.Ext(name), ".")
	if ext == "" || "."+ext == name {
		if mode.Perm()&0o111 != 0 {
			return i18n.T("props.type_executable")
		}
		return i18n.T("props.type_file")
	}
	// the extension comes from the name (may contain ESC etc.)
	return i18n.T("props.type_ext", "ext", ui.Sanitize(strings.ToUpper(ext)))
}

// openProps opens the Properties window for one or several items.
func (m Model) openProps(targets []string) (Model, tea.Cmd) {
	if len(targets) == 0 {
		return m, nil
	}
	p := &propsState{id: propsSeq.Add(1), contRow: -1, permRow: -1, attrRow: -1}
	needWalk := false
	add := func(label, value string) { p.rows = append(p.rows, [2]string{label, value}) }
	sep := func() { p.rows = append(p.rows, [2]string{"", ""}) }

	if len(targets) == 1 {
		path := targets[0]
		fi, err := os.Lstat(path)
		if err != nil {
			m.msg, m.msgErr = errText(err), true
			return m, nil
		}
		name := filepath.Base(path)
		p.title = i18n.T("props.title_of", "name", ui.Sanitize(name))
		p.name = ui.Sanitize(name)
		p.icon = "■"
		if fi.IsDir() {
			p.icon = "▸"
		}
		add(i18n.T("props.type"), typeName(name, fi))
		add(i18n.T("props.location"), ui.Sanitize(filepath.Dir(path)))
		if fi.Mode()&os.ModeSymlink != 0 {
			t, _ := os.Readlink(path)
			add(i18n.T("props.target"), ui.Sanitize(t))
		}
		p.sizeRow = len(p.rows)
		if fi.IsDir() {
			add(i18n.T("props.size"), i18n.T("props.calculating"))
			p.contRow = len(p.rows)
			add(i18n.T("props.contains"), i18n.T("props.calculating"))
			needWalk = true
		} else {
			add(i18n.T("props.size"), sizeText(fi.Size()))
		}
		sep()
		birth, access := fileTimes(path, fi)
		add(i18n.T("props.created"), fmtDate(birth))
		add(i18n.T("props.modified"), fmtDate(fi.ModTime()))
		add(i18n.T("props.accessed"), fmtDate(access))
		sep()
		perm := fi.Mode().Perm()
		p.permRow = len(p.rows)
		mode := fmt.Sprintf("%s (%03o)", fi.Mode().String(), perm)
		if fi.Mode()&os.ModeSymlink != 0 {
			add(i18n.T("props.permissions"), i18n.T("props.perm_link", "mode", mode))
		} else {
			add(i18n.T("props.permissions"), mode)
			p.perm = newPermEdit(path, fi.Mode())
		}
		if o := owner(fi); o != "" {
			add(i18n.T("props.owner"), ui.Sanitize(o))
		}
		p.hidden = isHidden(name)
		p.attrRow = len(p.rows)
		add(i18n.T("props.attributes"), attrText(perm, p.hidden))
	} else {
		p.title = i18n.T("props.title")
		p.name = i18n.N("props.selected_items", len(targets))
		p.icon = "▤"
		types := map[string]bool{}
		for _, t := range targets {
			if fi, err := os.Lstat(t); err == nil {
				types[typeName(filepath.Base(t), fi)] = true
			}
		}
		kind := i18n.T("props.multiple_types")
		if len(types) == 1 {
			for k := range types {
				kind = i18n.T("props.all_of_type", "type", k)
			}
		}
		add(i18n.T("props.type"), kind)
		add(i18n.T("props.location"), ui.Sanitize(filepath.Dir(targets[0])))
		p.sizeRow = len(p.rows)
		add(i18n.T("props.size"), i18n.T("props.calculating"))
		p.contRow = len(p.rows)
		add(i18n.T("props.contains"), i18n.T("props.calculating"))
		needWalk = true
	}

	m.props = p
	if !needWalk {
		return m, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	ch := make(chan tea.Msg, 4)
	p.ch, p.cancel, p.counting = ch, cancel, true
	go walkSizes(ctx, p.id, append([]string(nil), targets...), ch)
	return m, waitOp(ch)
}

// walkSizes sums sizes and counts files/folders (without following links),
// sending the progress every ~150ms and the total at the end.
func walkSizes(ctx context.Context, id int64, roots []string, ch chan tea.Msg) {
	defer close(ch)
	var size, files, dirs int64
	last := time.Now()
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err != nil {
				return nil // no permission: ignore and go on
			}
			if d.IsDir() {
				if p != root || len(roots) > 1 {
					dirs++
				}
			} else {
				files++
				if d.Type().IsRegular() {
					if fi, e := d.Info(); e == nil {
						size += fi.Size()
					}
				}
			}
			if time.Since(last) > 150*time.Millisecond {
				last = time.Now()
				select {
				case ch <- propsProgressMsg{id: id, size: size, files: files, dirs: dirs}:
				default:
				}
			}
			return nil
		})
	}
	if ctx.Err() == nil {
		ch <- propsProgressMsg{id: id, size: size, files: files, dirs: dirs, done: true}
	}
}

func (m Model) handlePropsMsg(r propsProgressMsg) (Model, tea.Cmd) {
	if m.props == nil || m.props.id != r.id {
		return m, nil // window already closed or from another opening
	}
	p := *m.props
	p.size, p.files, p.dirs, p.counting = r.size, r.files, r.dirs, !r.done
	m.props = &p
	if r.done {
		return m, nil
	}
	return m, waitOp(p.ch)
}

func (m Model) closeProps() Model {
	if m.props != nil && m.props.cancel != nil {
		m.props.cancel()
	}
	m.props = nil
	return m
}

func (m Model) propsKey(k tea.KeyMsg) Model {
	if m.props.perm != nil {
		return m.permKey(k)
	}
	switch k.String() {
	case "esc", "enter", "q", " ":
		return m.closeProps()
	}
	return m
}

func (m Model) propsMouse(e tea.MouseMsg) Model {
	if m.props.perm != nil {
		return m.permMouse(e)
	}
	if isClick(e) && inZone(m.propsOKID(), e) {
		return m.closeProps()
	}
	return m
}

// propsCursor opens the properties of the item under the cursor (Alt+Enter).
func (m Model) propsCursor() (Model, tea.Cmd) {
	if m.focus == paneTree {
		r, ok := m.sideRowAt(m.tcursor)
		if !ok {
			return m, nil
		}
		switch r.kind {
		case sidePin:
			return m.openProps([]string{m.nav.pins[r.pinIdx]})
		case sideTree:
			return m.openProps([]string{r.node.Path})
		}
		return m, nil
	}
	if m.cursor >= len(m.entries) || m.entries[m.cursor].Parent {
		return m.openProps([]string{m.dir}) // ".." → properties of the current folder
	}
	return m.openProps(m.menuTargets(m.cursor))
}

func (m Model) propsView() string {
	p := m.props
	W := m.layoutW()
	inner := min(max(W-8, 24), 66)
	lw := 15
	for _, r := range p.rows { // labels are translated: fit the longest one
		lw = max(lw, lipgloss.Width(r[0])+1)
	}
	lw = min(lw, inner/2)
	vw := max(inner-lw-1, 4)

	rows := []string{
		popupTitle.Render(ui.Truncate(p.title, inner)),
		"",
		iconStyle.Render(p.icon+" ") + propName.Render(ui.Truncate(p.name, inner-2)),
		menuSep.Render(strings.Repeat("─", inner)),
	}
	for i, r := range p.rows {
		if r[0] == "" {
			rows = append(rows, menuSep.Render(strings.Repeat("─", inner)))
			continue
		}
		v := r[1]
		switch {
		case i == p.sizeRow && (p.contRow >= 0):
			v = sizeText(p.size)
			if p.counting {
				v += " — " + i18n.T("props.calculating")
			}
		case i == p.contRow:
			v = i18n.T("props.contains_value", "files", i18n.N("core.n_files", int(p.files)), "folders", i18n.N("core.n_folders", int(p.dirs)))
		}
		if i == p.permRow && p.perm != nil {
			rows = append(rows, m.permGridView(lw, inner)...)
			continue
		}
		if i == p.attrRow && p.perm != nil {
			v = attrText(p.perm.orig.Perm(), p.hidden)
		}
		rows = append(rows, propLabel.Render(padRight(r[0], lw))+" "+propValue.Render(ui.Truncate(v, vw)))
	}
	if p.perm != nil {
		rows = append(rows, "", lipgloss.PlaceHorizontal(inner, lipgloss.Right, m.permButtons()))
		if m.layoutH() < 26 && len(rows) > 2 && rows[1] == "" {
			rows = append(rows[:1], rows[2:]...) // short screen: save one line
		}
		return dialogStyle.Render(strings.Join(rows, "\n"))
	}
	ok := zone.Mark(m.propsOKID(), ui.Button.Render("  "+i18n.T("dialog.ok")+"  "))
	rows = append(rows, "", lipgloss.PlaceHorizontal(inner, lipgloss.Right, ok))
	return dialogStyle.Render(strings.Join(rows, "\n"))
}

// attrText: the "Attributes" row (Read-only derived from the owner's write bit).
func attrText(perm os.FileMode, hidden bool) string {
	check := func(b bool) string {
		if b {
			return "[x]"
		}
		return "[ ]"
	}
	return check(perm&0o200 == 0) + " " + i18n.T("props.read_only") + "   " + check(hidden) + " " + i18n.T("props.hidden")
}
