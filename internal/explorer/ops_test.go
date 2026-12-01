package explorer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
)

// trashFilesOf: files/ folder of the test trash used for items of d.
func trashFilesOf(t *testing.T, d string) string {
	t.Helper()
	top, err := opsTrash.TopDir(d)
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()), "files")
}

func ctrlZ(m Model) Model {
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlZ})
	return drain(m, cmd)
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// opsMenuByShortcut returns the index of the menu item with shortcut sc (the
// labels of items owned by other files may change with the language).
func opsMenuByShortcut(m Model, sc string) int {
	for i, it := range m.menu.items {
		if !it.sep && it.shortcut == sc {
			return i
		}
	}
	return -1
}

// undoneMsg is the expected "Undone: …" message for action key + what.
func undoneMsg(actionKey, what string) string {
	return "Undone: " + strings.ToLower(i18n.T(actionKey)) + " " + what
}

func TestTestsNeverUseTheRealTrash(t *testing.T) {
	if opsTrash.Home != "" {
		t.Fatalf("test trash with Home=%q", opsTrash.Home)
	}
}

// ---------- new folder ----------

func TestNewFolderFromMenuAndF7(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = rclick(m, m.sideWidth()+20, listTop+15)
	i := menuIndex(m, "New folder")
	if i != 1 || m.menu.items[i].shortcut != "F7" || m.menu.items[i+1].sep != true {
		t.Fatalf("folder menu: %v", menuLabels(m))
	}
	name := defaultFolderName(d)
	m, _ = choose(t, m, "New folder")
	if m.newFile == nil || !m.newFile.folder || m.newFile.input.String() != name ||
		m.newFile.input.selA != 0 || m.newFile.input.selB != len([]rune(name)) {
		t.Fatalf("dialog: %+v", m.newFile)
	}
	m = enter(m)
	if fi, err := os.Stat(filepath.Join(d, name)); err != nil || !fi.IsDir() {
		t.Fatal("folder not created")
	}
	if m.newFile != nil || m.entries[m.cursor].Name != name || m.msgErr {
		t.Errorf("focus/msg: %q %q", m.entries[m.cursor].Name, m.msg)
	}
	if treeIndex(m, filepath.Join(d, name)) < 0 {
		t.Error("tree does not show the new folder")
	}
	// F7: numbered name; typing replaces the whole name; no extension warning
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF7})
	if m.newFile == nil || m.newFile.input.String() != defaultFolderName(d) || m.newFile.input.String() == name {
		t.Fatalf("F7: %+v", m.newFile)
	}
	m = typeText(m, "data.csv")
	m = enter(m)
	if m.newFile != nil {
		t.Fatalf("asked something: %+v", m.newFile)
	}
	if fi, err := os.Stat(filepath.Join(d, "data.csv")); err != nil || !fi.IsDir() {
		t.Fatal("folder with a dot in the name")
	}
}

func TestNewFolderNeverOverwritesAndUndoes(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF7})
	m = typeText(m, "file.txt")
	m = enter(m)
	if m.newFile == nil || m.newFile.err == "" || readFile(t, filepath.Join(d, "file.txt")) != "12345" {
		t.Fatalf("over a file: %+v", m.newFile)
	}
	m = clearInput(m)
	m = typeText(m, "alpha")
	m = enter(m)
	if m.newFile == nil || !exists(filepath.Join(d, "alpha", "sub1")) {
		t.Fatal("over a folder")
	}
	m = key(m, "esc")
	name := defaultFolderName(d)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF7})
	m = enter(m)
	m = ctrlZ(m)
	if exists(filepath.Join(d, name)) || !exists(filepath.Join(trashFilesOf(t, d), name)) {
		t.Error("undoing a new folder should move it to the Trash")
	}
	if m.msg != undoneMsg("ops.action.new_folder", name) || m.msg != "Undone: new folder "+name {
		t.Errorf("msg: %q", m.msg)
	}
}

