package explorer

// QA v0.5: interactions between the new top bar / copy-path / help and the
// existing features (search, menus, drag selection rows).

import (
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
	zone "github.com/lrstanley/bubblezone"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/opener"
)

// Mouse rows map to the item drawn on that screen line after the top-bar change.
func TestQAV05ListRowAtMatchesDrawnRows(t *testing.T) {
	d := mkSearchTree(t)
	for _, sz := range [][2]int{{80, 24}, {200, 50}} {
		m := sized(New(d), sz[0], sz[1])
		lines := strings.Split(render(m), "\n")
		for i, e := range m.entries {
			if e.Parent || i >= m.paneRows() {
				continue
			}
			screenRow := -1
			for y, l := range lines {
				// the list column starts after the sidebar separator
				col := ansi.Strip(l)
				if idx := strings.Index(col, "│"); idx >= 0 && strings.Contains(col[idx:], e.Name) {
					screenRow = y
				}
			}
			if screenRow < 0 {
				continue
			}
			got, ok := m.listRowAt(tea.MouseMsg{X: m.sideWidth() + 8, Y: screenRow})
			if !ok || got != m.offset+i {
				t.Errorf("%dx%d: %q drawn on line %d, listRowAt=%d ok=%v, want %d", sz[0], sz[1], e.Name, screenRow, got, ok, m.offset+i)
			}
		}
		// the top bar, path row and pane titles are never part of the item area
		for y := 0; y < listTop; y++ {
			if _, ok := m.listRowAt(tea.MouseMsg{X: m.sideWidth() + 8, Y: y}); ok {
				t.Errorf("%dx%d: row %d (header) accepted as list item", sz[0], sz[1], y)
			}
		}
	}
}

// Drag selection starting on the first item selects exactly the rows covered.
func TestQAV05DragSelectsRowsUnderPointer(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 100, 30)
	render(m)
	a, b := IndexOf(m.entries, "docs"), IndexOf(m.entries, "notes.txt")
	if a < 0 || b < 0 {
		t.Fatal("fixture entries missing")
	}
	x := m.sideWidth() + 8
	m, _ = m.Update(tea.MouseMsg{X: x, Y: listTop + a, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: x + 5, Y: listTop + b, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m, _ = m.Update(tea.MouseMsg{X: x + 5, Y: listTop + b, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	for i := a; i <= b; i++ {
		if !m.entries[i].Parent && !m.marked[m.entries[i].Name] {
			t.Errorf("%q not selected by the drag", m.entries[i].Name)
		}
	}
	if m.marked[m.entries[0].Name] && !m.entries[0].Parent {
		t.Error("row above the drag start was selected")
	}
}

// Help opened from the focused search box keeps the query and the results.
func TestQAV05HelpFromSearchKeepsSearch(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 100, 30)
	m = search(t, m, "photo")
	before := resultNames(m)
	if len(before) == 0 {
		t.Fatal("no results")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF1})
	if !m.helpOpen {
		t.Fatal("F1 in the search box did not open help")
	}
	// typed characters must not leak into the search box while help is open
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("zzz")})
	if got := m.search.input.String(); got != "photo" {
		t.Errorf("typing under the help changed the query: %q", got)
	}
	render(m)
	m = click(t, m, m.helpCloseID())
	if m.helpOpen || m.search == nil || m.search.input.String() != "photo" {
		t.Errorf("after closing help: open=%v search=%v", m.helpOpen, m.search)
	}
	if strings.Join(resultNames(m), ",") != strings.Join(before, ",") {
		t.Error("results changed after help")
	}
}

