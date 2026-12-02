package explorer

// QA — windows: context menu with every group, stacked modals, small
// terminals and names with accents/spaces/control characters.

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/opener"
)

// qaView: the screen as the app shows it (without the zone markers).
func qaView(m Model) string { return zone.Scan(m.View()) }

func qaWSL(t *testing.T) *fakeSys {
	t.Helper()
	return installSys(t, opener.DetectWith(envFor(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "wt.exe", "explorer.exe", "code")))
}

func qaZip(t *testing.T, p string) {
	t.Helper()
	f, err := os.Create(p)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, _ := zw.Create("inside.txt")
	_, _ = w.Write([]byte("hi"))
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
}

// qaMenuShape: labels with "|" for separators and "(x)" for disabled items.
func qaMenuShape(m Model) string {
	var b []string
	for _, it := range m.menu.items {
		switch {
		case it.sep:
			b = append(b, "|")
		case it.disabled:
			b = append(b, it.label+"(x)")
		default:
			b = append(b, it.label)
		}
	}
	return strings.Join(b, ",")
}

func qaCheckSeps(t *testing.T, m Model) {
	t.Helper()
	its := m.menu.items
	if len(its) == 0 || its[0].sep || its[len(its)-1].sep {
		t.Errorf("separator at an edge: %s", qaMenuShape(m))
	}
	for i := 1; i < len(its); i++ {
		if its[i].sep && its[i-1].sep {
			t.Errorf("consecutive separators: %s", qaMenuShape(m))
		}
	}
}

// ---------- context menu with every group ----------

func TestQAFolderMenuFullOrder(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.menu = m.folderMenu(10, 10)
	want := "New file,New folder,|,Paste(x),|,Pin this folder,|,Open terminal here,Open in Windows Explorer,Open in VS Code,Copy path,Copy Windows path"
	if got := qaMenuShape(m); got != want {
		t.Errorf("folder menu:\n got %s\nwant %s", got, want)
	}
	qaCheckSeps(t, m)

	// after trashing something and copying: Paste enabled + Undo
	m.menu = nil
	m = qaTrash(t, m, "file.txt")
	m.cursor = IndexOf(m.entries, "beta")
	m, _ = qaKey(m, tea.KeyCtrlC)
	m.menu = m.folderMenu(10, 10)
	want = "New file,New folder,|,Paste,Undo Delete,|,Pin this folder,|,Open terminal here,Open in Windows Explorer,Open in VS Code,Copy path,Copy Windows path"
	if got := qaMenuShape(m); got != want {
		t.Errorf("folder menu with journal:\n got %s\nwant %s", got, want)
	}
	// Undo from the menu works like Ctrl+Z
	m, cmd := choose(t, m, "Undo Delete")
	m = drain(m, cmd)
	if !qaExists(filepath.Join(d, "file.txt")) {
		t.Errorf("undo from the menu: %q", m.msg)
	}
}

func TestQAItemMenuFullOrder(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "package ç.zip"))
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "package ç.zip")
	m.menu = m.itemMenu(m.cursor, 10, 10)
	want := "Open,|,Copy,Cut,|,Move to Trash,Delete permanently,Rename,|," +
		"Open terminal here,Open in Windows Explorer,Open in VS Code,Copy path,Copy Windows path,|," +
		`Compress to ZIP file,Extract here,Extract to "package ç/",|,Properties`
	if got := qaMenuShape(m); got != want {
		t.Errorf("item menu:\n got %s\nwant %s", got, want)
	}
	qaCheckSeps(t, m)

	// multiple selection: Rename disabled, no Extract
	m.menu = nil
	m = m.markAll()
	m.cursor = IndexOf(m.entries, "package ç.zip")
	m.menu = m.itemMenu(m.cursor, 10, 10)
	if got := qaMenuShape(m); !strings.Contains(got, "Rename(x)") || strings.Contains(got, "Extract") {
		t.Errorf("menu with several items: %s", got)
	}
	qaCheckSeps(t, m)
}

