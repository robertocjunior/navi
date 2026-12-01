package explorer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	zone "github.com/lrstanley/bubblezone"
)

// mkTree creates:
//
//	d/alpha/sub1/  d/alpha/sub2/  d/beta/  d/.hidden/  d/file.txt (5 bytes)
func mkTree(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	for _, p := range []string{"alpha/sub1", "alpha/sub2", "beta", ".hidden"} {
		if err := os.MkdirAll(filepath.Join(d, p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(d, "file.txt"), []byte("12345"), 0o644); err != nil {
		t.Fatal(err)
	}
	return d
}

func sized(m Model, w, h int) Model {
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func key(m Model, k string) Model {
	var msg tea.KeyMsg
	switch k {
	case "tab":
		msg = tea.KeyMsg{Type: tea.KeyTab}
	case "up":
		msg = tea.KeyMsg{Type: tea.KeyUp}
	case "down":
		msg = tea.KeyMsg{Type: tea.KeyDown}
	case "left":
		msg = tea.KeyMsg{Type: tea.KeyLeft}
	case "right":
		msg = tea.KeyMsg{Type: tea.KeyRight}
	case "enter":
		msg = tea.KeyMsg{Type: tea.KeyEnter}
	case "backspace":
		msg = tea.KeyMsg{Type: tea.KeyBackspace}
	default:
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
	}
	m, _ = m.Update(msg)
	return m
}

// render does what the app does (zone.Scan) and waits for the async zone registration.
func render(m Model) string {
	v := zone.Scan(m.View())
	time.Sleep(40 * time.Millisecond)
	return v
}

func clickMsg(t *testing.T, id string) tea.MouseMsg {
	t.Helper()
	z := zone.Get(id)
	if z.IsZero() {
		t.Fatalf("zone %q not registered", id)
	}
	return tea.MouseMsg{X: z.StartX, Y: z.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease}
}

func click(t *testing.T, m Model, id string) Model {
	t.Helper()
	m, _ = m.Update(clickMsg(t, id))
	return m
}

func names(rows []*Node) []string {
	var out []string
	for _, n := range rows {
		out = append(out, n.Name)
	}
	return out
}

func treeIndex(m Model, path string) int {
	for i, n := range m.trows {
		if n.Path == path {
			return i
		}
	}
	return -1
}

func checkFits(t *testing.T, v string, w, h int) {
	t.Helper()
	lines := strings.Split(v, "\n")
	if len(lines) > h {
		t.Errorf("%dx%d: %d lines", w, h, len(lines))
	}
	for i, l := range lines {
		if lw := lipgloss.Width(l); lw > w {
			t.Errorf("%dx%d: line %d has width %d", w, h, i, lw)
		}
	}
}

// ---------- fs ----------

func TestReadEntriesOrderAndHidden(t *testing.T) {
	d := mkTree(t)
	es, err := ReadEntries(d, false)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, e := range es {
		got = append(got, e.Name)
	}
	if strings.Join(got, ",") != "alpha,beta,file.txt" {
		t.Errorf("order: %v", got)
	}
	es, _ = ReadEntries(d, true)
	if es[0].Name != ".hidden" {
		t.Errorf("hidden: %v", es[0].Name)
	}
}

func TestHumanSize(t *testing.T) {
	for in, want := range map[int64]string{0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 15 * 1024: "15 KB", 5 << 20: "5.0 MB", 3 << 30: "3.0 GB"} {
		if got := HumanSize(in); got != want {
			t.Errorf("HumanSize(%d) = %q, want %q", in, got, want)
		}
	}
}

func TestCrumbs(t *testing.T) {
	cs := Crumbs("/home/u/x")
	if len(cs) != 4 || cs[0].Path != "/" || cs[3].Path != "/home/u/x" || cs[3].Label != "x" {
		t.Errorf("%+v", cs)
	}
}

// ---------- tree ----------

func TestTreeReveal(t *testing.T) {
	d := mkTree(t)
	tr := NewTree(rootOf(d))
	n := tr.Reveal(filepath.Join(d, "alpha"))
	if n.Path != filepath.Join(d, "alpha") {
		t.Fatalf("node: %s", n.Path)
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if !p.Expanded {
			t.Errorf("ancestor %s not expanded", p.Path)
		}
	}
	rows := tr.Rows(n.Path)
	if rows[0] != tr.Root {
		t.Error("root is not the first row")
	}
	got := strings.Join(names(rows), ",")
	if !strings.Contains(got, "alpha,beta") {
		t.Errorf("siblings missing: %s", got)
	}
	if strings.Contains(got, ".hidden") {
		t.Error("hidden folder shown without ShowHidden")
	}
	if strings.Contains(got, "sub1") {
		t.Error("alpha should not be expanded")
	}
	tr.Expand(n)
	if got := strings.Join(names(tr.Rows(n.Path)), ","); !strings.Contains(got, "alpha,sub1,sub2,beta") {
		t.Errorf("after expanding: %s", got)
	}
}

func TestTreeHiddenOnPathShows(t *testing.T) {
	d := mkTree(t)
	tr := NewTree(rootOf(d))
	cur := filepath.Join(d, ".hidden")
	tr.Reveal(cur)
	if !strings.Contains(strings.Join(names(tr.Rows(cur)), ","), ".hidden") {
		t.Error("current hidden folder should show in the tree")
	}
}

func TestTreeExcludesFiles(t *testing.T) {
	d := mkTree(t)
	tr := NewTree(rootOf(d))
	n := tr.Reveal(d)
	tr.Expand(n)
	for _, c := range n.Children {
		if c.Name == "file.txt" {
			t.Error("file in the tree")
		}
	}
}

func TestTreeReloadKeepsExpansion(t *testing.T) {
	d := mkTree(t)
	tr := NewTree(rootOf(d))
	a := tr.Reveal(filepath.Join(d, "alpha"))
	tr.Expand(a)
	if err := os.Mkdir(filepath.Join(d, "gamma"), 0o755); err != nil {
		t.Fatal(err)
	}
	tr.Reload()
	got := strings.Join(names(tr.Rows(a.Path)), ",")
	if !strings.Contains(got, "sub1") || !strings.Contains(got, "gamma") {
		t.Errorf("reload: %s", got)
	}
}

// ---------- model / keyboard ----------

func TestListNavigationSyncsTree(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	if m.focus != paneList {
		t.Fatal("initial focus should be the list")
	}
	if m.trows[m.tcursor].Path != d {
		t.Errorf("tree is not on the current folder: %s", m.trows[m.tcursor].Path)
	}
	// enter alpha (cursor: "..", alpha, beta, file.txt)
	m = key(m, "down")
	m = key(m, "enter")
	if m.dir != filepath.Join(d, "alpha") {
		t.Fatalf("dir = %s", m.dir)
	}
	if m.trows[m.tcursor].Path != m.dir {
		t.Error("tree did not follow the navigation")
	}
	// go up: cursor returns to alpha
	m = key(m, "backspace")
	if m.dir != d || m.entries[m.cursor].Name != "alpha" {
		t.Errorf("go up: dir=%s cursor=%s", m.dir, m.entries[m.cursor].Name)
	}
}

func TestTreeKeyboard(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 40)
	m = key(m, "tab")
	if m.focus != paneTree {
		t.Fatal("tab did not switch focus")
	}
	// d is expanded; ↓ goes to alpha and opens it in the right pane
	m = key(m, "down")
	if m.dir != filepath.Join(d, "alpha") {
		t.Fatalf("↓ in the tree: dir=%s", m.dir)
	}
	// → expands alpha; → again goes to sub1
	m = key(m, "right")
	m = key(m, "right")
	if m.dir != filepath.Join(d, "alpha", "sub1") {
		t.Fatalf("→→: dir=%s", m.dir)
	}
	// ← goes to the parent (alpha); ← again collapses alpha
	m = key(m, "left")
	if m.dir != filepath.Join(d, "alpha") {
		t.Fatalf("←: dir=%s", m.dir)
	}
	m = key(m, "left")
	if treeIndex(m, filepath.Join(d, "alpha", "sub1")) != -1 {
		t.Error("← did not collapse alpha")
	}
	if m.trows[m.tcursor].Path != filepath.Join(d, "alpha") {
		t.Error("cursor left alpha when collapsing")
	}
}

func TestHiddenToggle(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	if IndexOf(m.entries, ".hidden") != -1 || treeIndex(m, filepath.Join(d, ".hidden")) != -1 {
		t.Fatal("hidden item visible by default")
	}
	m = key(m, ".")
	if IndexOf(m.entries, ".hidden") == -1 || treeIndex(m, filepath.Join(d, ".hidden")) == -1 {
		t.Error("'.' did not show hidden items in the list and tree")
	}
}

func TestRefresh(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	if err := os.WriteFile(filepath.Join(d, "new.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF5})
	if IndexOf(m.entries, "new.txt") == -1 {
		t.Error("F5 did not refresh the list")
	}
}

func TestSizeInList(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	v := render(m)
	if !strings.Contains(v, "5 B") {
		t.Error("size of file.txt missing")
	}
	if !strings.Contains(v, "Folders") || !strings.Contains(v, "Date modified") {
		t.Error("pane titles missing")
	}
}

func TestNoPermission(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	d := mkTree(t)
	locked := filepath.Join(d, "locked")
	if err := os.Mkdir(locked, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })
	m := sized(New(d), 100, 30)
	// from the list: stays put and shows an error
	m.cursor = IndexOf(m.entries, "locked")
	m = key(m, "enter")
	if m.dir != d || !m.msgErr {
		t.Errorf("list: dir=%s err=%v", m.dir, m.msgErr)
	}
	// from the tree: enters, shows an error and stays navigable
	m = key(m, "tab")
	idx := treeIndex(m, locked)
	if idx < 0 {
		t.Fatal("locked missing from the tree")
	}
	m = m.treeSelect(idx)
	if m.dir != locked || !m.msgErr {
		t.Errorf("tree: dir=%s err=%v", m.dir, m.msgErr)
	}
	m = key(m, "up")
	if m.dir == locked {
		t.Error("tree got stuck on the unreadable folder")
	}
}

// ---------- mouse ----------

func TestTreeClicks(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 40)
	render(m)
	beta := treeIndex(m, filepath.Join(d, "beta"))
	m = click(t, m, m.treeRowID(beta-m.toffset))
	if m.dir != filepath.Join(d, "beta") || m.focus != paneTree {
		t.Fatalf("tree click: dir=%s focus=%v", m.dir, m.focus)
	}
	// clicking the arrow of alpha expands without navigating
	render(m)
	alpha := treeIndex(m, filepath.Join(d, "alpha"))
	m = click(t, m, m.treeArrowID(alpha-m.toffset))
	if treeIndex(m, filepath.Join(d, "alpha", "sub1")) == -1 {
		t.Error("arrow did not expand alpha")
	}
	if m.dir != filepath.Join(d, "beta") {
		t.Error("arrow click should not navigate")
	}
}

func TestListClicks(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)
	now := time.Unix(1000, 0)
	m.now = func() time.Time { return now }
	render(m)
	alpha := IndexOf(m.entries, "alpha")
	m = click(t, m, m.rowID(alpha))
	if m.cursor != alpha || m.dir != d {
		t.Fatal("single click should only select")
	}
	now = now.Add(100 * time.Millisecond)
	m = click(t, m, m.rowID(alpha))
	if m.dir != filepath.Join(d, "alpha") {
		t.Fatalf("double click did not enter: %s", m.dir)
	}
	// two slow clicks do not enter
	render(m)
	sub := IndexOf(m.entries, "sub1")
	m = click(t, m, m.rowID(sub))
	now = now.Add(time.Second)
	m = click(t, m, m.rowID(sub))
	if m.dir != filepath.Join(d, "alpha") {
		t.Error("slow clicks entered the folder")
	}
}

func TestBreadcrumbClick(t *testing.T) {
	d := mkTree(t)
	m := sized(New(filepath.Join(d, "alpha", "sub1")), 200, 30)
	render(m)
	cs := Crumbs(m.dir)
	m = click(t, m, m.crumbID(len(cs)-3)) // d
	if m.dir != d || m.entries[m.cursor].Name != "alpha" {
		t.Errorf("breadcrumb: dir=%s cursor=%s", m.dir, m.entries[m.cursor].Name)
	}
}

func TestWheelScrollsPaneUnderMouse(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < 100; i++ {
		if err := os.WriteFile(filepath.Join(d, strings.Repeat("f", 1+i%5)+string(rune('a'+i%26))+string(rune('a'+i/26))), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := sized(New(d), 100, 20)
	m, _ = m.Update(tea.MouseMsg{X: 80, Y: 5, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.offset != wheelStep {
		t.Errorf("wheel on the list: offset=%d", m.offset)
	}
	to := m.toffset
	m, _ = m.Update(tea.MouseMsg{X: 2, Y: 5, Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress})
	if m.offset != wheelStep || m.toffset > to {
		t.Errorf("wheel on the tree moved the list or did not scroll: offset=%d toffset=%d->%d", m.offset, to, m.toffset)
	}
}

// ---------- layout / security ----------

func TestFitsOnScreen(t *testing.T) {
	d := mkTree(t)
	m := New(filepath.Join(d, "alpha", "sub1"))
	for _, sz := range [][2]int{{200, 50}, {80, 24}, {49, 10}, {40, 10}, {20, 5}, {10, 3}, {1, 1}} {
		m = sized(m, sz[0], sz[1])
		checkFits(t, zone.Scan(m.View()), sz[0], sz[1])
	}
	if m = sized(m, 40, 10); m.sideWidth() != 0 {
		t.Error("sidebar should hide on a narrow terminal")
	}
}

func TestMaliciousNamesSanitized(t *testing.T) {
	d := t.TempDir()
	evil := []string{"a\x1b[9999zb", "c\x1b]0;title\x07d", "e\u009b2Jf", "g‮h"}
	for _, n := range evil {
		if err := os.Mkdir(filepath.Join(d, n), 0o755); err != nil {
			t.Skip("FS does not accept the name:", err)
		}
	}
	m := sized(New(d), 100, 20)
	m = m.navigate(filepath.Join(d, evil[0]), "", false) // shows in the breadcrumb too
	raw := m.View()
	for _, bad := range []string{"\x1b[9999z", "\x1b]0;", "\u009b", "‮", "\x07"} {
		if strings.Contains(raw, bad) {
			t.Errorf("View contains %q", bad)
		}
	}
	if !strings.Contains(zone.Scan(raw), "a[9999zb") {
		t.Error("sanitized name not shown")
	}
}

func TestLargeDirectory(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < 5000; i++ {
		f, err := os.Create(filepath.Join(d, "f"+strings.Repeat("x", i%7)+"-"+strconv.Itoa(i)))
		if err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	m := sized(New(d), 120, 40)
	start := time.Now()
	for i := 0; i < 20; i++ {
		_ = m.View()
	}
	if el := time.Since(start) / 20; el > 50*time.Millisecond {
		t.Errorf("slow View: %v", el)
	}
	loaded := 0
	for _, e := range m.entries {
		if e.infoLoaded {
			loaded++
		}
	}
	if loaded > m.paneRows() {
		t.Errorf("metadata loaded for %d entries (visible only: %d)", loaded, m.paneRows())
	}
}
