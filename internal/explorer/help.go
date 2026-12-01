package explorer

import (
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

// helpLabel is the text of the help button in the footer.
func helpLabel() string { return i18n.T("help.button") }

var (
	popupStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(ui.Accent).
			Padding(0, 2)
	popupTitle = lipgloss.NewStyle().Bold(true).Foreground(ui.Accent)
	keyStyle   = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("#FFFFFF"))
	detailName = lipgloss.NewStyle().Bold(true)
)

// helpKeys lists the base help lines as [key, description] i18n keys; an empty
// key is a section title.
var helpKeys = [][2]string{
	{"", "help.section_mouse"},
	{"help.key_tree_click", "help.tree_click"},
	{"help.key_arrow_click", "help.arrow_click"},
	{"help.key_double_click", "help.double_click"},
	{"help.key_wheel", "help.wheel"},
	{"help.key_path_click", "help.path_click"},
	{"help.key_drag", "help.drag"},
	{"help.key_ctrl_click", "help.ctrl_click"},
	{"help.key_right_click", "help.right_click"},
	{"", "help.section_keyboard"},
	{"=Tab", "help.tab"},
	{"=↑ ↓  PgUp PgDn", "help.move"},
	{"=Home  End", "help.home_end"},
	{"=Enter", "help.enter"},
	{"=→ ←", "help.left_right"},
	{"=⌫ Backspace", "help.backspace"},
	{"help.key_space", "help.space"},
	{"=Shift+↑ ↓  Ctrl+A", "help.range_all"},
	{"=Ctrl+C  Ctrl+X", "help.copy_cut"},
	{"=Ctrl+V", "help.paste"},
	{"=Ctrl+F  F3  /", "help.search"},
	{"help.key_in_search", "help.search_syntax"},
	{"=F2", "help.rename"},
	{"=Delete", "help.trash"},
	{"=Shift+Delete", "help.delete"},
	{"=Alt+Enter", "help.properties"},
	{"=Esc", "help.esc"},
	{"=.", "help.hidden"},
	{"=~", "help.home"},
	{"=F5", "help.refresh"},
	{"help.settings_key", "help.settings_desc"},
	{"=F1", "help.help"},
	{"=Ctrl+Q", "help.quit"},
}

// helpLines returns the base help lines, [key, description], in the current
// language; an empty key is a section title. Keys starting with "=" in
// helpKeys are literal key names (not translated).
func helpLines() [][2]string {
	out := make([][2]string, 0, len(helpKeys))
	for _, l := range helpKeys {
		k := l[0]
		switch {
		case strings.HasPrefix(k, "="):
			k = k[1:]
		case k != "":
			k = i18n.T(k)
		}
		out = append(out, [2]string{k, i18n.T(l[1])})
	}
	return out
}

func (m Model) helpBtnID() string   { return m.prefix + "help" }
func (m Model) helpCloseID() string { return m.prefix + "helpclose" }
func (m Model) helpBoxID() string   { return m.prefix + "helpbox" }

// isHelpKey: F1 is the main key; "?" is the alternative.
func isHelpKey(k tea.KeyMsg) bool {
	switch k.String() {
	case "f1", "?":
		return true
	}
	return false
}

func isClick(e tea.MouseMsg) bool {
	return e.Button == tea.MouseButtonLeft && e.Action == tea.MouseActionRelease
}

// helpMouse: with help open, clicking [Close] or outside the popup closes it.
func (m Model) helpMouse(e tea.MouseMsg) Model {
	if !isClick(e) {
		return m
	}
	if inZone(m.helpCloseID(), e) || inZone(m.helpBtnID(), e) || !inZone(m.helpBoxID(), e) {
		m.helpOpen = false
	}
	return m
}