// With a compression and a paste in progress: Compress/Extract/Paste/Undo
// are disabled; the keyboard skips disabled items and separators.
func TestQAMenuDisabledDuringTasks(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "z.zip"))
	writeSized(t, filepath.Join(d, "big", "a.bin"), 4<<20)
	m := sized(New(d), 120, 30)
	m = qaTrash(t, m, "file.txt") // journal with 1 action
	m.cursor = IndexOf(m.entries, "big")
	m.menu = m.itemMenu(m.cursor, 10, 10)
	m, acmd := choose(t, m, "Compress to ZIP file")
	m.cursor = IndexOf(m.entries, "big")
	m, _ = qaKey(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, pcmd := qaKey(m, tea.KeyCtrlV)
	if m.op == nil || !m.archBusy() {
		t.Fatal("tasks did not start")
	}
	m.menu = m.folderMenu(10, 10)
	if got := qaMenuShape(m); !strings.Contains(got, "Paste(x)") || !strings.Contains(got, "Undo Delete(x)") {
		t.Errorf("folder menu during paste: %s", got)
	}
	m.menu = nil
	m = m.navigate(d, "", false)
	m.cursor = IndexOf(m.entries, "z.zip")
	m.menu = m.itemMenu(m.cursor, 10, 10)
	got := qaMenuShape(m)
	for _, l := range []string{"Compress to ZIP file(x)", "Extract here(x)", `Extract to "z/"(x)`} {
		if !strings.Contains(got, l) {
			t.Errorf("missing %s in %s", l, got)
		}
	}
	// walking with ↓ never stops on a separator/disabled item
	for range len(m.menu.items) * 2 {
		m = key(m, "down")
		if !m.menu.selectable(m.menu.hot) {
			t.Fatalf("↓ stopped on an unselectable item %d: %s", m.menu.hot, qaMenuShape(m))
		}
	}
	m.menu = nil
	m = runOp(t, m, acmd)
	_ = runOp(t, m, pcmd)
}

// The menu scrolls with ▲/▼ on a small screen: the highlighted item is always
// visible and the screen never overflows.
func TestQAMenuScrollSmallScreen(t *testing.T) {
	// Linux without a GUI: short labels (the menu with the WSL labels overflows
	// the width — former BUG QA-5, covered in TestQAFormerOverflowWindowsFit).
	// Widths >= 45: the item menu is 43-45 columns even with short labels.
	installSys(t, opener.DetectWith(envFor(false, nil)))
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "z.zip"))
	for _, sz := range [][2]int{{60, 10}, {50, 8}, {46, 6}, {46, 5}} {
		w, h := sz[0], sz[1]
		m := sized(New(d), w, h)
		m.cursor = IndexOf(m.entries, "z.zip")
		m.menu = m.itemMenu(m.cursor, w/2, 2)
		v := qaView(m)
		checkFits(t, v, w, h)
		if !strings.Contains(ansi.Strip(v), "▼") {
			t.Errorf("%dx%d: menu without ▼:\n%s", w, h, ansi.Strip(v))
		}
		visited := map[string]bool{}
		for range len(m.menu.items) + 2 {
			m = key(m, "down")
			if m.menu == nil {
				t.Fatalf("%dx%d: ↓ closed the menu", w, h)
			}
			lbl := m.menu.items[m.menu.hot].label
			visited[lbl] = true
			v = qaView(m)
			checkFits(t, v, w, h)
			short := ansi.Strip(v)
			if !strings.Contains(short, lbl[:min(len(lbl), 6)]) {
				t.Errorf("%dx%d: highlight %q outside the visible area:\n%s", w, h, lbl, short)
			}
		}
		if !visited["Properties"] || !visited["Open"] {
			t.Errorf("%dx%d: did not visit everything: %v", w, h, visited)
		}
		// Enter on the highlighted item runs it (Properties is at the end)
		for m.menu.items[m.menu.hot].label != "Properties" {
			m = key(m, "down")
		}
		m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		m = drain(m, cmd)
		if m.props == nil {
			t.Errorf("%dx%d: Properties from the scrolled menu did not open", w, h)
		}
		checkFits(t, qaView(m), w, h)
	}
}

