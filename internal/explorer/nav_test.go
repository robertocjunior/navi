package explorer

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
)

// navDrain runs the commands (including batches) until none is left.
func navDrain(m Model, cmd tea.Cmd) Model {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			var nc tea.Cmd
			m, nc = m.Update(msg)
			queue = append(queue, nc)
		}
	}
	return m
}

func altKey(m Model, t tea.KeyType) Model {
	m, _ = m.Update(tea.KeyMsg{Type: t, Alt: true})
	return m
}

func cursorName(m Model) string {
	if m.cursor < len(m.entries) {
		return m.entries[m.cursor].Name
	}
	return ""
}

func listNames(m Model) []string {
	var out []string
	for _, e := range m.entries {
		out = append(out, entryName(e))
	}
	return out
}

func writeSized(t *testing.T, p string, n int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, n), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---------- Back / Forward / Up ----------

func TestHistoryKeyboard(t *testing.T) {
	d := mkTree(t)
	alpha, sub1 := filepath.Join(d, "alpha"), filepath.Join(d, "alpha", "sub1")
	m := sized(New(d), 100, 30)
	if len(m.nav.back) != 0 {
		t.Fatal("initial history should be empty")
	}
	m.cursor = IndexOf(m.entries, "alpha")
	m = key(m, "enter")
	m.cursor = IndexOf(m.entries, "sub1")
	m = key(m, "enter")
	if m.dir != sub1 || len(m.nav.back) != 2 {
		t.Fatalf("dir=%s back=%v", m.dir, m.nav.back)
	}
	// refreshing (same folder) does not push
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF5})
	if len(m.nav.back) != 2 {
		t.Fatalf("F5 pushed: %v", m.nav.back)
	}
	m = altKey(m, tea.KeyLeft)
	if m.dir != alpha || cursorName(m) != "sub1" {
		t.Fatalf("Alt+←: dir=%s cursor=%s", m.dir, cursorName(m))
	}
	m = altKey(m, tea.KeyLeft)
	if m.dir != d || cursorName(m) != "alpha" {
		t.Fatalf("Alt+← 2: dir=%s cursor=%s", m.dir, cursorName(m))
	}
	m = altKey(m, tea.KeyLeft) // nothing further back
	if m.dir != d {
		t.Fatal("went back past the start")
	}
	m = altKey(m, tea.KeyRight)
	if m.dir != alpha || cursorName(m) != "sub1" || len(m.nav.fwd) != 1 {
		t.Fatalf("Alt+→: dir=%s cursor=%s fwd=%v", m.dir, cursorName(m), m.nav.fwd)
	}
	// navigating to another folder clears Forward
	m.cursor = IndexOf(m.entries, "sub2")
	m = key(m, "enter")
	if len(m.nav.fwd) != 0 {
		t.Errorf("new navigation did not clear Forward: %v", m.nav.fwd)
	}
	// Alt+↑ goes up (and focuses the folder it came from); Back reverts it
	m = altKey(m, tea.KeyUp)
	if m.dir != alpha || cursorName(m) != "sub2" {
		t.Fatalf("Alt+↑: dir=%s cursor=%s", m.dir, cursorName(m))
	}
	m = altKey(m, tea.KeyLeft)
	if m.dir != filepath.Join(alpha, "sub2") {
		t.Errorf("back after going up: %s", m.dir)
	}
}

func TestHistoryDeletedFolder(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	m = m.navigate(filepath.Join(d, "beta"), "", false)
	m = m.navigate(d, "", false)
	if err := os.Remove(filepath.Join(d, "beta")); err != nil {
		t.Fatal(err)
	}
	m = m.navigate(filepath.Join(d, "alpha"), "", false)
	m = altKey(m, tea.KeyLeft) // d
	m = altKey(m, tea.KeyLeft) // beta: no longer exists
	if m.dir != d || !m.msgErr {
		t.Errorf("dir=%s err=%v", m.dir, m.msgErr)
	}
	if len(m.nav.back) != 1 || m.nav.back[0].dir != d {
		t.Errorf("invalid entry stayed in the history: %v", m.nav.back)
	}
}