func TestNewFileUndo(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m = openNew(t, m)
	name := m.newFile.input.String()
	m = enter(m)
	p := filepath.Join(d, name)
	if !exists(p) {
		t.Fatal("not created")
	}
	m = ctrlZ(m)
	if exists(p) || m.msg != "Undone: new file "+name {
		t.Errorf("undo: %q", m.msg)
	}
}

// ---------- Trash ----------

func TestDeleteMovesToTrashWithoutAsking(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	if m.confirm != nil {
		t.Fatal("asked for confirmation")
	}
	tf := trashFilesOf(t, d)
	if exists(filepath.Join(d, "file.txt")) || readFile(t, filepath.Join(tf, "file.txt")) != "12345" {
		t.Fatal("not moved to the Trash")
	}
	info := readFile(t, filepath.Join(filepath.Dir(tf), "info", "file.txt.trashinfo"))
	if !strings.HasPrefix(info, "[Trash Info]\nPath=") || !strings.Contains(info, "DeletionDate=") {
		t.Errorf("trashinfo: %s", info)
	}
	if m.msg != "1 item moved to the Trash · Ctrl+Z to undo" || IndexOf(m.entries, "file.txt") >= 0 {
		t.Errorf("msg: %q", m.msg)
	}
	m = ctrlZ(m)
	if readFile(t, filepath.Join(d, "file.txt")) != "12345" || exists(filepath.Join(tf, "file.txt")) {
		t.Fatal("Ctrl+Z did not restore")
	}
	if m.msg != "Undone: delete 1 item" || m.entries[m.cursor].Name != "file.txt" {
		t.Errorf("after undo: %q cursor=%q", m.msg, m.entries[m.cursor].Name)
	}
}

func TestConfirmTrashSettingAsksFirst(t *testing.T) {
	c := config.Defaults()
	c.ConfirmTrash = true
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	if m.confirm == nil || m.confirm.yes || !exists(filepath.Join(d, "file.txt")) {
		t.Fatalf("Delete with confirm_trash: confirm=%+v", m.confirm)
	}
	v := ansi.Strip(m.View())
	for _, s := range []string{"Move to Trash", "Are you sure you want to move this file to the Trash?", "file.txt"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q on screen", s)
		}
	}
	// Enter answers the focused button ("No"): nothing happens
	m = answerKey(m, "enter")
	if m.confirm != nil || !exists(filepath.Join(d, "file.txt")) || len(m.ops.journal) != 0 {
		t.Fatal("No moved the item")
	}
	// the menu asks too; Yes moves to the Trash
	m.cursor = IndexOf(m.entries, "beta")
	m = rclickItem(m, "beta")
	m, _ = m.runMenu(opsMenuByShortcut(m, "Del"))
	if m.confirm == nil || !strings.Contains(strings.Join(m.confirm.body, "\n"), "this folder") {
		t.Fatalf("menu with confirm_trash: %+v", m.confirm)
	}
	m, cmd := m.confirmAnswer(true)
	m = drain(m, cmd)
	if exists(filepath.Join(d, "beta")) || !exists(filepath.Join(trashFilesOf(t, d), "beta")) {
		t.Fatal("Yes did not move to the Trash")
	}
	if m.msg != "1 item moved to the Trash · Ctrl+Z to undo" {
		t.Errorf("msg: %q", m.msg)
	}
	// several items
	for _, n := range []string{"alpha", "file.txt"} {
		m.cursor = IndexOf(m.entries, n)
		m = key(m, " ")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	if m.confirm == nil || m.confirm.body[0] != "Are you sure you want to move these 2 items to the Trash?" {
		t.Fatalf("several: %+v", m.confirm)
	}
}

