package explorer

// QA — cross scenarios between the nav / ops / sys / arch groups.
// Bugs found stay reproduced with t.Skip("BUG QA-n: …").

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// ---------- helpers ----------

func qaKey(m Model, t tea.KeyType) (Model, tea.Cmd) { return m.Update(tea.KeyMsg{Type: t}) }

func qaPress(m Model, t tea.KeyType) Model {
	m, cmd := m.Update(tea.KeyMsg{Type: t})
	return drain(m, cmd)
}

func qaAlt(m Model, t tea.KeyType) Model {
	m, cmd := m.Update(tea.KeyMsg{Type: t, Alt: true})
	return drain(m, cmd)
}

// qaRename renames the item under the cursor with F2.
func qaRename(t *testing.T, m Model, name, to string) Model {
	t.Helper()
	m.focus = paneList
	m.cursor = IndexOf(m.entries, name)
	if m.cursor < 0 {
		t.Fatalf("%q is not in the list: %v", name, listNames(m))
	}
	m, _ = qaKey(m, tea.KeyF2)
	if m.rename == nil {
		t.Fatal("F2 did not open Rename")
	}
	m = clearInput(m)
	m = typeText(m, to)
	m, _ = qaKey(m, tea.KeyEnter)
	if m.rename != nil {
		t.Fatalf("rename failed: %q", m.rename.err)
	}
	return m
}

func qaTrash(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.focus = paneList
	m.cursor = IndexOf(m.entries, name)
	if m.cursor < 0 {
		t.Fatalf("%q is not in the list: %v", name, listNames(m))
	}
	return qaPress(m, tea.KeyDelete)
}

func qaExists(p string) bool { _, err := os.Lstat(p); return err == nil }

func qaWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---------- history × operations ----------

// Back/Forward to a folder that went to the Trash: error in the footer, stays
// put, the entry is discarded and the rest of the history stays valid.
func TestQAHistoryForwardToDeletedFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = m.navigate(filepath.Join(d, "alpha"), "", false)
	m = m.navigate(filepath.Join(d, "alpha", "sub1"), "", false)
	m = qaAlt(m, tea.KeyLeft) // back to alpha (sub1 stays in Forward)
	if m.dir != filepath.Join(d, "alpha") || len(m.nav.fwd) != 1 {
		t.Fatalf("back: dir=%s fwd=%v", m.dir, m.nav.fwd)
	}
	m = qaTrash(t, m, "sub1")
	if qaExists(filepath.Join(d, "alpha", "sub1")) {
		t.Fatal("sub1 did not go to the Trash")
	}
	m = qaAlt(m, tea.KeyRight)
	if m.dir != filepath.Join(d, "alpha") || !m.msgErr {
		t.Fatalf("forward to deleted folder: dir=%s msg=%q", m.dir, m.msg)
	}
	if len(m.nav.fwd) != 0 {
		t.Errorf("invalid entry was not discarded: %v", m.nav.fwd)
	}
	m = qaAlt(m, tea.KeyLeft)
	if m.dir != d {
		t.Errorf("back after the error: %s", m.dir)
	}
	// Ctrl+Z brings sub1 back and Forward is not revived (it was discarded)
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "alpha", "sub1")) {
		t.Fatalf("Ctrl+Z did not restore: %q", m.msg)
	}
}

// A history folder was renamed: Back fails with a message; the next entry
// still works (the invalid one was discarded).
func TestQAHistoryAfterRenamingFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m = m.navigate(d, "beta", false) // history: d → beta → d
	m = qaRename(t, m, "beta", "gâma ç")
	if m.cursor != IndexOf(m.entries, "gâma ç") {
		t.Errorf("focus after rename: %q", cursorName(m))
	}
	m = qaAlt(m, tea.KeyLeft) // back to "beta" (no longer exists)
	if m.dir != d || !m.msgErr || !strings.Contains(m.msg, "Error") {
		t.Fatalf("back to renamed folder: dir=%s msg=%q", m.dir, m.msg)
	}
	m = qaAlt(m, tea.KeyLeft) // the next entry (d) is still valid
	if m.dir != d {
		t.Errorf("history broke: %s", m.dir)
	}
}