func TestHistoryMouse(t *testing.T) {
	d := mkTree(t)
	alpha := filepath.Join(d, "alpha")
	m := sized(New(d), 100, 30)
	m = m.navigate(alpha, "", false)
	v := ansi.Strip(render(m))
	row1 := strings.Split(v, "\n")[1]
	if !strings.Contains(row1, "◀") || !strings.Contains(row1, "▶") || !strings.Contains(row1, "▲") {
		t.Fatalf("buttons missing from the header:\n%s", row1)
	}
	m = click(t, m, m.histBtnID("back"))
	if m.dir != d {
		t.Fatalf("← at the top: %s", m.dir)
	}
	render(m)
	m = click(t, m, m.histBtnID("fwd"))
	if m.dir != alpha {
		t.Fatalf("→ at the top: %s", m.dir)
	}
	render(m)
	m = click(t, m, m.histBtnID("up"))
	if m.dir != d || cursorName(m) != "alpha" {
		t.Fatalf("↑ at the top: %s", m.dir)
	}
	// mouse side buttons
	m, _ = m.Update(tea.MouseMsg{X: 60, Y: 5, Button: tea.MouseButtonBackward, Action: tea.MouseActionPress})
	if m.dir != alpha {
		t.Fatalf("mouse Back button: %s", m.dir)
	}
	m, _ = m.Update(tea.MouseMsg{X: 60, Y: 5, Button: tea.MouseButtonForward, Action: tea.MouseActionPress})
	if m.dir != d {
		t.Fatalf("mouse Forward button: %s", m.dir)
	}
	// disabled: clicking → with nothing to go forward to does nothing
	render(m)
	m = click(t, m, m.histBtnID("fwd"))
	if m.dir != d {
		t.Error("disabled → navigated")
	}
}

// ---------- sort by column ----------

func mkSortTree(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	writeSized(t, filepath.Join(d, "b.txt"), 300)
	writeSized(t, filepath.Join(d, "a.txt"), 100)
	writeSized(t, filepath.Join(d, "C.txt"), 200)
	writeSized(t, filepath.Join(d, "large", "x", "y.bin"), 3000)
	writeSized(t, filepath.Join(d, "medium", "m.bin"), 1000)
	writeSized(t, filepath.Join(d, "small", "p.bin"), 10)
	old := time.Now().Add(-48 * time.Hour)
	for i, n := range []string{"C.txt", "a.txt", "b.txt"} { // C oldest, b newest
		ts := old.Add(time.Duration(i) * time.Hour)
		if err := os.Chtimes(filepath.Join(d, n), ts, ts); err != nil {
			t.Fatal(err)
		}
	}
	return d
}

func TestSortByColumn(t *testing.T) {
	d := mkSortTree(t)
	m := sized(New(d), 120, 30)
	if got := strings.Join(listNames(m), ","); got != "..,large,medium,small,a.txt,b.txt,C.txt" {
		t.Fatalf("initial order: %s", got)
	}
	if m.sortMark(sortName) != " ▲" || m.sortMark(sortDate) != "" {
		t.Error("▲ indicator missing on Name")
	}
	if v := ansi.Strip(render(m)); !strings.Contains(v, " ▲") {
		t.Error("▲ indicator not rendered")
	}
	// selection and cursor survive sorting
	m.cursor = IndexOf(m.entries, "a.txt")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "b.txt")
	m.fix()

	m = click(t, m, m.sortID(sortName)) // reverses
	if got := strings.Join(listNames(m), ","); got != "..,small,medium,large,C.txt,b.txt,a.txt" {
		t.Fatalf("name ▼: %s", got)
	}
	if v := ansi.Strip(render(m)); !strings.Contains(v, " ▼") || m.sortMark(sortName) != " ▼" {
		t.Error("▼ indicator missing")
	}
	if cursorName(m) != "b.txt" || !m.marked["a.txt"] || len(m.marked) != 1 {
		t.Errorf("cursor=%s marked=%v", cursorName(m), m.marked)
	}

	m = click(t, m, m.sortID(sortDate))
	files := func() string { return strings.Join(listNames(m)[4:], ",") }
	if files() != "C.txt,a.txt,b.txt" {
		t.Errorf("modified ▲: %s", files())
	}
	render(m)
	m = click(t, m, m.sortID(sortDate))
	if files() != "b.txt,a.txt,C.txt" || listNames(m)[0] != ".." {
		t.Errorf("modified ▼: %v", listNames(m))
	}
	if cursorName(m) != "b.txt" {
		t.Errorf("cursor lost: %s", cursorName(m))
	}

	// the sort order persists when navigating
	m = m.navigate(filepath.Join(d, "large"), "", false)
	m = m.navigate(d, "", false)
	if m.nav.sortBy != sortDate || !m.nav.sortDesc || files() != "b.txt,a.txt,C.txt" {
		t.Errorf("sort order did not persist: %v", listNames(m))
	}
}

