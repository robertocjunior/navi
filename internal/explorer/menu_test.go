package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"
)

func rclick(m Model, x, y int) Model {
	m, _ = m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonRight, Action: tea.MouseActionRelease})
	return m
}

func rclickItem(m Model, name string) Model {
	return rclick(m, m.sideWidth()+6, rowY(m, IndexOf(m.entries, name)))
}

func menuLabels(m Model) []string {
	var out []string
	for _, it := range m.menu.items {
		if !it.sep {
			out = append(out, it.label)
		}
	}
	return out
}

func menuIndex(m Model, label string) int {
	for i, it := range m.menu.items {
		if it.label == label {
			return i
		}
	}
	return -1
}

func choose(t *testing.T, m Model, label string) (Model, tea.Cmd) {
	t.Helper()
	i := menuIndex(m, label)
	if i < 0 {
		t.Fatalf("option %q missing: %v", label, menuLabels(m))
	}
	return m.runMenu(i)
}

// drain runs async commands (e.g. the size sum) until they finish.
func drain(m Model, cmd tea.Cmd) Model {
	for cmd != nil {
		msg := cmd()
		if msg == nil {
			break
		}
		m, cmd = m.Update(msg)
	}
	return m
}

const folderMenu = "New file,Paste"
const itemMenu = "Open,Copy,Cut,Move to Trash,Rename,Properties"

// isMenu reports whether the menu contains the items of want (comma separated)
// in that order — extensions may add other items between them.
func isMenu(m Model, want string) bool {
	if m.menu == nil {
		return false
	}
	labels := menuLabels(m)
	i := 0
	for _, w := range strings.Split(want, ",") {
		for i < len(labels) && labels[i] != w {
			i++
		}
		if i == len(labels) {
			return false
		}
		i++
	}
	// the folder menu can't have item entries (and vice versa)
	if want == folderMenu {
		for _, l := range labels {
			if l == "Open" || l == "Rename" {
				return false
			}
		}
	}
	if want == itemMenu && labels[0] != "Open" {
		return false
	}
	return true
}

func TestMenuUnfocusedItemIsFolderMenu(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "file.txt") // not focused
	if !isMenu(m, folderMenu) {
		t.Fatalf("menu: %v", m.menu)
	}
	if m.cursor != IndexOf(m.entries, "alpha") {
		t.Error("right click on an unfocused item should not move the focus")
	}
}

func TestMenuFocusedItem(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	if !isMenu(m, itemMenu) {
		t.Fatalf("menu: %v", menuLabels(m))
	}
	if m.menu.items[0].label != "Open" {
		t.Error("Open must be the first option")
	}
}

func TestMenuEmptyAreaAlwaysFolderMenu(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclick(m, m.sideWidth()+20, listTop+15)
	if !isMenu(m, folderMenu) {
		t.Fatalf("empty area: %v", m.menu)
	}
	// ".." is also the folder menu
	m.menu = nil
	m.cursor = 0
	m = rclick(m, m.sideWidth()+6, rowY(m, 0))
	if !isMenu(m, folderMenu) {
		t.Errorf("..: %v", menuLabels(m))
	}
}

func TestMenuInTreeHasPinOption(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m = rclick(m, 3, listTop+1)
	if m.menu == nil {
		t.Fatal("expected context menu on folder tree node")
	}
	if !hasLabel(m, "Pin to sidebar") {
		t.Errorf("expected Pin option in tree menu, got %v", menuLabels(m))
	}
}

func TestMenuMarkedItemActsOnSelection(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	m.cursor = 0
	m = rclickItem(m, "alpha") // marked, but not the cursor
	if !isMenu(m, itemMenu) {
		t.Fatalf("menu: %v", menuLabels(m))
	}
	if !m.menu.items[menuIndex(m, "Rename")].disabled {
		t.Error("Rename should be disabled with several items")
	}
	m, _ = choose(t, m, "Copy")
	if m.clip == nil || len(m.clip.paths) != 2 {
		t.Errorf("copy from the menu: %+v", m.clip)
	}
}