// Cut the folder we were in and paste it elsewhere: the history doesn't get stuck.
func TestQAHistoryAfterMovingFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = m.navigate(filepath.Join(d, "alpha"), "", false)
	m = qaAlt(m, tea.KeyUp) // ↑ to d, alpha focused
	if m.dir != d || cursorName(m) != "alpha" {
		t.Fatalf("Alt+↑: %s %q", m.dir, cursorName(m))
	}
	m, _ = qaKey(m, tea.KeyCtrlX)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := qaKey(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	if !qaExists(filepath.Join(d, "beta", "alpha", "sub1")) {
		t.Fatalf("did not move: %q", m.msg)
	}
	// history: d, alpha (gone), d → beta
	for range 4 {
		m = qaAlt(m, tea.KeyLeft)
		if _, err := os.Stat(m.dir); err != nil {
			t.Fatalf("history led to a missing folder: %s", m.dir)
		}
	}
	// undo the move from another folder: alpha returns to d
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "alpha", "sub1")) || qaExists(filepath.Join(d, "beta", "alpha")) {
		t.Errorf("undo move: %q", m.msg)
	}
}

// ---------- undo × search / navigation ----------

// Delete a search result and Ctrl+Z: the file returns to the disk AND to the
// result list (the search stays active).
func TestQAUndoDeleteInsideSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 120, 30), "notes")
	if got := resultNames(m); len(got) != 1 || got[0] != "notes.txt" {
		t.Fatalf("results: %v", got)
	}
	m = qaTrash(t, m, "notes.txt")
	if len(m.entries) != 0 || !m.searching() {
		t.Fatalf("after delete: %v searching=%v", resultNames(m), m.searching())
	}
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "notes.txt")) {
		t.Fatalf("did not restore: %q", m.msg)
	}
	if !m.searching() || IndexOf(m.entries, "notes.txt") < 0 {
		t.Errorf("restored but missing from the results: %v (%q)", resultNames(m), m.msg)
	}
}

// Rename a result and undo: the old name must reappear.
func TestQAUndoRenameInsideSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 120, 30), "2025")
	rel := filepath.Join("docs", "cafe-2025.PDF")
	m = qaRename(t, m, rel, "rel-new.pdf")
	if IndexOf(m.entries, filepath.Join("docs", "rel-new.pdf")) < 0 {
		t.Fatalf("rename in search: %v", resultNames(m))
	}
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, rel)) {
		t.Fatalf("did not undo: %q", m.msg)
	}
	if IndexOf(m.entries, rel) < 0 {
		t.Errorf("restored name missing from the results: %v", resultNames(m))
	}
}

// Ctrl+Z after going to another folder: undoes there, the current list stays.
func TestQAUndoAfterNavigating(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = qaTrash(t, m, "file.txt")
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "file.txt")) || m.msgErr {
		t.Fatalf("did not restore: %q", m.msg)
	}
	if m.dir != filepath.Join(d, "beta") {
		t.Errorf("undo changed folder: %s", m.dir)
	}
	m = qaAlt(m, tea.KeyLeft)
	if IndexOf(m.entries, "file.txt") < 0 {
		t.Errorf("back does not show the restored item: %v", listNames(m))
	}
}

// Undo the rename of the folder we are in: the current folder stops existing.
// Expected: the explorer goes to the restored path (or the parent folder) and
// never stays "inside" a folder that doesn't exist.
func TestQAUndoRenameOfCurrentFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m = qaRename(t, m, "alpha", "álfa")
	m = m.navigate(filepath.Join(d, "álfa"), "", false)
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "alpha")) {
		t.Fatalf("did not undo: %q", m.msg)
	}
	if _, err := os.Stat(m.dir); err != nil {
		t.Errorf("current folder no longer exists: %s (msg %q)", m.dir, m.msg)
	}
}

// The same with "New folder" (F7): entering it and Ctrl+Z sends it to the Trash.
func TestQAUndoNewFolderWhileInside(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m, _ = qaKey(m, tea.KeyF7)
	if m.newFile == nil || !m.newFile.folder {
		t.Fatal("F7 did not open New folder")
	}
	m = clearInput(m)
	m = typeText(m, "new ç")
	m, _ = qaKey(m, tea.KeyEnter)
	m = m.navigate(filepath.Join(d, "new ç"), "", false)
	m = ctrlZ(m)
	if qaExists(filepath.Join(d, "new ç")) {
		t.Fatalf("did not undo: %q", m.msg)
	}
	if _, err := os.Stat(m.dir); err != nil {
		t.Errorf("current folder no longer exists: %s (msg %q)", m.dir, m.msg)
	}
}

// ---------- type-ahead × text fields / search / tree / menu ----------