func TestDeleteFromMenuSeveralAndLink(t *testing.T) {
	d := mkTree(t)
	if err := os.Symlink(filepath.Join(d, "alpha"), filepath.Join(d, "shortcut")); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 40)
	for _, n := range []string{"shortcut", "beta"} {
		m.cursor = IndexOf(m.entries, n)
		m = key(m, " ")
	}
	m = rclickItem(m, "beta")
	del, perm := opsMenuByShortcut(m, "Del"), opsMenuByShortcut(m, "Shift+Del")
	if del < 0 || perm != del+1 || opsMenuByShortcut(m, "F2") != perm+1 {
		t.Fatalf("menu: %v", menuLabels(m))
	}
	m, cmd := m.runMenu(del)
	m = drain(m, cmd)
	if m.confirm != nil || exists(filepath.Join(d, "shortcut")) || exists(filepath.Join(d, "beta")) {
		t.Fatal("Delete from the menu")
	}
	if !exists(filepath.Join(d, "alpha", "sub1")) {
		t.Fatal("followed the link")
	}
	if !strings.HasPrefix(m.msg, "2 items moved to the Trash") {
		t.Errorf("msg %q", m.msg)
	}
	m = ctrlZ(m)
	if fi, err := os.Lstat(filepath.Join(d, "shortcut")); err != nil || fi.Mode()&os.ModeSymlink == 0 || !exists(filepath.Join(d, "beta")) {
		t.Fatal("did not restore both")
	}
}

func TestPermanentDeleteIsNotUndoable(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = m.Update(shiftDel)
	if m.confirm == nil {
		t.Fatal("Shift+Delete without confirmation")
	}
	m = answerKey(m, "y")
	if exists(filepath.Join(d, "file.txt")) || exists(filepath.Join(trashFilesOf(t, d), "file.txt")) {
		t.Fatal("permanent delete")
	}
	m = ctrlZ(m)
	if m.msg != "Nothing to undo" {
		t.Errorf("msg: %q", m.msg)
	}
}

// ---------- undo ----------

func TestUndoRenameAndMenu(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = typeText(m, "2")
	m = enter(m)
	if !exists(filepath.Join(d, "file2.txt")) {
		t.Fatal("not renamed")
	}
	m = rclick(m, m.sideWidth()+20, listTop+15)
	if menuIndex(m, "Undo Rename") < 0 {
		t.Fatalf("menu: %v", menuLabels(m))
	}
	m, cmd := choose(t, m, "Undo Rename")
	m = drain(m, cmd)
	if !exists(filepath.Join(d, "file.txt")) || exists(filepath.Join(d, "file2.txt")) {
		t.Fatal("not undone")
	}
	if m.msg != "Undone: rename file2.txt" {
		t.Errorf("msg %q", m.msg)
	}
	m = rclick(m, m.sideWidth()+20, listTop+15)
	if opsMenuByShortcut(m, "Ctrl+Z") >= 0 {
		t.Errorf("menu has Undo with an empty history: %v", menuLabels(m))
	}
}

func TestUndoLabelsFollowTheLanguage(t *testing.T) {
	i18n.SetLanguage("pt-BR")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	e := undoEntry{kind: undoTrash, what: "2 itens"}
	if got := i18n.T("ops.menu.undo", "action", e.actionName()); got != "Desfazer Excluir" {
		t.Errorf("menu: %q", got)
	}
	if got := i18n.T("ops.undo.done", "action", e.label()); got != "Desfeito: excluir 2 itens" {
		t.Errorf("message: %q", got)
	}
	i18n.SetLanguage("en")
	if got := i18n.T("ops.menu.undo", "action", e.actionName()); got != "Undo Delete" {
		t.Errorf("menu: %q", got)
	}
}

func TestUndoChecksState(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = typeText(m, "2")
	m = enter(m)
	// someone recreates the original name: undo must not overwrite it
	if err := os.WriteFile(filepath.Join(d, "file.txt"), []byte("other"), 0o644); err != nil {
		t.Fatal(err)
	}
	m = ctrlZ(m)
	if !m.msgErr || !strings.HasPrefix(m.msg, "Couldn't undo rename file2.txt: An item already exists at ") ||
		!strings.HasSuffix(m.msg, "(removed from history)") {
		t.Errorf("msg: %q", m.msg)
	}
	if readFile(t, filepath.Join(d, "file.txt")) != "other" || readFile(t, filepath.Join(d, "file2.txt")) != "12345" {
		t.Fatal("touched the files")
	}
	if len(m.ops.journal) != 0 {
		t.Error("an invalid action should leave the history")
	}
}

