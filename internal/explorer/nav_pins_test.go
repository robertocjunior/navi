package explorer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

func setupPinsFixture(t *testing.T) (root, alpha, beta, pinsFile string) {
	t.Helper()
	root = t.TempDir()
	alpha = filepath.Join(root, "alpha")
	beta = filepath.Join(root, "beta")
	if err := os.MkdirAll(alpha, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(beta, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "readme.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	pinsFile = filepath.Join(t.TempDir(), "pins.json")
	return root, alpha, beta, pinsFile
}

func TestPinsStartEmptyAndToggleWithCtrlD(t *testing.T) {
	root, alpha, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24

	// Starts empty: Pinned header is not rendered.
	if len(m.Pins()) != 0 {
		t.Fatalf("expected 0 pins initially, got %v", m.Pins())
	}
	if strings.Contains(m.View(), i18n.T("nav.pins.title")) {
		t.Fatalf("expected Pinned section hidden when empty")
	}

	// Select folder "alpha" in the list and press Ctrl+D.
	idx := IndexOf(m.entries, "alpha")
	if idx < 0 {
		t.Fatal("alpha not found in entries")
	}
	m.cursor = idx
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if len(m.Pins()) != 1 || m.Pins()[0] != alpha {
		t.Fatalf("expected [alpha] pinned, got %v", m.Pins())
	}
	if !strings.Contains(m.View(), i18n.T("nav.pins.title")) {
		t.Fatalf("expected Pinned section visible after pinning")
	}

	// Reload in a fresh model from the same pins.json to verify persistence.
	m2 := New(root).WithPinsPath(pinsFile)
	if len(m2.Pins()) != 1 || m2.Pins()[0] != alpha {
		t.Fatalf("expected persisted [alpha], got %v", m2.Pins())
	}

	// Select a file ("readme.txt") and press Ctrl+D: pins the current folder (root).
	fidx := IndexOf(m.entries, "readme.txt")
	if fidx < 0 {
		t.Fatal("readme.txt not found")
	}
	m.cursor = fidx
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if len(m.Pins()) != 2 || m.Pins()[1] != root {
		t.Fatalf("expected [alpha, root] pinned, got %v", m.Pins())
	}

	// Press Ctrl+D again on the file: unpins root.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if len(m.Pins()) != 1 || m.Pins()[0] != alpha {
		t.Fatalf("expected [alpha] after unpinning root, got %v", m.Pins())
	}
}

func TestPinsSidebarKeyboardNavigationCollapseAndReorder(t *testing.T) {
	root, alpha, beta, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24
	m = m.pinPath(alpha).pinPath(beta)
	m.focus = paneTree

	// Jump to top (Home): lands on Pinned header (index 0).
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.tcursor != 0 {
		t.Fatalf("expected tcursor=0 on Pinned header, got %d", m.tcursor)
	}

	// Down -> first pinned item (alpha, index 1) and opens alpha.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.tcursor != 1 || m.Dir() != alpha {
		t.Fatalf("expected tcursor=1 dir=%s, got tcursor=%d dir=%s", alpha, m.tcursor, m.Dir())
	}

	// Shift+Down reorders alpha below beta and follows cursor to index 2.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyShiftDown})
	if got := m.Pins(); len(got) != 2 || got[0] != beta || got[1] != alpha {
		t.Fatalf("expected [beta, alpha] after Shift+Down, got %v", got)
	}
	if m.tcursor != 2 {
		t.Fatalf("expected cursor to follow moved pin to 2, got %d", m.tcursor)
	}

	// Down from last pin skips separator (index 3) and lands on first tree node (index 4).
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.tcursor != 4 {
		t.Fatalf("expected cursor to skip separator to 4, got %d", m.tcursor)
	}

	// Up from first tree node skips separator and lands back on last pin (index 2).
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.tcursor != 2 {
		t.Fatalf("expected cursor to skip separator back to 2, got %d", m.tcursor)
	}

	// Left from a pinned item jumps to Pinned header (0), then Left again collapses it.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if m.tcursor != 0 {
		t.Fatalf("expected tcursor=0 on Left from pin, got %d", m.tcursor)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyLeft})
	if !m.nav.pinsCollapsed {
		t.Fatal("expected pins section to collapse on Left at header")
	}

	// Right expands it back.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRight})
	if m.nav.pinsCollapsed {
		t.Fatal("expected pins section to expand on Right at header")
	}

	// Ctrl+D while focused on pinned item unpins it.
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDown}) // index 1 (beta)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlD})
	if got := m.Pins(); len(got) != 1 || got[0] != alpha {
		t.Fatalf("expected [alpha] after unpinning beta, got %v", got)
	}
}