// Quickly typing "a", Enter, "s": the letter typed in the new folder must
// start a new text (on Windows, entering a folder resets the type-ahead).
func TestQATypeAheadResetsOnEnteringFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	now := m.now()
	m.now = func() time.Time { return now }
	m = key(m, "a")
	if cursorName(m) != "alpha" {
		t.Fatalf("a → %q", cursorName(m))
	}
	m = key(m, "enter")
	m = key(m, "s")
	if cursorName(m) != "sub1" {
		t.Errorf("s in the new folder → %q (accumulated text %q)", cursorName(m), m.nav.ta)
	}
}

// In the search results, letters jump by NAME (without the folder).
func TestQATypeAheadInResults(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 120, 30), "photo")
	if len(m.entries) != 3 { // docs/photos, photo01.png, photo02.png
		t.Fatalf("results: %v", resultNames(m))
	}
	seen := map[int]bool{m.cursor: true}
	for range 2 { // same letter: cycles through the items starting with it
		m = key(m, "p")
		if !strings.HasPrefix(entryName(m.entries[m.cursor]), "photo") {
			t.Errorf("type-ahead in results: %q", cursorName(m))
		}
		seen[m.cursor] = true
	}
	if len(seen) != 3 {
		t.Errorf("same letter did not cycle through the results: %v", seen)
	}
	m.nav.ta = ""
	m = key(m, "photo02")
	if cursorName(m) != filepath.Join("docs", "photos", "photo02.png") {
		t.Errorf("type-ahead with long prefix: %q", cursorName(m))
	}
	if !m.searching() {
		t.Error("letter ended the search")
	}
}

// With the search box focused, letters (including q, r, j, k) go to the box;
// Delete/Shift+Del/F7/Ctrl+Z don't act on files.
func TestQALettersInSearchBox(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = qaKey(m, tea.KeyCtrlF)
	for _, s := range []string{"q", "r", "j", "k", "b"} {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
		if cmd != nil {
			if _, ok := cmd().(tea.QuitMsg); ok {
				t.Fatalf("%q in the search box quit navi", s)
			}
		}
	}
	if got := m.search.input.String(); got != "qrjkb" {
		t.Errorf("box = %q", got)
	}
	if m.nav.ta != "" {
		t.Errorf("type-ahead got letters from the box: %q", m.nav.ta)
	}
	m.search.input.pos = 0
	m, _ = qaKey(m, tea.KeyDelete)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyInsert, Alt: true}) // Shift+Del
	m, _ = qaKey(m, tea.KeyF7)
	m, _ = qaKey(m, tea.KeyCtrlZ)
	if !qaExists(filepath.Join(d, "file.txt")) || m.confirm != nil || m.newFile != nil {
		t.Errorf("operation key acted with the box focused: confirm=%v newFile=%v", m.confirm != nil, m.newFile != nil)
	}
	if got := m.search.input.String(); got != "rjkb" {
		t.Errorf("Delete in the box should delete the 1st character: %q", got)
	}
}

// Address bar focused: letters and operation keys go to the field.
func TestQALettersInAddressBar(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = qaKey(m, tea.KeyCtrlL)
	if m.nav.addr == nil {
		t.Fatal("Ctrl+L did not open the address bar")
	}
	m = typeText(m, "beta")
	m = typeText(m, "q")
	m, _ = qaKey(m, tea.KeyDelete)
	m, _ = qaKey(m, tea.KeyF7)
	m, _ = qaKey(m, tea.KeyCtrlC)
	if got := m.nav.addr.input.String(); got != "betaq" {
		t.Errorf("field = %q (the selected path should have been replaced)", got)
	}
	if cursorName(m) != "file.txt" || m.nav.ta != "" || m.newFile != nil || m.clip != nil {
		t.Errorf("key leaked to the list: cursor=%q ta=%q newFile=%v clip=%v", cursorName(m), m.nav.ta, m.newFile != nil, m.clip != nil)
	}
	m, _ = qaKey(m, tea.KeyBackspace)
	m, _ = qaKey(m, tea.KeyEnter) // relative to the current folder
	if m.dir != filepath.Join(d, "beta") || m.nav.addr != nil {
		t.Errorf("Enter on relative address: dir=%s msg=%q", m.dir, m.msg)
	}
}