func TestSortSearchResults(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "photo")
	render(m)
	m = click(t, m, m.sortID(sortSize))
	render(m)
	m = click(t, m, m.sortID(sortSize)) // largest first
	got := listNames(m)
	if len(got) < 3 || got[0] != "photos" || got[1] != "photo02.png" || got[2] != "photo01.png" {
		t.Errorf("search by size ▼ (folders first): %v", got)
	}
	if !m.searching() {
		t.Error("sorting left the search")
	}
	render(m)
	m = click(t, m, m.sortID(sortLoc))
	if m.nav.sortBy != sortLoc {
		t.Error("Folder column does not sort")
	}
}

// ---------- type-ahead ----------

func TestTypeAhead(t *testing.T) {
	d := t.TempDir()
	for _, n := range []string{"Ångström", "beta"} {
		if err := os.Mkdir(filepath.Join(d, n), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, n := range []string{"abc.txt", "abd.txt", "Bola.txt", "q.txt", "2025.log"} {
		writeSized(t, filepath.Join(d, n), 1)
	}
	m := sized(New(d), 100, 30)
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	typ := func(s string) {
		var cmd tea.Cmd
		m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(s)})
		if cmd != nil {
			if _, quit := cmd().(tea.QuitMsg); quit {
				t.Fatalf("%q quit the program", s)
			}
		}
		now = now.Add(100 * time.Millisecond)
	}
	typ("a") // "Ångström" (ignoring accents / case) is the first
	if cursorName(m) != "Ångström" {
		t.Fatalf("a: %s", cursorName(m))
	}
	typ("b")
	typ("d") // "abd" accumulated
	if cursorName(m) != "abd.txt" {
		t.Fatalf("abd: %s", cursorName(m))
	}
	now = now.Add(2 * time.Second) // a pause clears the text
	typ("b")                       // searches from the current item (as in Windows)
	if cursorName(m) != "Bola.txt" {
		t.Fatalf("b after the pause: %s", cursorName(m))
	}
	typ("b") // same letter: next item starting with b (wraps around)
	if cursorName(m) != "beta" {
		t.Fatalf("bb: %s", cursorName(m))
	}
	typ("b")
	if cursorName(m) != "Bola.txt" {
		t.Fatalf("bbb: %s", cursorName(m))
	}
	now = now.Add(2 * time.Second)
	typ("q") // q no longer quits in the list: goes to q.txt
	if cursorName(m) != "q.txt" {
		t.Fatalf("q: %s", cursorName(m))
	}
	now = now.Add(2 * time.Second)
	typ("2")
	if cursorName(m) != "2025.log" {
		t.Fatalf("2: %s", cursorName(m))
	}
	// "." continues text already started (does not toggle hidden files)
	now = now.Add(2 * time.Second)
	typ("a")
	typ("b")
	typ("c")
	typ(".")
	if cursorName(m) != "abc.txt" || m.showHidden {
		t.Fatalf("abc.: cursor=%s hidden=%v", cursorName(m), m.showHidden)
	}
	// arrows, Home and End still work
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyHome})
	if m.cursor != 0 {
		t.Error("Home")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	if m.cursor != len(m.entries)-1 {
		t.Error("End")
	}
	// in the tree the old letter keys still work (j moves down)
	m = key(m, "tab")
	tc := m.tcursor
	m = key(m, "j")
	if m.tcursor != tc+1 {
		t.Errorf("j in the tree: %d → %d", tc, m.tcursor)
	}
}