func TestUndoMoveAndCopyStacked(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	// cut file.txt and paste it into beta
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlX)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := ctrl(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	// copy alpha into beta
	m = m.navigate(d, "alpha", false)
	m, _ = ctrl(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd = ctrl(m, tea.KeyCtrlV)
	m = runOp(t, m, cmd)
	if !exists(filepath.Join(d, "beta", "file.txt")) || !exists(filepath.Join(d, "beta", "alpha", "sub1")) {
		t.Fatal("setup")
	}
	m = ctrlZ(m) // undo the copy: the copy goes to the Trash, the source stays
	if exists(filepath.Join(d, "beta", "alpha")) || !exists(filepath.Join(d, "alpha", "sub1")) ||
		!exists(filepath.Join(trashFilesOf(t, d), "alpha", "sub1")) {
		t.Fatal("undo copy")
	}
	if !strings.HasPrefix(m.msg, "Undone: copy ") {
		t.Errorf("msg %q", m.msg)
	}
	m = ctrlZ(m) // undo the move: back to the source
	if exists(filepath.Join(d, "beta", "file.txt")) || readFile(t, filepath.Join(d, "file.txt")) != "12345" {
		t.Fatal("undo move")
	}
	if !strings.HasPrefix(m.msg, "Undone: move ") {
		t.Errorf("msg %q", m.msg)
	}
}

func TestJournalIsLimited(t *testing.T) {
	m := sized(New(mkTree(t)), 80, 24)
	for i := 0; i < undoLimit+10; i++ {
		m = m.record(undoEntry{kind: undoCreate, verb: "New folder", what: strconv.Itoa(i)})
	}
	if len(m.ops.journal) != undoLimit || m.ops.journal[len(m.ops.journal)-1].what != strconv.Itoa(undoLimit+9) {
		t.Errorf("journal: %d", len(m.ops.journal))
	}
}

// ---------- paste conflict ----------

// conflictSetup: d/beta/file.txt ("old") and file.txt ("12345") copied.
func conflictSetup(t *testing.T, mode tea.KeyType) (string, Model, tea.Cmd) {
	t.Helper()
	d := mkTree(t)
	if err := os.WriteFile(filepath.Join(d, "beta", "file.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, mode)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, cmd := ctrl(m, tea.KeyCtrlV)
	if _, ok := m.modal.(conflictModal); !ok || cmd != nil {
		t.Fatal("conflict dialog did not open")
	}
	return d, m, cmd
}

func TestConflictDialogAndKeepBothDefault(t *testing.T) {
	d, m, _ := conflictSetup(t, tea.KeyCtrlC)
	v := ansi.Strip(m.View())
	for _, s := range []string{"Replace or skip files", "The destination already has 1 item with the same name", "Copying 1 item to beta", "file.txt", "Replace the items", "Skip these items", "▸ Keep both (rename)", "Cancel"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q on screen", s)
		}
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runOp(t, m, cmd)
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" || readFile(t, filepath.Join(d, "beta", "file - Copy.txt")) != "12345" {
		t.Fatal("keep both")
	}
}

func TestConflictReplaceAndUndo(t *testing.T) {
	d, m, _ := conflictSetup(t, tea.KeyCtrlX)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("r")})
	m = runOp(t, m, cmd)
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "12345" || exists(filepath.Join(d, "file.txt")) {
		t.Fatal("replace")
	}
	if readFile(t, filepath.Join(trashFilesOf(t, d), "file.txt")) != "old" {
		t.Fatal("the replaced item should go to the Trash")
	}
	m = ctrlZ(m)
	if readFile(t, filepath.Join(d, "file.txt")) != "12345" || readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" {
		t.Fatalf("undo replace: %q", m.msg)
	}
}