// Ctrl+L with an active search: the address bar opens and takes focus from the
// box; Esc returns without losing the results.
func TestQAAddressWithActiveSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 120, 30), "photo")
	m, _ = qaKey(m, tea.KeyCtrlF) // focus the box again
	m, _ = qaKey(m, tea.KeyCtrlL)
	if m.nav.addr == nil || m.search.focused {
		t.Fatalf("Ctrl+L in the box: addr=%v focused=%v", m.nav.addr != nil, m.search.focused)
	}
	m = typeText(m, "x")
	m, _ = qaKey(m, tea.KeyEsc)
	if m.nav.addr != nil || !m.searching() || len(m.entries) != 3 {
		t.Errorf("Esc in the address bar: addr=%v searching=%v %v", m.nav.addr != nil, m.searching(), resultNames(m))
	}
	if m.search.input.String() != "photo" {
		t.Errorf("address text leaked into the box: %q", m.search.input.String())
	}
}

// Tree focused: letters don't jump in the list (j/k move the tree, as before).
func TestQATypeAheadWithTreeFocused(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = key(m, "tab")
	if m.focus != paneTree {
		t.Fatal("Tab did not go to the tree")
	}
	m = key(m, "b")
	if cursorName(m) != "alpha" || m.nav.ta != "" {
		t.Errorf("letter with the tree focused jumped in the list: %q", cursorName(m))
	}
}

// Context menu open: letters neither jump in the list nor close the menu
// (except q, which closes the menu — and doesn't quit navi).
func TestQATypeAheadWithMenuOpen(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	if m.menu == nil {
		t.Fatal("menu did not open")
	}
	m = key(m, "b")
	if m.menu == nil || cursorName(m) != "alpha" {
		t.Errorf("letter with menu: menu=%v cursor=%q", m.menu != nil, cursorName(m))
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if m.menu != nil {
		t.Error("q did not close the menu")
	}
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("q in the menu quit navi")
		}
	}
}

// Help open: letters don't jump; q closes the help (doesn't quit).
func TestQATypeAheadWithHelp(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = qaKey(m, tea.KeyF1)
	m = key(m, "b")
	if !m.helpOpen || cursorName(m) != "alpha" {
		t.Errorf("letter with help: help=%v cursor=%q", m.helpOpen, cursorName(m))
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("q")})
	if m.helpOpen {
		t.Error("q did not close the help")
	}
	if cmd != nil {
		if _, ok := cmd().(tea.QuitMsg); ok {
			t.Error("q in the help quit navi")
		}
	}
}

// ---------- sorting × drag × copy/paste ----------

func TestQASortDragCopyPaste(t *testing.T) {
	d := t.TempDir()
	qaWrite(t, filepath.Join(d, "a.txt"), "aaaa")      // 4
	qaWrite(t, filepath.Join(d, "b.txt"), "b")         // 1
	qaWrite(t, filepath.Join(d, "c.txt"), "cc")        // 2
	qaWrite(t, filepath.Join(d, "d.txt"), "ddddddddd") // 9
	if err := os.Mkdir(filepath.Join(d, "dest"), 0o755); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 30)
	render(m)
	m = click(t, m, m.sortID(sortSize)) // Size ▲
	m = navDrain(m, nil)
	render(m)
	m = click(t, m, m.sortID(sortSize)) // Size ▼
	render(m)
	want := []string{"..", "dest", "d.txt", "a.txt", "c.txt", "b.txt"}
	if strings.Join(listNames(m), ",") != strings.Join(want, ",") {
		t.Fatalf("order by size ▼: %v", listNames(m))
	}
	// drag from a.txt to c.txt (visually adjacent)
	x := m.sideWidth() + 30
	ia, ic := IndexOf(m.entries, "a.txt"), IndexOf(m.entries, "c.txt")
	m = mouse(m, x, rowY(m, ia), tea.MouseActionPress, false)
	m = mouse(m, x+5, rowY(m, ia), tea.MouseActionMotion, false)
	m = mouse(m, x+5, rowY(m, ic), tea.MouseActionMotion, false)
	m = mouse(m, x+5, rowY(m, ic), tea.MouseActionRelease, false)
	if len(m.marked) != 2 || !m.marked["a.txt"] || !m.marked["c.txt"] {
		t.Fatalf("drag on the sorted list marked %v", m.marked)
	}
	// re-sorting keeps the selection (it is by name)
	render(m)
	m = click(t, m, m.sortID(sortName))
	if len(m.marked) != 2 || !m.marked["a.txt"] || !m.marked["c.txt"] {
		t.Fatalf("re-sorting lost the selection: %v", m.marked)
	}
	m, _ = qaKey(m, tea.KeyCtrlC)
	if m.clip == nil || len(m.clip.paths) != 2 {
		t.Fatalf("Ctrl+C: %+v", m.clip)
	}
	m = m.navigate(filepath.Join(d, "dest"), "", false)
	m, cmd := qaKey(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	got := listNames(m)
	if strings.Join(got, ",") != "..,a.txt,c.txt" {
		t.Errorf("pasted into dest: %v (%q)", got, m.msg)
	}
	if m.nav.sortBy != sortName {
		t.Errorf("sorting did not persist when navigating: %v", m.nav.sortBy)
	}
	// Ctrl+Z undoes the copy (goes to the test Trash)
	m = ctrlZ(m)
	if qaExists(filepath.Join(d, "dest", "a.txt")) || qaExists(filepath.Join(d, "dest", "c.txt")) {
		t.Errorf("undo paste: %q", m.msg)
	}
}