// Mouse scrolling: clicking ▼ and the wheel.
func TestQAMenuScrollMouse(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "z.zip"))
	m := sized(New(d), 60, 12)
	m.cursor = IndexOf(m.entries, "z.zip")
	render(m)
	m = rclickItem(m, "z.zip")
	if m.menu == nil {
		t.Fatal("menu did not open")
	}
	render(m)
	m = click(t, m, m.menuDownID())
	if m.menu == nil || m.menu.top == 0 {
		t.Fatalf("▼ did not scroll: %+v", m.menu)
	}
	top := m.menu.top
	render(m)
	m = click(t, m, m.menuUpID())
	if m.menu == nil || m.menu.top >= top {
		t.Errorf("▲ did not scroll: top %d → %+v", top, m.menu)
	}
}

// ---------- stacked modals ----------

func TestQAHelpAndMenu(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	render(m)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = qaKey(m, tea.KeyF1)
	m = rclickItem(m, "alpha")
	if m.menu != nil {
		t.Error("right click with help open opened the menu underneath")
	}
	m, _ = qaKey(m, tea.KeyEsc)
	if m.helpOpen {
		t.Fatal("Esc did not close help")
	}
	// menu open + F1: the menu keeps the keyboard; Esc closes the menu
	render(m)
	m = rclickItem(m, "alpha")
	m, _ = qaKey(m, tea.KeyF1)
	if m.menu == nil {
		t.Fatal("F1 closed the menu")
	}
	if m.helpOpen {
		t.Error("F1 opened help over the menu (two modals)")
	}
	m, _ = qaKey(m, tea.KeyEsc)
	if m.menu != nil {
		t.Error("Esc did not close the menu")
	}
}

func TestQAConflictIgnoresOtherKeysAndMouse(t *testing.T) {
	d, m := qaConflict(t)
	render(m)
	for _, k := range []tea.KeyType{tea.KeyF1, tea.KeyCtrlZ, tea.KeyDelete, tea.KeyF7, tea.KeyCtrlL, tea.KeyF2} {
		m, _ = qaKey(m, k)
	}
	m = altKey(m, tea.KeyLeft)
	m = rclick(m, m.sideWidth()+6, rowY(m, 0))
	if _, ok := m.modal.(conflictModal); !ok {
		t.Fatal("the conflict dialog closed on another key")
	}
	if m.helpOpen || m.menu != nil || m.nav.addr != nil || m.newFile != nil || m.rename != nil || m.dir != filepath.Join(d, "beta") {
		t.Errorf("key/mouse leaked under the conflict dialog: help=%v menu=%v addr=%v dir=%s",
			m.helpOpen, m.menu != nil, m.nav.addr != nil, m.dir)
	}
	// Ctrl+Q quits even with the dialog open
	_, cmd := qaKey(m, tea.KeyCtrlQ)
	if cmd == nil {
		t.Fatal("Ctrl+Q did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+Q did not produce QuitMsg")
	}
}