func TestMenuPasteAndNewFile(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = rclick(m, m.sideWidth()+20, listTop+15)
	if !m.menu.items[menuIndex(m, "Paste")].disabled {
		t.Fatal("Paste should be disabled with nothing copied")
	}
	m, _ = choose(t, m, "New file")
	if m.menu != nil || m.newFile == nil {
		t.Fatal("New file should open the dialog")
	}
	m = key(m, "esc")
	// copy file.txt and paste it into beta from the menu
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	m, _ = choose(t, m, "Copy")
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m = rclick(m, m.sideWidth()+20, listTop+15)
	if m.menu.items[menuIndex(m, "Paste")].disabled {
		t.Fatal("Paste disabled with something copied")
	}
	m, cmd := choose(t, m, "Paste")
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "file.txt") < 0 {
		t.Errorf("Paste from the menu did not paste: %s", m.msg)
	}
}

func TestMenuOpen(t *testing.T) {
	f := &fakeOpen{}
	installFake(t, f)
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	m, _ = choose(t, m, "Open")
	if m.dir != filepath.Join(d, "alpha") {
		t.Fatalf("Open on a folder did not navigate: %s", m.dir)
	}
	m = m.goUp()
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	i := menuIndex(m, "Open")
	// go through Update (like a real click) so the request becomes a command
	render(m)
	m2, cmd := m.Update(clickMsg(t, m.menuItemID(i)))
	if cmd == nil || f.edPath != filepath.Join(d, "file.txt") || m2.menu != nil {
		t.Errorf("Open file: cmd=%v ed=%q", cmd != nil, f.edPath)
	}
}

func TestMenuKeyboardMouseAndClose(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	// ↓ skips separators: Open → Copy
	m = key(m, "down")
	m = key(m, "down")
	if m.menu.items[m.menu.hot].label != "Copy" {
		t.Errorf("keyboard: %q", m.menu.items[m.menu.hot].label)
	}
	// hovering highlights
	render(m)
	z := zone.Get(m.menuItemID(menuIndex(m, "Properties")))
	m, _ = m.Update(tea.MouseMsg{X: z.StartX + 2, Y: z.StartY, Action: tea.MouseActionMotion})
	if m.menu.items[m.menu.hot].label != "Properties" {
		t.Error("hover did not highlight")
	}
	// clicking outside closes it
	m, _ = m.Update(tea.MouseMsg{X: 1, Y: 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.menu != nil {
		t.Error("clicking outside did not close")
	}
	m = rclickItem(m, "file.txt")
	m = key(m, "esc")
	if m.menu != nil {
		t.Error("Esc did not close")
	}
}

func TestMenuFitsScreen(t *testing.T) {
	m := sized(New(mkTree(t)), 80, 14)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclick(m, 78, rowY(m, m.cursor)) // near the right edge
	if m.menu == nil {
		t.Fatal("no menu")
	}
	checkFits(t, zone.Scan(m.View()), 80, 14)
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Open") {
		t.Error("start of the menu is not shown")
	}
	// menu taller than the screen: scroll with the keyboard to the last item
	if !strings.Contains(v, "Properties") {
		if !strings.Contains(v, "▼") {
			t.Fatal("menu cut without a scroll indicator")
		}
		for range len(m.menu.items) {
			m = key(m, "up") // ↑ from the top goes to the last item
			if m.menu.items[m.menu.hot].label == "Properties" {
				break
			}
		}
		v = ansi.Strip(m.View())
		if !strings.Contains(v, "Properties") || !strings.Contains(v, "▲") {
			t.Errorf("scrolling did not show Properties:\n%s", v)
		}
		checkFits(t, zone.Scan(m.View()), 80, 14)
	}
}

// ---------- rename ----------

func typeText(m Model, s string) Model {
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
	return m
}

func clearInput(m Model) Model {
	for range 300 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	for range 300 {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	}
	return m
}

func TestRename(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	m, _ = choose(t, m, "Rename")
	if m.rename == nil || m.rename.input.pos != len("file") {
		t.Fatalf("cursor should be before the extension: %+v", m.rename)
	}
	m = typeText(m, "_new")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.rename != nil {
		t.Fatalf("dialog did not close: %q", m.rename.err)
	}
	if _, err := os.Stat(filepath.Join(d, "file_new.txt")); err != nil {
		t.Fatal("file not renamed")
	}
	if m.entries[m.cursor].Name != "file_new.txt" {
		t.Error("cursor is not on the renamed item")
	}
}

func TestRenameValidation(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	if m.rename == nil {
		t.Fatal("F2 did not open")
	}
	for _, bad := range []string{"beta", "a/b", "", ".."} {
		m = clearInput(m)
		m = typeText(m, bad)
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		if m.rename == nil || m.rename.err == "" {
			t.Errorf("%q should be rejected", bad)
		}
	}
	if _, err := os.Stat(filepath.Join(d, "alpha", "sub1")); err != nil {
		t.Error("alpha was changed")
	}
	// pasted text goes into the field (does not trigger "paste files")
	m = clearInput(m)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("nova\npasta"), Paste: true})
	if m.rename.input.String() != "novapasta" || m.op != nil {
		t.Errorf("paste: %q", m.rename.input.String())
	}
	m = key(m, "esc")
	if m.rename != nil {
		t.Error("Esc did not cancel")
	}
	if _, err := os.Stat(filepath.Join(d, "alpha")); err != nil {
		t.Error("cancel renamed")
	}
}