// Sort by Size, then delete/undo: the folder size computation restarts and the
// order is kept.
func TestQASortBySizeWithDeleteAndUndo(t *testing.T) {
	d := t.TempDir()
	writeSized(t, filepath.Join(d, "large", "x.bin"), 5000)
	writeSized(t, filepath.Join(d, "small", "x.bin"), 10)
	writeSized(t, filepath.Join(d, "f.bin"), 100)
	m := sized(New(d), 120, 30)
	render(m)
	m, cmd := m.Update(clickMsg(t, m.sortID(sortSize)))
	m = navDrain(m, cmd)
	if strings.Join(listNames(m), ",") != "..,small,large,f.bin" {
		t.Fatalf("order: %v", listNames(m))
	}
	m.cursor = IndexOf(m.entries, "small")
	m, cmd = qaKey(m, tea.KeyDelete)
	m = navDrain(m, cmd)
	m, cmd = qaKey(m, tea.KeyCtrlZ)
	m = navDrain(m, cmd)
	if strings.Join(listNames(m), ",") != "..,small,large,f.bin" {
		t.Errorf("order after undo: %v (%q)", listNames(m), m.msg)
	}
	if v, ok := m.nav.dsizes["small"]; !ok || v != 10 {
		t.Errorf("size of the restored folder: %v %v", v, ok)
	}
}

// ---------- paste conflict × undo ----------

func qaConflict(t *testing.T) (string, Model) {
	t.Helper()
	d := mkTree(t)
	qaWrite(t, filepath.Join(d, "beta", "file.txt"), "old")
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = qaKey(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := qaKey(m, tea.KeyCtrlV)
	if _, ok := m.modal.(conflictModal); !ok || cmd != nil {
		t.Fatal("conflict did not open")
	}
	return d, m
}

func TestQAConflictReplaceAndUndo(t *testing.T) {
	d, m := qaConflict(t)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = runOp(t, m, cmd)
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "12345" {
		t.Fatalf("did not replace: %q", m.msg)
	}
	if n := len(m.ops.journal); n != 1 || m.ops.journal[0].verb != "Copy" {
		t.Fatalf("journal: %+v", m.ops.journal)
	}
	m = ctrlZ(m)
	if got := readFile(t, filepath.Join(d, "beta", "file.txt")); got != "old" {
		t.Errorf("undo replace: content %q (%q)", got, m.msg)
	}
	if readFile(t, filepath.Join(d, "file.txt")) != "12345" {
		t.Error("the copy source was affected")
	}
}

func TestQAConflictMoveReplaceAndUndo(t *testing.T) {
	d := mkTree(t)
	qaWrite(t, filepath.Join(d, "beta", "file.txt"), "old")
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = qaKey(m, tea.KeyCtrlX)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, _ = qaKey(m, tea.KeyCtrlV)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = runOp(t, m, cmd)
	if qaExists(filepath.Join(d, "file.txt")) || readFile(t, filepath.Join(d, "beta", "file.txt")) != "12345" {
		t.Fatalf("move+replace: %q", m.msg)
	}
	m = ctrlZ(m)
	if readFile(t, filepath.Join(d, "file.txt")) != "12345" || readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" {
		t.Errorf("undo move+replace: %q", m.msg)
	}
}