func TestQADialogsDoNotLeakShortcuts(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = qaTrash(t, m, "file.txt") // journal with 1 action
	m.cursor = IndexOf(m.entries, "alpha")
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m = m.navigate(d, "beta", false)

	// Rename open: Alt+← does not navigate, Ctrl+Z does not undo
	m, _ = qaKey(m, tea.KeyF2)
	if m.rename == nil {
		t.Fatal("F2")
	}
	m = altKey(m, tea.KeyLeft)
	m, _ = qaKey(m, tea.KeyCtrlZ)
	if m.dir != d || len(m.ops.journal) != 1 || m.rename == nil {
		t.Errorf("shortcut leaked from Rename: dir=%s journal=%d", m.dir, len(m.ops.journal))
	}
	m, _ = qaKey(m, tea.KeyEsc)

	// New folder open: Ctrl+Z / Delete do nothing
	m, _ = qaKey(m, tea.KeyF7)
	m, _ = qaKey(m, tea.KeyCtrlZ)
	m.cursor = IndexOf(m.entries, "beta")
	m, _ = qaKey(m, tea.KeyDelete)
	if len(m.ops.journal) != 1 || !qaExists(filepath.Join(d, "beta")) {
		t.Errorf("shortcut leaked from New folder: journal=%d", len(m.ops.journal))
	}
	m, _ = qaKey(m, tea.KeyEsc)
	if m.newFile != nil {
		t.Fatal("Esc did not close New folder")
	}

	// Delete permanently (question): Ctrl+Z and Delete do nothing; Esc = No
	m.cursor = IndexOf(m.entries, "beta")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyInsert, Alt: true})
	if m.confirm == nil {
		t.Fatal("Shift+Del did not ask")
	}
	m, _ = qaKey(m, tea.KeyCtrlZ)
	m, _ = qaKey(m, tea.KeyDelete)
	m, _ = qaKey(m, tea.KeyEsc)
	if m.confirm != nil || !qaExists(filepath.Join(d, "beta")) || len(m.ops.journal) != 1 {
		t.Errorf("question: confirm=%v journal=%d", m.confirm != nil, len(m.ops.journal))
	}

	// Properties (with grid): Delete/F2/Ctrl+Z do nothing
	m = openPropsOn(t, m, "beta")
	m, _ = qaKey(m, tea.KeyDelete)
	m, _ = qaKey(m, tea.KeyF2)
	m, _ = qaKey(m, tea.KeyCtrlZ)
	if m.props == nil || m.rename != nil || len(m.ops.journal) != 1 || !qaExists(filepath.Join(d, "beta")) {
		t.Errorf("shortcut leaked from Properties")
	}
}

// Address bar open + mouse side buttons: the address bar must close (or the
// navigation must not happen) — never navigate and leave the old text in the field.
func TestQAAddressOpenAndMouseBackButton(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, _ = qaKey(m, tea.KeyCtrlL)
	m, _ = m.Update(tea.MouseMsg{X: 50, Y: 10, Button: tea.MouseButtonBackward, Action: tea.MouseActionPress})
	if m.nav.addr != nil && m.dir != filepath.Join(d, "beta") {
		t.Errorf("field open with %q, but the folder is %s", m.nav.addr.input.String(), m.dir)
	}
}

// Address open + right click on an item: the field closes and the menu opens.
func TestQAAddressOpenAndRightClick(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = qaKey(m, tea.KeyCtrlL)
	render(m)
	y := rowY(m, m.cursor)
	m, _ = m.Update(tea.MouseMsg{X: m.sideWidth() + 6, Y: y, Button: tea.MouseButtonRight, Action: tea.MouseActionPress})
	m = rclick(m, m.sideWidth()+6, y)
	if m.nav.addr != nil || m.menu == nil {
		t.Errorf("addr=%v menu=%v", m.nav.addr != nil, m.menu != nil)
	}
}

// ---------- small terminals with every window ----------

func qaWindows(t *testing.T, d string) map[string]func(Model) Model {
	t.Helper()
	return map[string]func(Model) Model{
		"list": func(m Model) Model { return m },
		"help": func(m Model) Model { m.helpOpen = true; return m },
		"folder menu": func(m Model) Model {
			m.menu = m.folderMenu(m.layoutW()-2, m.layoutH()-2)
			return m
		},
		"item menu": func(m Model) Model {
			m.cursor = IndexOf(m.entries, "z ç.zip")
			m.menu = m.itemMenu(m.cursor, 0, 0)
			return m
		},
		"rename":     func(m Model) Model { return m.openRename(filepath.Join(d, "z ç.zip")) },
		"new":        func(m Model) Model { return m.openNewFile() },
		"new folder": func(m Model) Model { return m.openNewFolder() },
		"new .x": func(m Model) Model {
			m = m.openNewFile()
			m = typeText(m, "a.md")
			m, _ = qaKey(m, tea.KeyEnter)
			return m
		},
		"delete":   func(m Model) Model { return m.askDelete([]string{filepath.Join(d, "alpha")}) },
		"delete 3": func(m Model) Model { return m.askDelete([]string{d + "/a", d + "/b", d + "/c"}) },
		"conflict": func(m Model) Model {
			m.modal = newConflictModal(fileops.Copy, []string{"/x/a", "/x/b"}, d, []string{"a", "b"})
			return m
		},
		"props perm":   func(m Model) Model { m, _ = m.openProps([]string{filepath.Join(d, "file.txt")}); return m },
		"props folder": func(m Model) Model { m, _ = m.openProps([]string{filepath.Join(d, "alpha")}); return m },
		"props multiple": func(m Model) Model {
			m, _ = m.openProps([]string{filepath.Join(d, "alpha"), filepath.Join(d, "file.txt")})
			return m
		},
		"address": func(m Model) Model { return m.openAddr() },
		"search":  func(m Model) Model { m = m.focusSearch(); return typeText(m, "alp") },
		"drag": func(m Model) Model {
			x := m.sideWidth() + 2
			m = mouse(m, x, listTop, tea.MouseActionPress, false)
			m = mouse(m, x+4, listTop+2, tea.MouseActionMotion, false)
			return m
		},
	}
}

