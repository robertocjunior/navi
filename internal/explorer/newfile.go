package explorer

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/ui"
)

const newFileExt = ".txt"

// newFileBase is the suggested name (without extension) of a new file.
func newFileBase() string { return i18n.T("dialog.new_file_base") }

// newDirBase is the suggested name of a new folder.
func newDirBase() string { return i18n.T("dialog.new_folder_base") }

var warnStyle = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(ui.Warn).Padding(0, 2)

// newFileState: the "New file" dialog (and the extension warning) or "New folder".
type newFileState struct {
	folder bool // "New folder" dialog (no extension warning)
	dir    string
	input  textInput
	err    string

	ask    bool   // extension warning open
	askYes bool   // focused button in the warning (false = "No", the default)
	name   string // typed name, waiting for the warning's answer
}

func (m Model) newOKID() string     { return m.prefix + "new:ok" }
func (m Model) newCancelID() string { return m.prefix + "new:cancel" }
func (m Model) askYesID() string    { return m.prefix + "new:yes" }
func (m Model) askNoID() string     { return m.prefix + "new:no" }

// extOf returns the extension as the user sees it ("" for ".bashrc" or "readme").
func extOf(name string) string {
	ext := filepath.Ext(name)
	if ext == name {
		return ""
	}
	return ext
}

// asTxt keeps the name and replaces (or adds) the extension with .txt.
func asTxt(name string) string {
	return strings.TrimSuffix(name, extOf(name)) + newFileExt
}

// defaultNewName: "New Text Document.txt", or "(2)", "(3)"... if it exists.
func defaultNewName(dir string) string {
	base := newFileBase()
	name := base + newFileExt
	for i := 2; ; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
		name = fmt.Sprintf("%s (%d)%s", base, i, newFileExt)
	}
}

// defaultFolderName: "New folder", or "New folder (2)"... if it exists.
func defaultFolderName(dir string) string {
	base := newDirBase()
	name := base
	for i := 2; ; i++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); errors.Is(err, os.ErrNotExist) {
			return name
		}
		name = fmt.Sprintf("%s (%d)", base, i)
	}
}

// openNewFolder opens the "New folder" dialog with the suggested name fully
// selected (F7 or the folder menu).
func (m Model) openNewFolder() Model {
	name := defaultFolderName(m.dir)
	n := len([]rune(name))
	in := newInput(name, n)
	in.selA, in.selB = 0, n
	m.newFile = &newFileState{folder: true, dir: m.dir, input: in}
	return m
}

// openNewFile opens the dialog with the suggested name and the part before
// .txt selected: just type the name.
func (m Model) openNewFile() Model {
	name := defaultNewName(m.dir)
	baseLen := len([]rune(name)) - len([]rune(newFileExt))
	in := newInput(name, baseLen)
	in.selA, in.selB = 0, baseLen
	m.newFile = &newFileState{dir: m.dir, input: in}
	return m
}

// submitNew validates the name; if the extension isn't .txt, it asks before creating.
func (m Model) submitNew() Model {
	nf := *m.newFile
	name := nf.input.String()
	if err := validName(name); err != nil {
		nf.err = err.Error()
		m.newFile = &nf
		return m
	}
	if nf.folder {
		return m.createFile(name)
	}
	if !strings.EqualFold(extOf(name), newFileExt) {
		nf.ask, nf.askYes, nf.name = true, false, name
		m.newFile = &nf
		return m
	}
	return m.createFile(name)
}

// answer handles the warning's answer: Yes creates with the typed name; No
// creates with the same name and the .txt extension.
func (m Model) answer(yes bool) Model {
	name := m.newFile.name
	if !yes {
		name = asTxt(name)
	}
	return m.createFile(name)
}

// createFile creates the empty file (or the folder) without ever overwriting
// (O_EXCL / mkdir fail if it exists).
func (m Model) createFile(name string) Model {
	nf := *m.newFile
	nf.ask = false
	if err := validName(name); err != nil {
		nf.err = err.Error()
		m.newFile = &nf
		return m
	}
	path := filepath.Join(nf.dir, name)
	var err error
	if nf.folder {
		err = os.Mkdir(path, 0o755)
	} else {
		var f *os.File
		if f, err = os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644); err == nil {
			f.Close()
		}
	}
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			nf.err = i18n.T("dialog.item_exists_named", "name", ui.Sanitize(name))
		} else {
			var pe *os.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			nf.err = errText(err)
		}
		// show in the field the name we actually tried to create
		nf.input = newInput(name, len([]rune(name)))
		m.newFile = &nf
		return m
	}
	m.newFile = nil
	verb, msgKey := i18n.T("core.undo_new_file"), "status.file_created"
	if nf.folder {
		verb, msgKey = i18n.T("core.undo_new_folder"), "status.folder_created"
		m.tree.Reload()
	}
	m = m.record(undoEntry{kind: undoCreate, verb: verb, what: ui.Sanitize(name),
		pairs: []fileops.Change{{Dst: path}}})
	m = m.navigate(nf.dir, name, true)
	m.focus = paneList
	m.msg, m.msgErr = i18n.T(msgKey, "name", ui.Sanitize(name)), false
	return m
}