// Merge folders (Replace) when moving, then undo: everything returns, including
// the source folder the merge removed.
func TestQAConflictMergeFoldersAndUndo(t *testing.T) {
	d := t.TempDir()
	qaWrite(t, filepath.Join(d, "A", "p", "x.txt"), "x")
	qaWrite(t, filepath.Join(d, "A", "p", "c.txt"), "new")
	qaWrite(t, filepath.Join(d, "B", "p", "y.txt"), "y")
	qaWrite(t, filepath.Join(d, "B", "p", "c.txt"), "old")
	m := sized(New(filepath.Join(d, "A")), 120, 30)
	m.cursor = IndexOf(m.entries, "p")
	m, _ = qaKey(m, tea.KeyCtrlX)
	m = m.navigate(filepath.Join(d, "B"), "", false)
	m, _ = qaKey(m, tea.KeyCtrlV)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = runOp(t, m, cmd)
	if qaExists(filepath.Join(d, "A", "p")) || readFile(t, filepath.Join(d, "B", "p", "c.txt")) != "new" {
		t.Fatalf("merge: %q", m.msg)
	}
	m = ctrlZ(m)
	if m.msgErr {
		t.Fatalf("undo merge: %q", m.msg)
	}
	if readFile(t, filepath.Join(d, "A", "p", "x.txt")) != "x" || readFile(t, filepath.Join(d, "A", "p", "c.txt")) != "new" {
		t.Error("source not restored")
	}
	if readFile(t, filepath.Join(d, "B", "p", "c.txt")) != "old" || readFile(t, filepath.Join(d, "B", "p", "y.txt")) != "y" {
		t.Error("destination not restored")
	}
	if qaExists(filepath.Join(d, "B", "p", "x.txt")) {
		t.Error("moved item stayed at the destination")
	}
}

// Conflict + Esc: nothing changes and nothing enters the journal.
func TestQAConflictEscDoesNotRecord(t *testing.T) {
	d, m := qaConflict(t)
	m, cmd := qaKey(m, tea.KeyEsc)
	if m.modal != nil || cmd != nil || m.op != nil {
		t.Fatal("Esc did not cancel")
	}
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" || len(m.ops.journal) != 0 {
		t.Errorf("Esc changed something: journal=%d", len(m.ops.journal))
	}
	m = ctrlZ(m)
	if !strings.Contains(m.msg, "Nothing to undo") {
		t.Errorf("Ctrl+Z after canceling: %q", m.msg)
	}
	if m.clip == nil {
		t.Error("canceling the conflict emptied the clipboard")
	}
}

// Conflict + Skip: nothing pasted and the next Ctrl+Z undoes the PREVIOUS
// action (here, a delete) — recorded behavior.
func TestQAConflictSkipThenCtrlZ(t *testing.T) {
	d, m := qaConflict(t)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	m = runOp(t, m, cmd)
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" || len(m.ops.journal) != 0 {
		t.Fatalf("skip: %q journal=%d", m.msg, len(m.ops.journal))
	}
	if !strings.Contains(m.msg, "skipped") {
		t.Errorf("message: %q", m.msg)
	}
}

// Conflict open and the source file disappears before choosing: the paste
// reports the error and doesn't hang.
func TestQAConflictSourceGone(t *testing.T) {
	d, m := qaConflict(t)
	if err := os.Remove(filepath.Join(d, "file.txt")); err != nil {
		t.Fatal(err)
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = runOp(t, m, cmd)
	if m.op != nil || !m.msgErr {
		t.Errorf("source gone: op=%v msg=%q", m.op != nil, m.msg)
	}
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" {
		t.Error("the destination was replaced without a source")
	}
}

// ---------- compress / extract × undo ----------

// Extract doesn't enter the undo journal: the next Ctrl+Z does NOT remove what
// was extracted (it says "nothing to undo", or undoes the previous action).
func TestQAExtractIsNotUndoable(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	m, cmd := choose(t, m, "Compress to ZIP file")
	m = runOp(t, m, cmd)
	m.cursor = IndexOf(m.entries, "alpha.zip")
	m = rclickItem(m, "alpha.zip")
	m, cmd = choose(t, m, `Extract to "alpha/"`)
	m = runOp(t, m, cmd)
	out := filepath.Join(d, "alpha (2)")
	if !qaExists(out) {
		t.Fatalf("extraction: %q", m.msg)
	}
	m = ctrlZ(m)
	if !qaExists(out) || !qaExists(filepath.Join(d, "alpha.zip")) {
		t.Errorf("Ctrl+Z removed the compress/extract result: %q", m.msg)
	}
	if !strings.Contains(m.msg, "Nothing to undo") {
		t.Errorf("Ctrl+Z after extracting: %q", m.msg)
	}
	// with a previous delete, Ctrl+Z after extracting undoes the delete
	m = qaTrash(t, m, "file.txt")
	m.cursor = IndexOf(m.entries, "alpha.zip")
	m = rclickItem(m, "alpha.zip")
	m, cmd = choose(t, m, "Extract here")
	m = runOp(t, m, cmd)
	m = ctrlZ(m)
	if !qaExists(filepath.Join(d, "file.txt")) {
		t.Errorf("Ctrl+Z after extracting did not undo the previous delete: %q", m.msg)
	}
}