// qaOverflow: windows that used to be wider than the terminal (bugs QA-5/6/7,
// now fixed); TestQAFormerOverflowWindowsFit keeps them as regressions.
var qaOverflow = map[string]string{
	"item menu 40x10": "QA-5", "item menu 30x8": "QA-5", "item menu 20x5": "QA-5", "item menu 25x40": "QA-5",
	"folder menu 40x10": "QA-5", "folder menu 30x8": "QA-5", "folder menu 20x5": "QA-5", "folder menu 25x40": "QA-5",
	"props perm 40x10": "QA-6", "props perm 30x8": "QA-6", "props perm 20x5": "QA-6", "props perm 25x40": "QA-6",
	"props folder 40x10": "QA-6", "props folder 30x8": "QA-6", "props folder 20x5": "QA-6", "props folder 25x40": "QA-6",
	"delete 30x8": "QA-7", "delete 20x5": "QA-7", "delete 25x40": "QA-7",
	"delete 3 30x8": "QA-7", "delete 3 20x5": "QA-7", "delete 3 25x40": "QA-7",
	"rename 20x5": "QA-7", "rename 25x40": "QA-7", "help 25x40": "QA-7",
	"new 20x5": "QA-7", "new .x 20x5": "QA-7", "new folder 20x5": "QA-7",
	"props multiple 20x5": "QA-7", "props multiple 25x40": "QA-7",
}

var qaWindowSizes = [][2]int{{40, 10}, {30, 8}, {20, 5}, {80, 24}, {25, 40}}

// qaWinFits checks the screen of a window (reports an error on any problem).
func qaWinFits(t *testing.T, label string, m Model, w, h int) {
	t.Helper()
	defer func() {
		if r := recover(); r != nil {
			t.Errorf("%s: panic %v", label, r)
		}
	}()
	v := qaView(m)
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("%s: %d lines", label, len(lines))
	}
	for i, l := range lines {
		if lw := ansi.StringWidth(l); lw > w {
			t.Errorf("%s: line %d with width %d: %q", label, i, lw, ansi.Strip(l))
			break
		}
	}
}

// Every window in several sizes (the ones known to overflow are in the bug
// test below).
func TestQASmallTerminalsAllWindows(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "z ç.zip"))
	for name, open := range qaWindows(t, d) {
		for _, sz := range qaWindowSizes {
			w, h := sz[0], sz[1]
			label := name + " " + strconv.Itoa(w) + "x" + strconv.Itoa(h)
			if qaOverflow[label] != "" {
				continue
			}
			qaWinFits(t, label, open(sized(New(d), w, h)), w, h)
		}
	}
}

func TestQAFormerOverflowWindowsFit(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	qaZip(t, filepath.Join(d, "z ç.zip"))
	for name, open := range qaWindows(t, d) {
		for _, sz := range qaWindowSizes {
			w, h := sz[0], sz[1]
			label := name + " " + strconv.Itoa(w) + "x" + strconv.Itoa(h)
			if bug := qaOverflow[label]; bug != "" {
				qaWinFits(t, bug+" "+label, open(sized(New(d), w, h)), w, h)
			}
		}
	}
}