func TestConflictSkipAndCancel(t *testing.T) {
	d, m, _ := conflictSetup(t, tea.KeyCtrlC)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.modal != nil || m.op != nil || exists(filepath.Join(d, "beta", "file - Copy.txt")) {
		t.Fatal("Esc should cancel")
	}
	m, _ = ctrl(m, tea.KeyCtrlV)
	m = key(m, "up") // Keep both → Skip
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = runOp(t, m, cmd)
	if readFile(t, filepath.Join(d, "beta", "file.txt")) != "old" || exists(filepath.Join(d, "beta", "file - Copy.txt")) {
		t.Fatal("skip")
	}
	if m.msgErr || m.op != nil {
		t.Errorf("msg %q", m.msg)
	}
}

func TestConflictMouseAndFolderMerge(t *testing.T) {
	d := mkTree(t)
	// d/beta/alpha/sub1/x (already exists); copy d/alpha (sub1, sub2) into beta
	if err := os.MkdirAll(filepath.Join(d, "beta", "alpha", "sub1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "beta", "alpha", "sub1", "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "alpha")
	m, _ = ctrl(m, tea.KeyCtrlC)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m, _ = ctrl(m, tea.KeyCtrlV)
	render(m)
	m, cmd := m.Update(clickMsg(t, m.cfOptID(cfReplace)))
	m = runOp(t, m, cmd)
	if !exists(filepath.Join(d, "beta", "alpha", "sub1", "x")) || !exists(filepath.Join(d, "beta", "alpha", "sub2")) ||
		exists(filepath.Join(d, "beta", "alpha - Copy")) {
		t.Fatal("should merge the folders")
	}
	m = ctrlZ(m) // undo: only what the merge created goes to the Trash
	if !exists(filepath.Join(d, "beta", "alpha", "sub1", "x")) || exists(filepath.Join(d, "beta", "alpha", "sub2")) {
		t.Fatalf("undo merge: %q", m.msg)
	}
}

func TestPasteIntoSameFolderDoesNotAsk(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "file.txt")
	m, _ = ctrl(m, tea.KeyCtrlC)
	m, cmd := ctrl(m, tea.KeyCtrlV)
	if m.modal != nil {
		t.Fatal("asked when pasting into the same folder")
	}
	runOp(t, m, cmd)
	if !exists(filepath.Join(d, "file - Copy.txt")) {
		t.Fatal("automatic copy")
	}
}

func TestConflictFitsOnScreen(t *testing.T) {
	_, m, _ := conflictSetup(t, tea.KeyCtrlC)
	for _, sz := range [][2]int{{120, 40}, {80, 24}, {45, 12}, {30, 8}, {20, 5}} {
		m = sized(m, sz[0], sz[1])
		checkFits(t, m.View(), sz[0], sz[1])
	}
}

func TestConflictAcceleratorsFollowTheLanguage(t *testing.T) {
	_, m, _ := conflictSetup(t, tea.KeyCtrlC)
	c := m.modal.(conflictModal)
	if cfAccel("r") != cfReplace || cfAccel("S") != cfSkip || cfAccel("k") != cfKeep || cfAccel("c") != cfCancel || cfAccel("i") != -1 {
		t.Error("English accelerators")
	}
	i18n.SetLanguage("pt-BR")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	if cfAccel("s") != cfReplace || cfAccel("i") != cfSkip || cfAccel("m") != cfKeep || cfAccel("c") != cfCancel {
		t.Error("Portuguese accelerators")
	}
	v := ansi.Strip(c.modalView(m))
	for _, s := range []string{"O destino já contém 1 item com o mesmo nome", "Copiando 1 item para beta", "▸ Manter ambos (renomear)", "Cancelar"} {
		if !strings.Contains(v, s) {
			t.Errorf("missing %q on screen", s)
		}
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c")})
	if m.modal != nil || m.msg != "colagem cancelada" {
		t.Errorf("cancel: %q", m.msg)
	}
}