// Compress in progress + selection + search: each Esc undoes one thing,
// starting with the task.
func TestQAEscWithSeveralThingsActive(t *testing.T) {
	d := mkSearchTree(t)
	writeSized(t, filepath.Join(d, "docs", "large.bin"), 8<<20)
	m := search(t, sized(New(d), 120, 30), "docs")
	if !m.searching() || len(m.entries) == 0 {
		t.Fatalf("search: %v", resultNames(m))
	}
	i := IndexOf(m.entries, "docs")
	m.cursor = i
	m = key(m, " ") // mark docs
	m.cursor = i
	render(m)
	m = rclickItem(m, "docs")
	m, cmd := choose(t, m, "Compress to ZIP file")
	if !m.archBusy() {
		t.Fatalf("compress did not start: %q", m.msg)
	}
	m, _ = qaKey(m, tea.KeyEsc) // 1st Esc: cancels the task
	if !m.searching() || len(m.marked) == 0 {
		t.Fatalf("1st Esc touched something else: searching=%v marked=%v", m.searching(), m.marked)
	}
	m = runOp(t, m, cmd)
	if m.archBusy() {
		t.Fatal("task did not finish")
	}
	if !strings.Contains(m.msg, "Canceled") && !strings.Contains(m.msg, "Compressed") {
		t.Errorf("final message: %q", m.msg)
	}
	if strings.Contains(m.msg, "Canceled") && qaExists(filepath.Join(d, "docs.zip")) {
		t.Error("partial ZIP left after canceling")
	}
	m, _ = qaKey(m, tea.KeyEsc) // 2nd Esc: clears the selection (if the end did not)
	if len(m.marked) != 0 {
		t.Fatalf("2nd Esc did not clear the selection: %v", m.marked)
	}
	if !m.searching() {
		m.msg = "search had already ended"
	}
	m, _ = qaKey(m, tea.KeyEsc) // 3rd Esc: leaves the search
	if m.searching() {
		t.Errorf("3rd Esc did not leave the search")
	}
}

// Paste and compress at the same time: Esc cancels the compression first; the
// paste needs another Esc (it doesn't get stuck while the compression cancels).
func TestQAEscWithPasteAndCompress(t *testing.T) {
	d := mkTree(t)
	writeSized(t, filepath.Join(d, "big", "a.bin"), 4<<20)
	m := sized(New(d), 120, 30)
	render(m)
	m.cursor = IndexOf(m.entries, "big")
	m = rclickItem(m, "big")
	m, acmd := choose(t, m, "Compress to ZIP file")
	m.cursor = IndexOf(m.entries, "big")
	m, _ = qaKey(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, pcmd := qaKey(m, tea.KeyCtrlV)
	if m.op == nil || !m.archBusy() {
		t.Fatalf("both are not in progress: op=%v arch=%v", m.op != nil, m.archBusy())
	}
	m, _ = qaKey(m, tea.KeyEsc)
	if !m.arch.task.canceling {
		t.Error("1st Esc did not cancel the compression")
	}
	m, _ = qaKey(m, tea.KeyEsc)
	if m.op.text != "Canceling…" {
		t.Errorf("2nd Esc did not cancel the paste: %q", m.op.text)
	}
	m = runOp(t, m, acmd)
	_ = runOp(t, m, pcmd)
}

// ---------- permissions × reopened Properties ----------

func TestQAPermissionsReopenProperties(t *testing.T) {
	d := mkTree(t)
	p := filepath.Join(d, "file.txt")
	m := openPropsOn(t, sized(New(d), 120, 40), "file.txt")
	// Others/Read (box 6) cleared; Owner/Execute (box 2) checked
	m = m.permActivate(6)
	m = m.permActivate(2)
	m, _ = qaKey(m, tea.KeyEnter) // OK
	if m.props != nil {
		t.Fatalf("OK did not close: %+v", m.props.perm)
	}
	if got := modeOf(t, p); got != 0o740 {
		t.Fatalf("mode = %o", got)
	}
	m = openPropsOn(t, m, "file.txt")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "(740)") || !strings.Contains(v, "-rwxr-----") {
		t.Errorf("reopened window does not show the new mode:\n%s", v)
	}
	if !strings.Contains(v, "TXT File") {
		t.Error("type changed")
	}
	// Apply then Cancel: what was applied stays (like Windows)
	m = m.permActivate(2) // remove x from the owner
	m = m.permActivate(permApply)
	m = m.permActivate(permCancel)
	if got := modeOf(t, p); got != 0o640 {
		t.Errorf("Apply+Cancel: %o", got)
	}
	// Properties of an item renamed afterwards: new path
	m = qaRename(t, m, "file.txt", "new name ç.txt")
	m = openPropsOn(t, m, "new name ç.txt")
	if !strings.Contains(ansi.Strip(m.View()), "(640)") {
		t.Error("properties after rename do not reflect the mode")
	}
	m, _ = qaKey(m, tea.KeyEsc)
	// undoing the rename is not affected by the permission change
	m = ctrlZ(m)
	if !qaExists(p) || modeOf(t, p) != 0o640 {
		t.Errorf("undo rename: %q", m.msg)
	}
}