// renderDetails builds the footer: details of the item under the cursor + the help button in the corner.
func (m Model) renderDetails(w int) string {
	btn := zone.Mark(m.helpBtnID(), ui.Button.Render(helpLabel()))
	avail := w - lipgloss.Width(btn) - 1
	if avail < 1 {
		return btn
	}
	text := m.selectionSummary()
	if text == "" {
		text = m.detailsText()
	}
	info := ui.Truncate(text, avail)
	// highlight the name (first field) without affecting the width math
	parts := strings.SplitN(info, " · ", 2)
	styled := detailName.Render(parts[0])
	if len(parts) == 2 {
		styled += infoStyle.Render(" · " + parts[1])
	}
	return styled + strings.Repeat(" ", max(avail-lipgloss.Width(info), 0)+1) + btn
}

// detailsText describes the item under the list cursor (empty if none).
func (m Model) detailsText() string {
	if m.cursor >= len(m.entries) {
		return ""
	}
	e := m.entries[m.cursor]
	if e.Parent {
		return " .. · " + i18n.T("list.parent_folder", "path", ui.Sanitize(filepath.Dir(m.dir)))
	}
	e.loadInfo(m.dir) // local copy; guarantees data even outside the loaded area
	name := ui.Sanitize(e.Name)
	var f []string
	switch {
	case e.Broken:
		f = append(f, i18n.T("list.detail_broken_link"))
	case e.IsDir:
		name += "/"
		f = append(f, i18n.T("list.detail_folder"))
	default:
		f = append(f, HumanSize(e.Size))
	}
	if e.Mode != 0 || !e.ModTime.IsZero() {
		f = append(f, e.Mode.String())
	}
	if !e.ModTime.IsZero() {
		f = append(f, i18n.T("list.detail_modified", "date", fmtListDate(e.ModTime)))
	}
	if e.Link {
		f = append(f, "→ "+ui.Sanitize(e.Target))
	}
	return " " + name + " · " + strings.Join(f, " · ")
}

// wrapWords wraps s into lines of up to w columns (longer words are cut).
func wrapWords(s string, w int) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case lipgloss.Width(cur)+1+lipgloss.Width(word) <= w:
			cur += " " + word
		default:
			out = append(out, ui.Truncate(cur, w))
			cur = word
		}
	}
	return append(out, ui.Truncate(cur, w))
}

// helpColumn renders the help lines in a column of width w. With wrap, long
// descriptions continue on the next line instead of being cut.
func helpColumn(lines [][2]string, w int, wrap bool) []string {
	kw := 0
	for _, l := range lines {
		kw = max(kw, lipgloss.Width(l[0]))
	}
	var b []string
	for _, l := range lines {
		if l[0] == "" {
			if len(b) > 0 {
				b = append(b, "")
			}
			b = append(b, popupTitle.Render(ui.Truncate(l[1], w)))
			continue
		}
		k := ui.Truncate(padRight(l[0], kw), w)
		avail := w - lipgloss.Width(k) - 2
		if wrap && avail >= 12 && lipgloss.Width(l[1]) > avail {
			for i, part := range wrapWords(l[1], avail) {
				lead := k
				if i > 0 {
					lead = strings.Repeat(" ", lipgloss.Width(k))
				}
				b = append(b, keyStyle.Render(lead)+infoStyle.Render("  "+part))
			}
			continue
		}
		line := ui.Truncate(padRight(l[0], kw)+"  "+l[1], w)
		b = append(b, keyStyle.Render(k)+infoStyle.Render(strings.TrimPrefix(line, k)))
	}
	return b
}

// twoColumns splits the help lines into two columns (breaking between sections
// when possible) and returns the lines side by side.
func twoColumns(lines [][2]string, inner int, wrap bool) []string {
	const gap = 3
	cw := (inner - gap) / 2
	// cut point that balances the columns (preferably at the start of a section)
	cut, best := len(lines)/2, -1
	for i := 1; i < len(lines); i++ {
		cost := max(len(helpColumn(lines[:i], cw, wrap)), len(helpColumn(lines[i:], cw, wrap)))
		if lines[i][0] != "" {
			cost++ // cut in the middle of a section
		}
		if best < 0 || cost < best {
			cut, best = i, cost
		}
	}
	left, right := helpColumn(lines[:cut], cw, wrap), helpColumn(lines[cut:], cw, wrap)
	var body []string
	for i := 0; i < max(len(left), len(right)); i++ {
		l, r := "", ""
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		body = append(body, padRight(l, cw+gap)+r)
	}
	return body
}