// At 20x5 the OK/Cancel buttons of the windows must stay reachable by keyboard
// (Enter/Esc), even if they are not shown.
func TestQAMinimalScreenKeyboardCloses(t *testing.T) {
	d := mkTree(t)
	for name, open := range qaWindows(t, d) {
		if name == "list" || name == "drag" || name == "item menu" {
			continue
		}
		m := open(sized(New(d), 20, 5))
		for range 3 {
			m, _ = qaKey(m, tea.KeyEsc)
		}
		if m.menu != nil || m.rename != nil || m.newFile != nil || m.confirm != nil || m.modal != nil ||
			m.props != nil || m.nav.addr != nil || m.helpOpen || (m.search != nil && m.search.focused) {
			t.Errorf("%s: Esc did not close at 20x5", name)
		}
	}
}

// ---------- names with accents / spaces / control characters ----------

// qaBadName: accents, spaces, escape sequence, BEL, TAB, newline and RLO
// (reverses the text), all in a file name that is valid on Linux.
const qaBadName = "relatório final \x1b[2J\a\tline\nnew‮x.zip"
const qaBadDir = "folder ção \x1b]0;título\a\r"

func qaNoControl(t *testing.T, what, v string, h int) {
	t.Helper()
	for _, bad := range []string{"\x1b[2J", "\x1b]0", "\a", "\t", "\r", "‮"} {
		if strings.Contains(v, bad) {
			t.Errorf("%s: control character %q reached the screen", what, bad)
		}
	}
	if n := len(strings.Split(v, "\n")); n > h {
		t.Errorf("%s: %d lines (> %d): the newline in the name leaked", what, n, h)
	}
}

func TestQAOddNamesInAllWindows(t *testing.T) {
	qaWSL(t)
	d := mkTree(t)
	bad := filepath.Join(d, qaBadName)
	qaZip(t, bad)
	if err := os.Mkdir(filepath.Join(d, qaBadDir), 0o755); err != nil {
		t.Fatal(err)
	}
	W, H := 100, 30
	m := sized(New(d), W, H)
	i := IndexOf(m.entries, qaBadName)
	if i < 0 {
		t.Fatalf("odd file not listed: %v", listNames(m))
	}
	m.cursor = i
	qaNoControl(t, "list", qaView(m), H)

	views := map[string]Model{}
	mm := m
	mm.menu = mm.itemMenu(i, 5, 5)
	views["item menu"] = mm
	views["rename"] = m.openRename(bad)
	views["delete"] = m.askDelete([]string{bad})
	mm = m
	mm.modal = newConflictModal(fileops.Copy, []string{bad}, filepath.Join(d, qaBadDir), []string{qaBadName})
	views["conflict"] = mm
	mm, _ = m.openProps([]string{bad})
	views["props"] = mm
	mm, _ = m.openProps([]string{filepath.Join(d, qaBadDir)})
	views["props folder"] = drain(mm, nil)
	in := m.navigate(filepath.Join(d, qaBadDir), "", false)
	views["inside the folder"] = in
	views["address"] = in.openAddr()
	views["new folder inside"] = in.openNewFolder()
	in2 := in
	in2.menu = in2.folderMenu(5, 5)
	views["folder menu inside"] = in2
	for name, v := range views {
		qaNoControl(t, name, qaView(v), H)
	}

	// footer messages with the name: rename, trash, undo, compress
	m2 := qaRename(t, m, qaBadName, "new\x1b[2J name.zip") // the field drops the ESC
	qaNoControl(t, "rename msg", qaView(m2), H)
	if !qaExists(filepath.Join(d, "new[2J name.zip")) {
		t.Errorf("rename with a typed ESC: %v", listNames(m2))
	}
	m2 = ctrlZ(m2)
	qaNoControl(t, "undo msg", qaView(m2), H)
	m2 = qaTrash(t, m2, qaBadName)
	qaNoControl(t, "trash msg", qaView(m2), H)
	m2 = ctrlZ(m2)
	if !qaExists(bad) {
		t.Fatalf("restore from the Trash with an odd name: %q", m2.msg)
	}
	m2.cursor = IndexOf(m2.entries, qaBadName)
	m2.menu = m2.itemMenu(m2.cursor, 5, 5)
	m2, cmd := choose(t, m2, "Compress to ZIP file")
	qaNoControl(t, "compressing msg", qaView(m2), H)
	m2 = runOp(t, m2, cmd)
	qaNoControl(t, "compressed msg", qaView(m2), H)
	m2.cursor = IndexOf(m2.entries, qaBadName)
	m2.menu = m2.itemMenu(m2.cursor, 5, 5)
	var lbl string
	for _, it := range m2.menu.items {
		if strings.HasPrefix(it.label, "Extract to") {
			lbl = it.label
		}
	}
	m2, cmd = choose(t, m2, lbl)
	m2 = runOp(t, m2, cmd)
	qaNoControl(t, "extracted msg", qaView(m2), H)
	if m2.msgErr {
		t.Errorf("extract with an odd name: %q", m2.msg)
	}

	// open a terminal in the folder with control characters: refused for safety
	// (wt.exe / cmd.exe), without leaking anything to the screen
	f := qaWSL(t)
	in.menu = in.folderMenu(5, 5)
	in, cmd = choose(t, in, "Open terminal here")
	in = drain(in, cmd)
	qaNoControl(t, "terminal msg", qaView(in), H)
	for _, l := range f.started {
		for _, a := range l.Args {
			if strings.ContainsAny(a, "\a\r\x1b") {
				t.Errorf("path with control characters reached wt/cmd: %q", l.Args)
			}
		}
	}
	// accents and spaces: the path arrives intact
	acc := filepath.Join(d, "folder ção x")
	if err := os.Mkdir(acc, 0o755); err != nil {
		t.Fatal(err)
	}
	f = qaWSL(t)
	ac := sized(New(acc), W, H)
	ac.menu = ac.folderMenu(5, 5)
	ac, cmd = choose(t, ac, "Open terminal here")
	drain(ac, cmd)
	if len(f.started) != 1 || f.started[0].Args[len(f.started[0].Args)-1] != acc {
		t.Errorf("terminal with accents: %+v", f.started)
	}
}

