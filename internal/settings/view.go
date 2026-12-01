package settings

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

var (
	white      = lipgloss.Color("#FFFFFF")
	btnNeutral = lipgloss.NewStyle().Foreground(white).Background(lipgloss.Color("#444455")).Padding(0, 1)
	mutedStyle = lipgloss.NewStyle().Foreground(ui.Muted)
)

// accent is the color of the panel chrome: the accent being edited, so the
// choice is previewed live.
func (m Model) accent() lipgloss.Color {
	if config.ValidColor(m.cfg.AccentColor) {
		return lipgloss.Color(m.cfg.AccentColor)
	}
	return ui.Accent
}

// layout describes how the rows of the screen are used.
type layout struct {
	cw        int // content width (inside border and padding)
	rows      int // rows inside the border
	showPath  bool
	showHints bool
	bodyH     int // rows for the scrollable body
}

func (m Model) layout() layout {
	l := layout{cw: max(m.width-4, 1), rows: max(m.height-2, 1)}
	l.showPath = l.rows >= 8
	l.showHints = l.rows >= 5
	used := 2 // title + buttons
	if l.showPath {
		used++
	}
	if l.showHints {
		used++
	}
	l.bodyH = max(l.rows-used, 1)
	return l
}

// bodyLine is one line of the scrollable body: a section title, a blank line,
// or the label/description line of a field.
type bodyLine struct {
	field   int    // -1 for section titles and blank lines
	section string // section i18n key (titles only)
	desc    bool   // description line of field
}

func (m Model) bodyLines() []bodyLine {
	var out []bodyLine
	sec := ""
	for i, f := range m.fields {
		if f.section != sec {
			if sec != "" {
				out = append(out, bodyLine{field: -1})
			}
			sec = f.section
			out = append(out, bodyLine{field: -1, section: sec})
		}
		out = append(out, bodyLine{field: i}, bodyLine{field: i, desc: true})
	}
	return out
}

func (m *Model) clampScroll() {
	n := len(m.bodyLines())
	m.scroll = max(min(m.scroll, n-m.layout().bodyH), 0)
}

func (m *Model) scrollBy(d int) {
	m.scroll += d
	m.clampScroll()
}

// ensureVisible scrolls so that the focused field (and its section title,
// when it is the first of the section) is on screen.
func (m *Model) ensureVisible() {
	if m.focus >= len(m.fields) {
		m.clampScroll()
		return
	}
	lines := m.bodyLines()
	first := -1
	for k, l := range lines {
		if l.field == m.focus && !l.desc {
			first = k
			break
		}
	}
	top, bottom := first, first+1
	if top > 0 && lines[top-1].section != "" {
		top--
	}
	h := m.layout().bodyH
	if top < m.scroll {
		m.scroll = top
	}
	if bottom >= m.scroll+h {
		m.scroll = bottom - h + 1
	}
	if first < m.scroll { // body shorter than the field
		m.scroll = first
	}
	m.clampScroll()
}

// visibleFields returns the range of fields with a line on screen.
func (m Model) visibleFields() (first, last int) {
	lines := m.bodyLines()
	h := m.layout().bodyH
	first, last = len(m.fields), -1
	for k := m.scroll; k < len(lines) && k < m.scroll+h; k++ {
		if f := lines[k].field; f >= 0 {
			first, last = min(first, f), max(last, f)
		}
	}
	return first, last
}

// fit pads or truncates the (possibly styled) s to exactly w columns.
func fit(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if sw := ansi.StringWidth(s); sw > w {
		s = ansi.Truncate(s, w, "…")
	}
	if sw := ansi.StringWidth(s); sw < w {
		s += strings.Repeat(" ", w-sw)
	}
	return s
}

// plain truncates unstyled text to w columns.
func plain(s string, w int) string { return ui.Truncate(ui.Sanitize(s), w) }

// View implements tea.Model.
func (m Model) View() string { return zone.Scan(m.render()) }