// helpBox renders the help popup with at most maxW columns and maxH lines. If
// it doesn't fit in the height and there is room, it splits into two columns;
// the Close button always stays visible.
func (m Model) helpBox(maxW, maxH int) string {
	lines := allHelpLines()
	inner := max(maxW-6, 10)  // borda (2) + padding (4)
	bodyMax := max(maxH-6, 1) // border (2) + title and blank line (2) + blank line and button (2)
	body := helpColumn(lines, inner, false)
	if len(body) > bodyMax && inner >= 60 {
		body = twoColumns(lines, inner, true)
		if len(body) > bodyMax {
			body = twoColumns(lines, inner, false)
		}
	}
	if len(body) > bodyMax {
		body = append(body[:bodyMax-1:bodyMax-1], infoStyle.Render("…"))
	}
	b := append([]string{popupTitle.Render(ui.Truncate(i18n.T("help.title", "app", appName), inner)), ""}, body...)
	closeBtn := zone.Mark(m.helpCloseID(), ui.Button.Render(i18n.T("dialog.close")))
	b = append(b, "", lipgloss.PlaceHorizontal(min(inner, 48), lipgloss.Right, closeBtn+" "+infoStyle.Render("Esc")))
	return zone.Mark(m.helpBoxID(), popupStyle.Render(strings.Join(b, "\n")))
}

// overlayHelp draws the help popup centered over the base screen.
func (m Model) overlayHelp(base string) string {
	W, H := m.layoutW(), m.layoutH()
	box := m.helpBox(W-2, H)
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	return overlay(base, box, max((W-bw)/2, 0), max((H-bh)/2, 0), H)
}

// overlay draws box over base with its top-left corner at (x, y), without
// exceeding maxH lines. Background zone markers are stripped so the line cuts
// don't leave broken markers, without calling zone.Scan (which would wipe the
// modal's own zones in the async worker before the outer Scan runs).
func overlay(base, box string, x, y, maxH int) string {
	lines := strings.Split(stripZoneMarkers(base), "\n")
	bl := strings.Split(box, "\n")
	if len(bl) > maxH {
		bl = bl[:maxH]
	}
	bw, W := 0, 0
	for _, l := range bl {
		bw = max(bw, lipgloss.Width(l))
	}
	for _, l := range lines {
		W = max(W, ansi.StringWidth(l))
	}
	// window wider than the screen: stick to the left and cut the excess instead
	// of letting the terminal wrap the lines (which would scramble the screen)
	if W > 0 && bw > W {
		for i := range bl {
			bl[i] = ansi.Truncate(bl[i], W, "")
		}
		bw, x = W, 0
	} else if W > 0 && x+bw > W {
		x = W - bw
	}
	for i, l := range bl {
		row := y + i
		if row < 0 || row >= len(lines) {
			continue
		}
		l += strings.Repeat(" ", bw-lipgloss.Width(l))
		b := lines[row]
		left := ansi.Truncate(b, x, "")
		left += strings.Repeat(" ", max(x-ansi.StringWidth(left), 0))
		right := ansi.TruncateLeft(b, x+bw, "")
		lines[row] = left + "\x1b[0m" + l + "\x1b[0m" + right
	}
	return strings.Join(lines, "\n")
}

// stripZoneMarkers removes bubblezone ANSI markers (\x1b[<digits>z) from s
// without updating the global zone manager.
func stripZoneMarkers(s string) string {
	var b strings.Builder
	for {
		i := strings.Index(s, "\x1b[")
		if i < 0 {
			if b.Len() == 0 {
				return s
			}
			b.WriteString(s)
			return b.String()
		}
		j := i + 2
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
		}
		if j > i+2 && j < len(s) && s[j] == 'z' {
			b.WriteString(s[:i])
			s = s[j+1:]
			continue
		}
		b.WriteString(s[:i+2])
		s = s[i+2:]
	}
}