func TestPinsMissingFolderHandledGracefully(t *testing.T) {
	root, alpha, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24
	m = m.pinPath(alpha)

	if err := os.RemoveAll(alpha); err != nil {
		t.Fatal(err)
	}

	m = m.openPin(0)
	if m.Dir() != root {
		t.Fatalf("expected to stay in %s when pinned folder is missing, got %s", root, m.Dir())
	}
	if !m.msgErr || m.msg == "" {
		t.Fatalf("expected error status message for missing pinned folder, got msg=%q err=%v", m.msg, m.msgErr)
	}
}

func TestPinsDuplicateBasenameDisambiguation(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "work", "app")
	b := filepath.Join(root, "home", "app")
	all := []string{a, b}
	if got := pinLabel(a, all); got != "app (work)" {
		t.Fatalf("pinLabel(a) = %q, want %q", got, "app (work)")
	}
	if got := pinLabel(b, all); got != "app (home)" {
		t.Fatalf("pinLabel(b) = %q, want %q", got, "app (home)")
	}
}

func TestPinsContextMenusAndMouseClick(t *testing.T) {
	root, alpha, beta, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24
	m = m.pinPath(alpha).pinPath(beta)
	m.toffset = 0

	// Scan view so bubblezone registers sidebar zones.
	_ = zone.Scan(m.View())

	// Right-click on first pinned item (row index 1 -> Y = listTop + 1).
	m, _ = m.Update(tea.MouseMsg{X: 4, Y: listTop + 1, Button: tea.MouseButtonRight, Action: tea.MouseActionRelease})
	if m.menu == nil {
		t.Fatal("expected context menu on pinned item right-click")
	}
	foundUnpin := -1
	for i, it := range m.menu.items {
		if it.label == i18n.T("nav.menu.unpin") {
			foundUnpin = i
		}
	}
	if foundUnpin < 0 {
		t.Fatalf("expected Unpin in pinned item menu, got %+v", m.menu.items)
	}
	m, _ = m.runMenu(foundUnpin)
	if got := m.Pins(); len(got) != 1 || got[0] != beta {
		t.Fatalf("expected [beta] after context-menu unpin, got %v", got)
	}

	// Folder context menu in right pane has "Pin this folder".
	m.menu = m.folderMenu(40, 10)
	foundPinFolder := -1
	for i, it := range m.menu.items {
		if it.label == i18n.T("nav.menu.pin_folder") {
			foundPinFolder = i
		}
	}
	if foundPinFolder < 0 {
		t.Fatalf("expected Pin this folder in folder menu")
	}
	m, _ = m.runMenu(foundPinFolder)
	if !m.isPinned(root) {
		t.Fatalf("expected root to be pinned via folder menu, pins=%v", m.Pins())
	}
}

func TestPinsAddWhileCollapsedKeepsTreeCursorAndSkipsSep(t *testing.T) {
	root, alpha, beta, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24
	m = m.pinPath(alpha)
	m = m.togglePinsCollapsed()
	if !m.nav.pinsCollapsed {
		t.Fatal("expected pinsCollapsed=true")
	}

	// Place cursor on a tree node while collapsed.
	treeSideIdx := m.pinHeaderCount() + 1
	if treeSideIdx >= m.sideLen() {
		treeSideIdx = m.pinHeaderCount()
	}
	rBefore, ok := m.sideRowAt(treeSideIdx)
	if !ok || rBefore.kind != sideTree {
		t.Fatalf("expected tree row at %d, got %+v", treeSideIdx, rBefore)
	}
	m.tcursor = treeSideIdx

	// Pinning beta expands the section and must keep m.tcursor on the same tree node.
	m = m.pinPath(beta)
	if m.nav.pinsCollapsed {
		t.Fatal("expected pinPath to expand pins section")
	}
	rAfter, ok := m.sideRowAt(m.tcursor)
	if !ok || rAfter.kind != sideTree || rAfter.node != rBefore.node {
		t.Fatalf("expected cursor to stay on tree node %v, got %+v (tcursor=%d)", rBefore.node.Path, rAfter, m.tcursor)
	}
}