// ---------- address bar ----------

func TestAddressKeyboard(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	if m.nav.addr == nil {
		t.Fatal("Ctrl+L did not open the address")
	}
	in := m.nav.addr.input
	if in.String() != d || in.selA != 0 || in.selB != len([]rune(d)) {
		t.Fatalf("field: %q sel=%d-%d", in.String(), in.selA, in.selB)
	}
	// typing replaces the selection; path relative to the current folder
	m = typeText(m, "alpha/sub1")
	m = key(m, "enter")
	if m.nav.addr != nil || m.dir != filepath.Join(d, "alpha", "sub1") {
		t.Fatalf("relative: addr=%v dir=%s", m.nav.addr != nil, m.dir)
	}
	if len(m.nav.back) != 1 {
		t.Error("address did not enter the history")
	}
	// file: goes to its folder with the file focused
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = typeText(m, filepath.Join(d, "file.txt"))
	m = key(m, "enter")
	if m.dir != d || cursorName(m) != "file.txt" {
		t.Fatalf("file: dir=%s cursor=%s", m.dir, cursorName(m))
	}
	// missing: error, and the field stays open
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = typeText(m, "/does/not/exist/xyz")
	m = key(m, "enter")
	if m.nav.addr == nil || !m.msgErr || m.dir != d || m.msg != "Couldn't find “/does/not/exist/xyz”" {
		t.Fatalf("missing: addr=%v err=%v dir=%s msg=%q", m.nav.addr != nil, m.msgErr, m.dir, m.msg)
	}
	// keys such as "q" and "?" go to the field
	m = typeText(m, "q?")
	if !strings.HasSuffix(m.nav.addr.input.String(), "xyzq?") || m.helpOpen {
		t.Errorf("field: %q", m.nav.addr.input.String())
	}
	// pasting goes to the field (does not paste files)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("!"), Paste: true})
	if !strings.HasSuffix(m.nav.addr.input.String(), "q?!") {
		t.Errorf("paste: %q", m.nav.addr.input.String())
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.nav.addr != nil || m.dir != d {
		t.Error("Esc did not cancel")
	}
	// "~"
	home, err := os.UserHomeDir()
	if err == nil {
		m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
		m = typeText(m, "~")
		m = key(m, "enter")
		if m.dir != filepath.Clean(home) {
			t.Errorf("~: %s", m.dir)
		}
	}
}

func TestAddressWindowsPaths(t *testing.T) {
	oldWSL, oldConv := navIsWSL, navWslpath
	t.Cleanup(func() { navIsWSL, navWslpath = oldWSL, oldConv })
	navIsWSL = func() bool { return true }
	navWslpath = func(string) (string, error) { return "", errors.New("no wslpath") }
	t.Setenv("WSL_DISTRO_NAME", "Ubuntu")
	t.Setenv("HOME", "/home/user")
	m := New(t.TempDir())
	m.dir = "/home/user/proj"
	for in, want := range map[string]string{
		`C:\dev\x`:                             "/mnt/c/dev/x",
		`C:/dev`:                               "/mnt/c/dev",
		`D:`:                                   "/mnt/d",
		`"C:\Program Files\App"`:               "/mnt/c/Program Files/App",
		`\\wsl.localhost\Ubuntu\home\user\doc`: "/home/user/doc",
		`\\wsl$\ubuntu\etc`:                    "/etc",
		`~/docs`:                               "/home/user/docs",
		`../other`:                             "/home/user/other",
		`/usr/bin`:                             "/usr/bin",
	} {
		got, err := m.resolveAddr(in)
		if err != nil || got != want {
			t.Errorf("%s → %q (%v), want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{`\\wsl.localhost\Debian\home`, `\\server\share`, ``} {
		if _, err := m.resolveAddr(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	// with wslpath available, its answer is used
	navWslpath = func(p string) (string, error) { return "/mnt/wsl/" + p[:1], nil }
	if got, _ := m.resolveAddr(`E:\x`); got != "/mnt/wsl/E" {
		t.Errorf("wslpath not used: %s", got)
	}
	// outside WSL, "C:\x" is just a relative name
	navIsWSL = func() bool { return false }
	if got, _ := m.resolveAddr(`C:\x`); got != filepath.Join(m.dir, `C:\x`) {
		t.Errorf("outside WSL: %s", got)
	}
}

func TestAddressMouse(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	m = click(t, m, m.addrAreaID())
	if m.nav.addr == nil {
		t.Fatal("clicking next to the path did not open the address")
	}
	v := render(m)
	if !strings.Contains(ansi.Strip(strings.Split(v, "\n")[1]), d) {
		t.Errorf("field does not show the path: %q", ansi.Strip(strings.Split(v, "\n")[1]))
	}
	// clicking the field does not close it
	m = click(t, m, m.addrFieldID())
	if m.nav.addr == nil {
		t.Fatal("clicking the field closed it")
	}
	// clicking outside cancels, and the click counts (selects the item)
	beta := IndexOf(m.entries, "beta")
	m = click(t, m, m.rowID(beta-m.offset))
	if m.nav.addr != nil || cursorName(m) != "beta" || m.dir != d {
		t.Errorf("click outside: addr=%v cursor=%s", m.nav.addr != nil, cursorName(m))
	}
}

func TestTopBarAndFileMenu(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 30)
	m = m.SetUpdateAvailable("v0.5.0")
	v := ansi.Strip(render(m))
	lines := strings.Split(v, "\n")
	if !strings.Contains(lines[0], "navi") || !strings.Contains(lines[0], i18n.T("menu.file")) || !strings.Contains(lines[0], "v0.5.0") {
		t.Fatalf("top bar missing expected items: %q", lines[0])
	}

	// Clicking File opens the File dropdown
	m = click(t, m, m.fileMenuBtnID())
	if m.menu == nil {
		t.Fatal("File button did not open menu")
	}
	m, cmd := choose(t, m, i18n.T("menu.settings"))
	if cmd == nil {
		t.Fatal("Settings menu item did not emit command")
	}
	if _, ok := cmd().(OpenSettingsMsg); !ok {
		t.Fatalf("expected OpenSettingsMsg, got %T", cmd())
	}

	// Clicking update badge emits OpenUpdaterMsg{UseCached: true}
	render(m)
	m, cmd = m.Update(tea.MouseMsg{X: zone.Get(m.updateBadgeID()).StartX + 1, Y: 0, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if cmd == nil {
		t.Fatal("update badge click did not emit command")
	}
	if umsg, ok := cmd().(OpenUpdaterMsg); !ok || !umsg.UseCached {
		t.Fatalf("expected OpenUpdaterMsg{UseCached:true}, got %#v", cmd())
	}

	// Alt+, opens settings
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(","), Alt: true})
	if cmd == nil {
		t.Fatal("Alt+, did not emit command")
	}
	if _, ok := cmd().(OpenSettingsMsg); !ok {
		t.Fatalf("expected OpenSettingsMsg on Alt+,, got %T", cmd())
	}
}

func TestAddressTabCompletes(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = typeText(m, "al")
	m = key(m, "tab")
	if got := m.nav.addr.input.String(); got != "alpha/" {
		t.Fatalf("Tab: %q", got)
	}
	m = typeText(m, "s")
	m = key(m, "tab") // sub1 and sub2: completes the common part ("sub")
	if got := m.nav.addr.input.String(); got != "alpha/sub" {
		t.Fatalf("Tab common part: %q", got)
	}
	m = key(m, "tab") // nothing to add: lists the options
	if m.msg != "2 folders: sub1, sub2" {
		t.Errorf("options: %q", m.msg)
	}
	m = typeText(m, "2")
	m = key(m, "enter")
	if m.dir != filepath.Join(d, "alpha", "sub2") {
		t.Errorf("dir=%s", m.dir)
	}
}

// ---------- folder sizes ----------

func TestFolderSizes(t *testing.T) {
	d := mkSortTree(t)
	m := sized(New(d), 120, 30)
	if s := m.folderSizeText(m.entries[IndexOf(m.entries, "large")]); s != "" {
		t.Fatalf("outside Size mode the folder showed %q", s)
	}
	m.cursor = IndexOf(m.entries, "large")
	m.fix()
	render(m)
	m, cmd := m.Update(clickMsg(t, m.sortID(sortSize)))
	if cmd == nil || !m.nav.dsRunning {
		t.Fatal("computation did not start")
	}
	if v := ansi.Strip(m.View()); !strings.Contains(v, "…") {
		t.Error("folders without “…” while computing")
	}
	m = navDrain(m, cmd)
	if m.nav.dsRunning {
		t.Error("computation did not finish")
	}
	if got := strings.Join(listNames(m), ","); got != "..,small,medium,large,a.txt,C.txt,b.txt" {
		t.Errorf("size ▲: %s", got)
	}
	if cursorName(m) != "large" {
		t.Errorf("cursor left the item: %s", cursorName(m))
	}
	v := ansi.Strip(render(m))
	if !strings.Contains(v, HumanSize(3000)) || !strings.Contains(v, HumanSize(1000)) || m.sortMark(sortSize) != " ▲" {
		t.Errorf("sizes not shown:\n%s", v)
	}
	m = click(t, m, m.sortID(sortSize))
	if got := strings.Join(listNames(m), ","); got != "..,large,medium,small,b.txt,C.txt,a.txt" {
		t.Errorf("size ▼: %s", got)
	}
	// going back to Name hides the folder sizes
	render(m)
	m = click(t, m, m.sortID(sortName))
	if s := m.folderSizeText(m.entries[IndexOf(m.entries, "large")]); s != "" {
		t.Errorf("size while sorted by name: %q", s)
	}
}

func TestFolderSizesDropStaleResults(t *testing.T) {
	d := mkSortTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	m, old := m.Update(clickMsg(t, m.sortID(sortSize)))
	// changes folder before the computation finishes
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = navDrain(m, cmd)
	m = typeText(m, "large")
	m, cmd = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = navDrain(m, cmd)
	m = navDrain(m, old) // answers for the previous folder arrive late
	if _, ok := m.nav.dsizes["medium"]; ok {
		t.Errorf("stale result applied: %v", m.nav.dsizes)
	}
	if v, ok := m.nav.dsizes["x"]; !ok || v != 3000 {
		t.Errorf("new folder: %v", m.nav.dsizes)
	}
}

func TestFolderSizesSkipVirtualFolders(t *testing.T) {
	ch := make(chan tea.Msg, 4)
	go dirSizes(context.Background(), 7, "/", []string{"proc"}, ch)
	select {
	case msg := <-ch:
		if r := msg.(navSizeMsg); r.size != -1 {
			t.Errorf("/proc was walked: %+v", r)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("hung on /proc")
	}
}

// ---------- layout ----------

func TestNavFitsOnScreen(t *testing.T) {
	d := mkTree(t)
	m := New(filepath.Join(d, "alpha", "sub1"))
	m.nav.sortBy, m.nav.sortDesc, m.nav.sortSet = sortSize, true, true
	for _, open := range []bool{false, true} {
		if open {
			m = m.openAddr()
		}
		for _, sz := range [][2]int{{200, 50}, {80, 24}, {49, 10}, {40, 10}, {35, 8}, {20, 5}, {10, 3}, {1, 1}} {
			m = sized(m, sz[0], sz[1])
			checkFits(t, zone.Scan(m.View()), sz[0], sz[1])
		}
	}
	if m = sized(m, 30, 10); m.histBtnsWidth() != 0 {
		t.Error("buttons should disappear on a narrow screen")
	}
}

// ---------- settings and translations ----------

func TestSortFollowsSettingsUntilClicked(t *testing.T) {
	c := config.Defaults()
	c.SortBy, c.SortDesc = "modified", true
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	d := mkSortTree(t)
	m := sized(New(d), 120, 30)
	files := func() string { return strings.Join(listNames(m)[4:], ",") }
	if m.nav.sortBy != sortDate || !m.nav.sortDesc || files() != "b.txt,a.txt,C.txt" || m.sortMark(sortDate) != " ▼" {
		t.Fatalf("configured default: %v", listNames(m))
	}
	// clicking the same column reverses the configured order
	render(m)
	m = click(t, m, m.sortID(sortDate))
	if m.nav.sortDesc || files() != "C.txt,a.txt,b.txt" {
		t.Errorf("click after default: %v", listNames(m))
	}
	// after a click, a settings change no longer overrides the user's choice
	c.SortBy, c.SortDesc = "name", true
	config.Set(c)
	m = m.navigate(filepath.Join(d, "large"), "", false)
	m = m.navigate(d, "", false)
	if m.nav.sortBy != sortDate || m.nav.sortDesc {
		t.Errorf("user choice lost: by=%v desc=%v", m.nav.sortBy, m.nav.sortDesc)
	}
	// a new list follows the settings
	m2 := sized(New(d), 120, 30)
	if got := strings.Join(listNames(m2), ","); got != "..,small,medium,large,C.txt,b.txt,a.txt" {
		t.Errorf("name ▼ from settings: %s", got)
	}
}

func TestSortBySizeFromSettingsComputesFolders(t *testing.T) {
	c := config.Defaults()
	c.SortBy = "size"
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	m, cmd := New(mkSortTree(t)).Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	if cmd == nil || !m.nav.dsRunning {
		t.Fatal("computation did not start")
	}
	m = navDrain(m, cmd)
	if got := strings.Join(listNames(m), ","); got != "..,small,medium,large,a.txt,C.txt,b.txt" {
		t.Errorf("size ▲ from settings: %s", got)
	}
}

func TestTypeAheadSettingOff(t *testing.T) {
	c := config.Defaults()
	c.TypeAhead = false
	config.Set(c)
	t.Cleanup(func() { config.Set(config.Defaults()) })
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	before := m.cursor
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")})
	if m.nav.ta != "" || m.cursor != before {
		t.Errorf("letters consumed with type_ahead off: ta=%q cursor=%s", m.nav.ta, cursorName(m))
	}
	if nm, _, ok := navKeyHook(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("b")}); ok || nm.nav.ta != "" {
		t.Error("nav hook consumed a letter")
	}
}

func TestNavHelpKeysAreTranslated(t *testing.T) {
	for _, h := range append(append([][2]string(nil), navHelp...), opsHelp...) {
		for _, cell := range h {
			if strings.HasPrefix(cell, "nav.") || strings.HasPrefix(cell, "ops.") {
				if i18n.T(cell) == cell {
					t.Errorf("help key %q has no translation", cell)
				}
			}
		}
	}
}

func TestAddressMessagesFollowTheLanguage(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlL})
	m = typeText(m, "   ")
	m = key(m, "enter")
	if m.msg != "Address: Type a path" {
		t.Errorf("empty: %q", m.msg)
	}
	i18n.SetLanguage("pt-BR")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	m = clearInput(m)
	m = typeText(m, "/does/not/exist")
	m = key(m, "enter")
	if m.msg != "não foi possível encontrar “/does/not/exist”" {
		t.Errorf("pt-BR: %q", m.msg)
	}
	m = clearInput(m)
	m = typeText(m, "alpha/s")
	m = key(m, "tab") // completes "sub"
	m = key(m, "tab") // lists the options
	if m.msg != "2 pastas: sub1, sub2" {
		t.Errorf("pt-BR Tab: %q", m.msg)
	}
}