func (m Model) render() string {
	l := m.layout()
	var lines []string

	lines = append(lines, m.titleLine(l.cw))
	if l.showPath {
		path := m.path
		if path == "" {
			path = i18n.T("cli.no_config_path")
		}
		lines = append(lines, mutedStyle.Render(plain(i18n.T("settings.file", "path", path), l.cw)))
	}

	if m.dialog != dialogNone {
		area := l.rows - len(lines)
		lines = append(lines, m.dialogLines(l.cw, area)...)
	} else {
		body := m.bodyLines()
		for k := m.scroll; k < m.scroll+l.bodyH; k++ {
			if k < len(body) {
				lines = append(lines, m.renderBodyLine(body[k], l.cw))
			} else {
				lines = append(lines, "")
			}
		}
		lines = append(lines, m.buttonsLine(l.cw))
		if l.showHints {
			lines = append(lines, m.statusLine(l.cw))
		}
	}

	if len(lines) > l.rows {
		lines = lines[:l.rows]
	}
	for len(lines) < l.rows {
		lines = append(lines, "")
	}
	for i, s := range lines {
		lines[i] = " " + fit(s, l.cw) + " "
	}
	frame := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(m.accent())
	out := frame.Render(strings.Join(lines, "\n"))
	if m.width < 4 || m.height < 3 { // too small for a frame
		return strings.Join(lines, "\n")
	}
	return out
}

func (m Model) titleLine(w int) string {
	title := lipgloss.NewStyle().Bold(true).Foreground(white).Background(m.accent()).Padding(0, 1).
		Render(plain("navi · "+i18n.T("settings.title"), max(w-2, 1)))
	if !m.Dirty() {
		return title
	}
	mod := lipgloss.NewStyle().Foreground(ui.Warn).Render("● " + i18n.T("settings.modified"))
	gap := w - ansi.StringWidth(title) - ansi.StringWidth(mod)
	if gap < 1 {
		return title
	}
	return title + strings.Repeat(" ", gap) + mod
}

func (m Model) renderBodyLine(bl bodyLine, w int) string {
	switch {
	case bl.section != "":
		return lipgloss.NewStyle().Bold(true).Foreground(m.accent()).Render(plain(i18n.T(bl.section), w))
	case bl.field < 0:
		return ""
	case bl.desc:
		f := m.fields[bl.field]
		if bl.field == m.focus && !m.bufValid(f) {
			return "    " + ui.ErrStyle.Render(plain(m.invalidText(f), w-4))
		}
		return "    " + mutedStyle.Render(plain(i18n.T("settings."+f.key+"_desc"), w-4))
	}
	return m.fieldRow(bl.field, w)
}

func (m Model) invalidText(f field) string {
	if f.kind == kindColor {
		return i18n.T("settings.invalid_color")
	}
	return i18n.T("settings.invalid_number", "min", f.min, "max", f.max)
}

// fieldRow renders "› Label      control".
func (m Model) fieldRow(i, w int) string {
	f := m.fields[i]
	focused := i == m.focus
	lw := min(max(w*45/100, 6), 30)
	cw := max(w-2-lw-1, 1)

	marker, labelStyle := "  ", lipgloss.NewStyle()
	if focused {
		marker = lipgloss.NewStyle().Foreground(m.accent()).Bold(true).Render("›") + " "
		labelStyle = labelStyle.Bold(true).Foreground(m.accent())
	}
	label := labelStyle.Render(fit(plain(i18n.T("settings."+f.key), lw), lw))
	return zone.Mark(m.rowID(i), marker+label) + " " + m.control(i, cw, focused)
}

func (m Model) control(i, w int, focused bool) string {
	f := m.fields[i]
	arrow := mutedStyle
	if focused {
		arrow = lipgloss.NewStyle().Foreground(m.accent()).Bold(true)
	}
	switch f.kind {
	case kindToggle:
		on := *f.b(&m.cfg)
		text, st := "[ ] "+i18n.T("settings.off"), mutedStyle
		if on {
			text, st = "[x] "+i18n.T("settings.on"), lipgloss.NewStyle().Foreground(ui.Good)
		}
		if focused {
			st = st.Bold(true)
		}
		return zone.Mark(m.ctlID(i), st.Render(plain(text, w)))

	case kindChoice:
		cur := *f.s(&m.cfg)
		label := cur
		for _, o := range f.opts(cur) {
			if o.value == cur {
				label = o.label
			}
		}
		return zone.Mark(m.prevID(i), arrow.Render("‹")) + " " +
			zone.Mark(m.ctlID(i), plain(label, max(w-4, 1))) + " " +
			zone.Mark(m.nextID(i), arrow.Render("›"))

	case kindNumber:
		text := m.bufs[f.key]
		if focused {
			text += "▏"
		}
		text += f.unit
		st := lipgloss.NewStyle()
		if !m.bufValid(f) {
			st = ui.ErrStyle
		}
		return zone.Mark(m.prevID(i), arrow.Render("‹")) + " " +
			zone.Mark(m.ctlID(i), st.Render(plain(text, max(w-4, 1)))) + " " +
			zone.Mark(m.nextID(i), arrow.Render("›"))

	case kindColor:
		buf := m.bufs[f.key]
		swatch := ui.ErrStyle.Render("×")
		if config.ValidColor(buf) {
			swatch = lipgloss.NewStyle().Foreground(lipgloss.Color(buf)).Render("███")
		}
		st := lipgloss.NewStyle()
		if !config.ValidColor(buf) {
			st = ui.ErrStyle
		}
		text := tail(buf, max(w-5, 1), focused)
		return zone.Mark(m.ctlID(i), st.Render(text)+" "+swatch)

	default: // kindText
		buf := m.bufs[f.key]
		if buf == "" && !focused {
			return zone.Mark(m.ctlID(i), mutedStyle.Render(plain(i18n.T("settings.editor_auto"), w)))
		}
		return zone.Mark(m.ctlID(i), tail(buf, w, focused))
	}
}