func TestRenameUpdatesClipboard(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlX)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = typeText(m, "2")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.clip == nil || m.clip.paths[0] != filepath.Join(d, "file2.txt") {
		t.Errorf("clip: %+v", m.clip)
	}
}

// ---------- properties ----------

func TestPropertiesFile(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	m, cmd := choose(t, m, "Properties")
	m = drain(m, cmd)
	v := ansi.Strip(m.View())
	for _, want := range []string{"file.txt Properties", "TXT File", "5 bytes", "Modified:", "Permissions:", "-rw-r--r-- (644)", "Read-only", "OK"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q", want)
		}
	}
	render(m)
	m = click(t, m, m.propsOKID())
	if m.props != nil {
		t.Error("OK did not close")
	}
}

func TestPropertiesFolderAndMultiple(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "alpha")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true}) // Alt+Enter
	if m.props == nil {
		t.Fatal("Alt+Enter did not open")
	}
	m = drain(m, cmd)
	if v := ansi.Strip(m.View()); !strings.Contains(v, "File folder") || !strings.Contains(v, "0 files, 2 folders") {
		t.Errorf("folder: %s", v)
	}
	m = key(m, "esc")
	// multiple selection
	m = key(m, " ") // alpha
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	m, cmd = choose(t, m, "Properties")
	m = drain(m, cmd)
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "2 items selected") || !strings.Contains(v, "Multiple types") || !strings.Contains(v, "5 bytes") {
		t.Errorf("multiple: %s", v)
	}
}

func TestPropertiesCloseCancelsSum(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 40)
	m.cursor = IndexOf(m.entries, "alpha")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m = key(m, "esc")
	// a late result for the closed window is discarded
	m = drain(m, cmd)
	if m.props != nil {
		t.Error("window reopened with a late result")
	}
}

func TestDialogsSanitizeNames(t *testing.T) {
	d := t.TempDir()
	evil := "x\x1b]0;hack\x07y.txt"
	if err := os.WriteFile(filepath.Join(d, evil), []byte("1"), 0o644); err != nil {
		t.Skip(err)
	}
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, evil)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if strings.Contains(m.View(), "\x1b]0;") {
		t.Error("properties leaked a sequence")
	}
	m = key(m, "esc")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	if strings.Contains(m.View(), "\x1b]0;") {
		t.Error("rename leaked a sequence")
	}
	// confirming without changes does not touch the oddly named file
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if _, err := os.Stat(filepath.Join(d, evil)); err != nil {
		t.Error("original name changed")
	}
}