// With help open, clicking the File button / badge / other buttons only closes
// the help; it must not also trigger the click underneath.
func TestQAV05HelpSwallowsClicksUnderneath(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 30)
	m = m.SetUpdateAvailable("v9.9.9")
	render(m)
	fileBtn := zone.Get(m.fileMenuBtnID())
	if fileBtn.IsZero() {
		t.Fatal("File button zone missing")
	}
	m.helpOpen = true
	m, cmd := m.Update(tea.MouseMsg{X: fileBtn.StartX + 1, Y: fileBtn.StartY, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.menu != nil {
		t.Error("click on File with help open also opened the File menu")
	}
	if cmd != nil {
		t.Error("click with help open produced a command")
	}
}

// The File button is highlighted only while its own dropdown is open.
func TestQAV05FileMenuHighlightFlag(t *testing.T) {
	m := sized(New(mkTree(t)), 100, 30)
	render(m)
	m = click(t, m, m.fileMenuBtnID())
	if m.menu == nil || !m.fileMenuOpen {
		t.Fatal("File click did not open its dropdown")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.menu != nil {
		t.Fatal("Esc did not close the dropdown")
	}
	m = rclickItem(m, "file.txt")
	if m.menu == nil {
		t.Fatal("context menu did not open")
	}
	if m.fileMenuOpen {
		t.Error("File button flagged open while a context menu is shown")
	}
}

// Copy path from the search results copies the real path of the found item.
func TestQAV05CopyPathFromSearchResult(t *testing.T) {
	installSys(t, opener.DetectWith(envFor(false, map[string]string{"DISPLAY": ":0"}, "xclip")))
	copied := installFakeClipboard(t, nil)
	d := mkSearchTree(t)
	m := sized(New(d), 100, 30)
	m = search(t, m, "photo01")
	i := -1
	for k, e := range m.entries {
		if strings.Contains(e.Name, "photo01") {
			i = k
		}
	}
	if i < 0 {
		t.Fatalf("result missing: %v", resultNames(m))
	}
	m.cursor = i
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
	m = drain(m, cmd)
	want := filepath.Join(d, "docs", "photos", "photo01.png")
	if len(*copied) != 1 || (*copied)[0] != want {
		t.Errorf("copied %v, want %q (msg=%q)", *copied, want, m.msg)
	}
}

// Applying settings in-app (settings panel) must give the same screen as
// starting navi with those settings (what `navi --config` + relaunch does).
func TestQAV05ApplyConfigMatchesFreshStart(t *testing.T) {
	d := mkSearchTree(t)
	cases := map[string]func(c *config.Config){
		"sort size desc": func(c *config.Config) { c.SortBy, c.SortDesc = "size", true },
		"sort modified":  func(c *config.Config) { c.SortBy = "modified" },
		"show hidden":    func(c *config.Config) { c.ShowHidden = true },
		"narrow sidebar": func(c *config.Config) { c.SidebarWidth = 15 },
		"no sidebar":     func(c *config.Config) { c.ShowSidebar = false },
		"iso dates":      func(c *config.Config) { c.DateFormat = "iso" },
		"decimal units":  func(c *config.Config) { c.SizeUnits = "decimal" },
	}
	for name, mod := range cases {
		t.Run(name, func(t *testing.T) {
			origCfg := config.Get()
			t.Cleanup(func() { config.Set(origCfg) })
			config.Set(config.Defaults())
			live := sized(New(d), 100, 30)
			c := config.Defaults()
			mod(&c)
			config.Set(c)
			live, _ = live.ApplyConfig(c)
			fresh := sized(New(d), 100, 30)
			a, b := qaListPane(render(live)), qaListPane(render(fresh))
			if a != b {
				t.Errorf("in-app apply differs from a fresh start\n--- live ---\n%s\n--- fresh ---\n%s", a, b)
			}
		})
	}
}

// qaListPane keeps the right pane and the status lines (the tree scroll
// position legitimately differs after a live change).
func qaListPane(v string) string {
	lines := strings.Split(ansi.Strip(v), "\n")
	for i, l := range lines {
		if i >= 2 && i < len(lines)-2 {
			if idx := strings.Index(l, "│"); idx >= 0 {
				lines[i] = l[idx:]
			}
		}
	}
	return strings.Join(lines, "\n")
}