// The address bar shows "?" instead of the control character, but Enter
// without editing still goes to the real folder (the inner text is unchanged).
func TestQAAddressWithOddFolderName(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "folder ção \x1b]0;x\a middle")
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	m := sized(New(p), 100, 30)
	m, _ = qaKey(m, tea.KeyCtrlL)
	qaNoControl(t, "address", qaView(m), 30)
	m, _ = qaKey(m, tea.KeyEnter)
	if m.dir != p || m.msgErr {
		t.Errorf("Enter in the address of the odd folder: dir=%q msg=%q", m.dir, m.msg)
	}
	// Tab completes names with spaces and accents
	m, _ = qaKey(m, tea.KeyCtrlL)
	m = clearInput(m)
	m = typeText(m, d+"/folder ç")
	m, _ = qaKey(m, tea.KeyTab)
	if got := m.nav.addr.input.String(); got != p+"/" {
		t.Errorf("Tab: %q", got)
	}
}

// Folder whose name ends with a space (valid on Linux): Ctrl+L + Enter
// (without editing) should stay in the same folder.
func TestQAAddressFolderEndsWithSpace(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "folder ")
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	m := sized(New(p), 100, 30)
	m, _ = qaKey(m, tea.KeyCtrlL)
	m, _ = qaKey(m, tea.KeyEnter)
	if m.dir != p || m.msgErr || m.nav.addr != nil {
		t.Errorf("dir=%q msg=%q", m.dir, m.msg)
	}
}

// Type-ahead with accents: "acao" finds "Ação.txt" and "ç" finds "Çedilha".
func TestQATypeAheadAccents(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"Ação.txt", "Çedilha.txt", "zeta.txt"} {
		qaWrite(t, filepath.Join(d, n), "x")
	}
	m := sized(New(d), 100, 30)
	m = key(m, "z")
	m.nav.ta = ""
	m = key(m, "acao")
	if cursorName(m) != "Ação.txt" {
		t.Errorf("acao → %q", cursorName(m))
	}
	m.nav.ta = ""
	m = key(m, "ç")
	if cursorName(m) != "Çedilha.txt" {
		t.Errorf("ç → %q", cursorName(m))
	}
}