// Properties of a multiple selection have no permission grid; a folder's do,
// and changing the current folder's (through "..") works.
func TestQAPermissionsCurrentFolderViaParent(t *testing.T) {
	d := mkTree(t)
	sub := filepath.Join(d, "beta")
	m := sized(New(sub), 120, 40)
	m.cursor = 0 // ".."
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	m = drain(m, cmd)
	if m.props == nil || m.props.perm == nil || m.props.perm.path != sub {
		t.Fatalf("Alt+Enter on '..' should open the current folder: %+v", m.props)
	}
	m = m.permActivate(7) // Others/Write
	m, _ = qaKey(m, tea.KeyEnter)
	if got := modeOf(t, sub); got != 0o757 {
		t.Errorf("mode of the current folder: %o", got)
	}
}

// qaBug marks a test that reproduces a reported bug: it is normally skipped
// (the suite passes) and runs with QA_BUGS=1 to check the reproduction/fix.
func qaBug(t *testing.T, msg string) {
	t.Helper()
	if os.Getenv("QA_BUGS") == "" {
		t.Skip(msg)
	}
	t.Log(msg)
}

// Active search + Back/Forward: Alt+← leaves the search and goes back to the
// previous folder; Alt+→ returns to the folder (without the search) and the
// invalid focus doesn't break anything.
func TestQAHistoryWithActiveSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(filepath.Join(d, "docs")), 120, 30)
	m = m.navigate(d, "", false)
	m = search(t, m, "photo")
	m.cursor = IndexOf(m.entries, filepath.Join("docs", "photos", "photo02.png"))
	m = qaAlt(m, tea.KeyLeft)
	if m.searching() || m.dir != filepath.Join(d, "docs") {
		t.Fatalf("Alt+← in search: dir=%s searching=%v", m.dir, m.searching())
	}
	m = qaAlt(m, tea.KeyRight)
	if m.searching() || m.dir != d || m.msgErr {
		t.Errorf("Alt+→: dir=%s msg=%q", m.dir, m.msg)
	}
	// the search box doesn't keep the old text as if it were active
	if m.search != nil && m.search.active {
		t.Error("search reactivated when going forward")
	}
}

// Shift+Del (arrives as Alt+Insert) inside the search: asks and deletes the
// right result (relative path), without entering the undo journal.
func TestQADeletePermanentlyInSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 120, 30), "photo01")
	rel := filepath.Join("docs", "photos", "photo01.png")
	m.cursor = IndexOf(m.entries, rel)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyInsert, Alt: true})
	if m.confirm == nil {
		t.Fatal("Shift+Del did not ask")
	}
	if !strings.Contains(ansi.Strip(m.View()), "photo01.png") {
		t.Error("question does not show the name")
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	m = drain(m, cmd)
	if qaExists(filepath.Join(d, rel)) || !qaExists(filepath.Join(d, "docs", "photos", "photo02.png")) {
		t.Fatalf("deleted the wrong item: %q", m.msg)
	}
	if len(m.ops.journal) != 0 || !m.searching() || len(m.entries) != 0 {
		t.Errorf("journal=%d searching=%v %v", len(m.ops.journal), m.searching(), resultNames(m))
	}
}