func TestPinsOpenCurrentDirExitsActiveSearch(t *testing.T) {
	root, _, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 24
	m = m.pinPath(root)

	// Simulate an active search in root.
	m.search = &searchState{query: "readme", active: true}
	if !m.searching() {
		t.Fatal("expected searching()=true")
	}

	m = m.openPin(0)
	if m.searching() {
		t.Fatal("expected openPin on current dir to exit active search")
	}
	if IndexOf(m.entries, "alpha") < 0 {
		t.Fatal("expected normal directory listing restored after exiting search")
	}
}

func TestPinsClickHeaderArrowWhenScrolledStaysAtTop(t *testing.T) {
	root, alpha, _, pinsFile := setupPinsFixture(t)
	m := New(root).WithPinsPath(pinsFile)
	m.width, m.height = 100, 10
	m = m.pinPath(alpha)

	// Move cursor to bottom of tree, then scroll viewport back to top.
	m.tcursor = m.sideLen() - 1
	m.toffset = 0

	// Toggle via treeToggle(0) (same path as clicking treeArrowID(0)).
	m = m.treeToggle(0)
	if m.tcursor != 0 || m.toffset != 0 || !m.nav.pinsCollapsed {
		t.Fatalf("expected tcursor=0 toffset=0 collapsed=true, got tcursor=%d toffset=%d collapsed=%v",
			m.tcursor, m.toffset, m.nav.pinsCollapsed)
	}
}

func TestPinsUnpinEarlierItemKeepsCursorOnSamePin(t *testing.T) {
	root, alpha, beta, pinsFile := setupPinsFixture(t)
	gamma := filepath.Join(root, "gamma")
	if err := os.MkdirAll(gamma, 0o755); err != nil {
		t.Fatal(err)
	}
	m := New(root).WithPinsPath(pinsFile)
	m = m.pinPath(alpha).pinPath(beta).pinPath(gamma)
	m.tcursor = 2 // beta

	m = m.unpinPath(alpha)
	if m.tcursor != 1 {
		t.Fatalf("expected cursor to follow beta to index 1, got %d", m.tcursor)
	}
	r, ok := m.sideRowAt(m.tcursor)
	if !ok || r.kind != sidePin || m.nav.pins[r.pinIdx] != beta {
		t.Fatalf("expected cursor on beta, got %+v", r)
	}
}