// tail shows the end of an edited text (with a cursor when focused) in w columns.
func tail(s string, w int, cursor bool) string {
	s = ui.Sanitize(s)
	if cursor {
		w--
	}
	if w < 1 {
		w = 1
	}
	if lipgloss.Width(s) > w {
		r := []rune(s)
		for len(r) > 0 && lipgloss.Width("…"+string(r)) > w {
			r = r[1:]
		}
		s = "…" + string(r)
	}
	if cursor {
		s += "▏"
	}
	return s
}

func (m Model) buttonsLine(w int) string {
	labels := []string{i18n.T("settings.save"), i18n.T("settings.reset"), i18n.T("settings.cancel")}
	// full labels when they fit (2 columns of padding each, 1 space between)
	each := 0
	for _, l := range labels {
		each = max(each, lipgloss.Width(l))
	}
	total := 0
	for _, l := range labels {
		total += lipgloss.Width(l) + 3
	}
	if total-1 > w {
		each = max((w-2)/3-2, 1)
	}
	var parts []string
	for b, label := range labels {
		st := btnNeutral
		if m.focus == len(m.fields)+b {
			st = ui.Button
		}
		parts = append(parts, zone.Mark(m.buttonID(b), st.Render(plain(label, each))))
	}
	return strings.Join(parts, " ")
}

func (m Model) statusLine(w int) string {
	switch {
	case m.msg != "" && m.msgErr:
		return ui.ErrStyle.Render(plain(m.msg, w))
	case m.msg != "":
		return lipgloss.NewStyle().Foreground(ui.Good).Render(plain(m.msg, w))
	}
	return mutedStyle.Render(plain(i18n.T("settings.hints"), w))
}

// dialogLines renders the confirmation dialog centered in w×h.
func (m Model) dialogLines(w, h int) []string {
	title, body := i18n.T("settings.discard_title"), i18n.T("settings.discard_body")
	if m.dialog == dialogReset {
		title, body = i18n.T("settings.reset_title"), i18n.T("settings.reset_body")
	}
	bw := min(w, 56)
	tw := max(bw-4, 1) // border + padding

	yes, no := btnNeutral, btnNeutral
	if m.dialogYes {
		yes = ui.Button
	} else {
		no = ui.Button
	}
	buttons := zone.Mark(m.dialogYesID(), yes.Render(i18n.T("settings.yes"))) + "  " +
		zone.Mark(m.dialogNoID(), no.Render(i18n.T("settings.no")))
	if pad := tw - ansi.StringWidth(buttons); pad > 0 {
		buttons = strings.Repeat(" ", pad) + buttons
	}

	wrapped := strings.Split(lipgloss.NewStyle().Width(tw).Render(body), "\n")
	inner := h - 2 // border
	// title + body + blank + buttons; drop the blank line and then body
	// lines when the screen is short
	blank := inner >= len(wrapped)+3
	maxBody := inner - 2
	if blank {
		maxBody--
	}
	if maxBody < len(wrapped) {
		wrapped = wrapped[:max(maxBody, 0)]
	}
	rows := []string{lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render(plain(title, tw))}
	rows = append(rows, wrapped...)
	if blank {
		rows = append(rows, "")
	}
	rows = append(rows, buttons)
	for i, r := range rows {
		rows[i] = fit(r, tw)
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Warn).Padding(0, 1).
		Render(strings.Join(rows, "\n"))

	boxLines := strings.Split(box, "\n")
	left := strings.Repeat(" ", max((w-bw)/2, 0))
	top := max((h-len(boxLines))/2, 0)
	out := make([]string, 0, h)
	for i := 0; i < top; i++ {
		out = append(out, "")
	}
	for _, l := range boxLines {
		out = append(out, left+l)
	}
	return out
}