func (m Model) newFileKey(k tea.KeyMsg) Model {
	nf := *m.newFile
	if nf.ask {
		switch k.String() {
		case "s", "S", "y", "Y": // "s" = "sim" (Portuguese for yes)
			return m.answer(true)
		case "n", "N", "esc":
			return m.answer(false)
		case "enter", " ":
			return m.answer(nf.askYes)
		case "left", "right", "tab", "shift+tab", "h", "l":
			nf.askYes = !nf.askYes
			m.newFile = &nf
		}
		return m
	}
	switch k.String() {
	case "esc":
		m.newFile = nil
		return m
	case "enter":
		return m.submitNew()
	}
	nf.input.r = append([]rune(nil), nf.input.r...)
	if k.Paste {
		nf.input.insert(string(k.Runes))
	} else {
		nf.input.key(k)
	}
	nf.err = ""
	m.newFile = &nf
	return m
}

func (m Model) newFileMouse(e tea.MouseMsg) Model {
	if !isClick(e) {
		return m
	}
	if m.newFile.ask {
		switch {
		case inZone(m.askYesID(), e):
			return m.answer(true)
		case inZone(m.askNoID(), e):
			return m.answer(false)
		}
		return m
	}
	switch {
	case inZone(m.newOKID(), e):
		return m.submitNew()
	case inZone(m.newCancelID(), e):
		m.newFile = nil
	}
	return m
}

func (m Model) newFileView() string {
	nf := m.newFile
	fw := min(max(m.layoutW()-12, 10), 60)
	title := i18n.T("dialog.new_file_title")
	if nf.folder {
		title = i18n.T("dialog.new_folder_title")
	}
	rows := []string{
		popupTitle.Render(title),
		"",
		infoStyle.Render(ui.Truncate(i18n.T("dialog.in_folder", "path", ui.Sanitize(nf.dir)), fw)),
		"",
		nf.input.view(fw),
	}
	if nf.err != "" {
		rows = append(rows, ui.ErrStyle.Render(ui.Truncate(nf.err, fw)))
	} else {
		rows = append(rows, "")
	}
	btns := zone.Mark(m.newOKID(), ui.Button.Render(i18n.T("dialog.create"))) + "  " +
		zone.Mark(m.newCancelID(), btnNeutral.Render(i18n.T("dialog.cancel")))
	rows = append(rows, lipgloss.PlaceHorizontal(fw, lipgloss.Right, btns))
	return dialogStyle.Render(strings.Join(rows, "\n"))
}

// askView: extension change warning, with "No" focused by default.
func (m Model) askView() string {
	nf := m.newFile
	w := min(max(m.layoutW()-12, 20), 56)
	yes, no := btnNeutral, btnNeutral
	if nf.askYes {
		yes = ui.Button
	} else {
		no = ui.Button
	}
	ext := extOf(nf.name)
	if ext == "" {
		ext = i18n.T("dialog.no_extension")
	}
	rows := []string{
		lipgloss.NewStyle().Bold(true).Foreground(ui.Warn).Render("⚠ " + i18n.T("dialog.ext_title")),
		"",
		lipgloss.NewStyle().Width(w).Render(i18n.T("dialog.ext_warning")),
		"",
		infoStyle.Render(ui.Truncate(i18n.T("dialog.new_extension", "ext", ui.Sanitize(ext)), w)),
		infoStyle.Render(ui.Truncate(i18n.T("dialog.ext_if_no", "name", ui.Sanitize(asTxt(nf.name))), w)),
		"",
		lipgloss.PlaceHorizontal(w, lipgloss.Right,
			zone.Mark(m.askYesID(), yes.Render(i18n.T("dialog.yes")))+"  "+zone.Mark(m.askNoID(), no.Render(i18n.T("dialog.no")))),
	}
	return warnStyle.Render(strings.Join(rows, "\n"))
}