func TestSidebarTargetsAndCopyPathWithPins(t *testing.T) {
	origDetect := sysDetect
	origCopy := sysCopyClipboard
	origWinClip := setWinClipboard
	t.Cleanup(func() {
		sysDetect = origDetect
		sysCopyClipboard = origCopy
		setWinClipboard = origWinClip
	})
	var copied string
	sysDetect = func() opener.Sys { return opener.Sys{Kind: opener.KindGUI} }
	sysCopyClipboard = func(_ context.Context, _ opener.Sys, text string) error {
		copied = text
		return nil
	}
	setWinClipboard = func(string) {}

	root, alpha, beta, pinsFile := setupPinsFixture(t)
	m := sized(New(root).WithPinsPath(pinsFile), 100, 24)
	m = m.pinPath(alpha)
	m = m.pinPath(beta)
	m.focus = paneTree

	// 1. Focused on a pinned folder (sidePin at index 1 -> alpha)
	m.tcursor = 1
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.clip == nil || m.clip.mode != fileops.Copy || len(m.clip.paths) != 1 || m.clip.paths[0] != alpha {
		t.Fatalf("Ctrl+C on pin: clip=%+v, want [%s]", m.clip, alpha)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	if m.clip == nil || m.clip.mode != fileops.Move || len(m.clip.paths) != 1 || m.clip.paths[0] != alpha {
		t.Fatalf("Ctrl+X on pin: clip=%+v, want [%s]", m.clip, alpha)
	}
	var cmd tea.Cmd
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
	if cmd == nil {
		t.Fatal("Alt+C on pin returned nil cmd")
	}
	copied = ""
	_ = cmd()
	if copied != alpha {
		t.Fatalf("Alt+C on pin copied %q, want %q", copied, alpha)
	}

	// 2. Focused on a tree node while pins are present (last tree row, where tcursor >= len(trows))
	lastIdx := m.sideLen() - 1
	lastRow, ok := m.sideRowAt(lastIdx)
	if !ok || lastRow.kind != sideTree || lastRow.node.Parent == nil {
		t.Fatalf("expected non-root tree row at lastIdx=%d, got %+v ok=%v", lastIdx, lastRow, ok)
	}
	m.tcursor = lastIdx
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if m.clip == nil || len(m.clip.paths) != 1 || m.clip.paths[0] != lastRow.node.Path {
		t.Fatalf("Ctrl+C on last tree row with pins: clip=%+v, want [%s]", m.clip, lastRow.node.Path)
	}
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
	copied = ""
	if cmd != nil {
		_ = cmd()
	}
	if copied != lastRow.node.Path {
		t.Fatalf("Alt+C on last tree row copied %q, want %q", copied, lastRow.node.Path)
	}

	// 3. Focused on Pinned header: targets() is nil, copyPathShortcut falls back to m.dir
	m.tcursor = 0
	if got := m.targets(); len(got) != 0 {
		t.Fatalf("targets on pin header = %v, want nil", got)
	}
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
	copied = ""
	if cmd != nil {
		_ = cmd()
	}
	if copied != m.dir {
		t.Fatalf("Alt+C on pin header copied %q, want m.dir=%q", copied, m.dir)
	}
}

func TestRenameFolderSyncsPins(t *testing.T) {
	root, alpha, _, pinsFile := setupPinsFixture(t)
	nested := filepath.Join(alpha, "sub")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	m := sized(New(root).WithPinsPath(pinsFile), 100, 24)
	m = m.pinPath(alpha)
	m = m.pinPath(nested)

	prevPins := m.nav.pins
	m = m.openRename(alpha)
	m.rename.input = newInput("alpha-renamed", len("alpha-renamed"))
	m = m.confirmRename()

	newAlpha := filepath.Join(root, "alpha-renamed")
	newNested := filepath.Join(newAlpha, "sub")
	got := m.Pins()
	if len(got) != 2 || got[0] != newAlpha || got[1] != newNested {
		t.Fatalf("pins after rename = %v, want [%s %s]", got, newAlpha, newNested)
	}
	// Value semantics: previous slice must not be mutated in place.
	if prevPins[0] != alpha || prevPins[1] != nested {
		t.Fatalf("previous pins slice mutated: %v", prevPins)
	}
	// Persistence: saved to disk.
	diskPins, err := config.LoadPins(pinsFile)
	if err != nil {
		t.Fatalf("LoadPins: %v", err)
	}
	if len(diskPins) != 2 || diskPins[0] != newAlpha || diskPins[1] != newNested {
		t.Fatalf("disk pins = %v, want [%s %s]", diskPins, newAlpha, newNested)
	}
}

func TestSidebarAltEnterOpensProperties(t *testing.T) {
	root, alpha, _, pinsFile := setupPinsFixture(t)
	m := sized(New(root).WithPinsPath(pinsFile), 100, 24)
	m = m.pinPath(alpha)
	m.focus = paneTree

	// 1. Alt+Enter on pin opens properties for that pinned folder.
	m.tcursor = 1
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if m.props == nil {
		t.Fatal("Alt+Enter on pinned folder did not open Properties")
	}
	if m.props.name != "alpha" {
		t.Fatalf("props.name = %q, want %q", m.props.name, "alpha")
	}
	m = m.closeProps()

	// 2. Alt+Enter on Pinned header does nothing.
	m.tcursor = 0
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if m.props != nil {
		t.Fatal("Alt+Enter on Pinned header should not open Properties")
	}

	// 3. Alt+Enter on tree node opens properties for that tree folder.
	treeIdx := m.pinHeaderCount() + len(m.trows) - 1
	r, ok := m.sideRowAt(treeIdx)
	if !ok || r.kind != sideTree {
		t.Fatalf("expected sideTree at %d", treeIdx)
	}
	m.tcursor = treeIdx
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if m.props == nil {
		t.Fatal("Alt+Enter on tree node did not open Properties")
	}
	if m.props.name != filepath.Base(r.node.Path) {
		t.Fatalf("props.name = %q, want %q", m.props.name, filepath.Base(r.node.Path))
	}
	m = m.closeProps()
}
