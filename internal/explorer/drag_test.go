package explorer

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// rowY returns the screen Y coordinate of item idx (must be visible).
func rowY(m Model, idx int) int { return listTop + idx - m.offset }

func mouse(m Model, x, y int, a tea.MouseAction, ctrl bool) Model {
	m, _ = m.Update(tea.MouseMsg{X: x, Y: y, Button: tea.MouseButtonLeft, Action: a, Ctrl: ctrl})
	return m
}

func TestDragSelects(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	render(m)
	x := m.sideWidth() + 5
	a, f := IndexOf(m.entries, "alpha"), IndexOf(m.entries, "file.txt")
	m = mouse(m, x, rowY(m, a), tea.MouseActionPress, false)
	m = mouse(m, x, rowY(m, a)+1, tea.MouseActionMotion, false)
	m = mouse(m, x, rowY(m, f), tea.MouseActionMotion, false)
	m = mouse(m, x, rowY(m, f), tea.MouseActionRelease, false)
	if len(m.marked) != 3 || !m.marked["alpha"] || !m.marked["beta"] || !m.marked["file.txt"] {
		t.Fatalf("marked: %v", m.marked)
	}
	if m.dir != d || m.cursor != f {
		t.Error("releasing after a drag should not open anything")
	}
	// dragging back shrinks the selection
	m = mouse(m, x, rowY(m, a), tea.MouseActionPress, false)
	m = mouse(m, x, rowY(m, a)+1, tea.MouseActionMotion, false)
	m = mouse(m, x, rowY(m, a)+1, tea.MouseActionRelease, false)
	if len(m.marked) != 2 || m.marked["file.txt"] {
		t.Errorf("new drag: %v", m.marked)
	}
	// a single click clears the selection (like Windows)
	render(m)
	m = click(t, m, m.rowID(f))
	if len(m.marked) != 0 || m.cursor != f {
		t.Errorf("single click: %v", m.marked)
	}
}

func TestCtrlDragAdds(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	x := m.sideWidth() + 5
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	a := IndexOf(m.entries, "alpha")
	m = mouse(m, x, rowY(m, a), tea.MouseActionPress, true)
	m = mouse(m, x, rowY(m, a)+1, tea.MouseActionMotion, true)
	m = mouse(m, x, rowY(m, a)+1, tea.MouseActionRelease, true)
	if len(m.marked) != 3 {
		t.Errorf("ctrl+drag should add: %v", m.marked)
	}
}

func TestDragScrollsPastScreen(t *testing.T) {
	d := t.TempDir()
	for i := 0; i < 60; i++ {
		if err := os.WriteFile(filepath.Join(d, "f"+strconv.Itoa(100+i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := sized(New(d), 120, 20)
	x := m.sideWidth() + 5
	h := m.paneRows()
	m = mouse(m, x, listTop+1, tea.MouseActionPress, false)
	for i := 0; i < 10; i++ { // drag below the last visible line
		m = mouse(m, x, listTop+h+2, tea.MouseActionMotion, false)
	}
	m = mouse(m, x, listTop+h+2, tea.MouseActionRelease, false)
	if m.offset == 0 {
		t.Error("did not scroll when dragging below the list")
	}
	if want := h + 9; len(m.marked) != want {
		t.Errorf("marked %d, want %d", len(m.marked), want)
	}
}

func TestDragInTreeDoesNotSelect(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	m = mouse(m, 2, 4, tea.MouseActionPress, false)
	m = mouse(m, 2, 8, tea.MouseActionMotion, false)
	m = mouse(m, 2, 8, tea.MouseActionRelease, false)
	if len(m.marked) != 0 {
		t.Errorf("drag in the tree marked items: %v", m.marked)
	}
}

func TestSelectionRectangle(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	sw := m.sideWidth()
	a, f := IndexOf(m.entries, "alpha"), IndexOf(m.entries, "file.txt")
	m = mouse(m, sw+1, rowY(m, a), tea.MouseActionPress, false) // empty column (marker)
	if strings.Contains(m.View(), "▏") {
		t.Fatal("rectangle before dragging")
	}
	m = mouse(m, sw+30, rowY(m, f), tea.MouseActionMotion, false)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	for y := rowY(m, a); y <= rowY(m, f); y++ {
		l := []rune(lines[y])
		// the ✓ stays on the left (the edge never covers content); the edge on the right
		if string(l[sw+1]) != "✓" || string(l[sw+30]) != "▕" {
			t.Errorf("line %d without edges: %q", y, lines[y])
		}
	}
	if strings.Contains(lines[rowY(m, f)+1], "▏") {
		t.Error("rectangle went past the pointer")
	}
	// names stay visible inside the rectangle and nothing overflows the width
	if !strings.Contains(lines[rowY(m, a)], "alpha/") {
		t.Errorf("text disappeared: %q", lines[rowY(m, a)])
	}
	checkFits(t, m.View(), 120, 30)
	// on release, the rectangle disappears
	m = mouse(m, sw+30, rowY(m, f), tea.MouseActionRelease, false)
	if strings.Contains(m.View(), "▏") {
		t.Error("rectangle stayed after release")
	}
}

func TestRectangleWithScrollAndHiddenTree(t *testing.T) {
	m := sized(New(mkTree(t)), 45, 12) // no sidebar
	if m.sideWidth() != 0 {
		t.Fatal("expected no sidebar")
	}
	m = mouse(m, 40, listTop+1, tea.MouseActionPress, false)
	m = mouse(m, 2, 100, tea.MouseActionMotion, false) // far off the screen
	checkFits(t, m.View(), 45, 12)
}

func TestRectangleInEmptyArea(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30) // 4 item rows; the rest of the list is empty
	sw := m.sideWidth()
	last := listTop + len(m.entries) - 1
	// starts and ends below the items: the rectangle shows, nothing is marked
	m = mouse(m, sw+10, last+3, tea.MouseActionPress, false)
	m = mouse(m, sw+50, last+8, tea.MouseActionMotion, false)
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	for y := last + 3; y <= last+8; y++ {
		l := []rune(lines[y])
		if string(l[sw+10]) != "▏" || string(l[sw+50]) != "▕" {
			t.Errorf("empty line %d without rectangle: %q", y, lines[y])
		}
	}
	if len(m.marked) != 0 {
		t.Errorf("empty area marked items: %v", m.marked)
	}
	m = mouse(m, sw+50, last+8, tea.MouseActionRelease, false)
	// starts in the empty area and goes up to the items: marks only what the rectangle covers
	m = mouse(m, sw+10, last+3, tea.MouseActionPress, false)
	m = mouse(m, sw+50, last-1, tea.MouseActionMotion, false)
	if len(m.marked) != 2 || !m.marked["beta"] || !m.marked["file.txt"] {
		t.Errorf("going up from the empty area: %v", m.marked)
	}
}

func TestHorizontalDragOnSameLine(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	sw := m.sideWidth()
	f := IndexOf(m.entries, "file.txt")
	m = mouse(m, sw+5, rowY(m, f), tea.MouseActionPress, false)
	m = mouse(m, sw+6, rowY(m, f), tea.MouseActionMotion, false) // jitter: still a click
	if m.drag.moved {
		t.Fatal("1 column should not become a drag")
	}
	m = mouse(m, sw+30, rowY(m, f), tea.MouseActionMotion, false)
	if !m.marked["file.txt"] || !strings.Contains(ansi.Strip(m.View()), "▕") {
		t.Error("horizontal drag did not show the rectangle / did not mark")
	}
}

func TestRectangleNeverOnTree(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 30)
	sw := m.sideWidth()
	before := strings.Split(ansi.Strip(m.View()), "\n")
	// drag starting in the list and moving over the tree
	m = mouse(m, sw+20, listTop+2, tea.MouseActionPress, false)
	m = mouse(m, 1, listTop+15, tea.MouseActionMotion, false)
	after := strings.Split(ansi.Strip(m.View()), "\n")
	for y := listTop; y < listTop+m.paneRows(); y++ {
		if string([]rune(after[y])[:sw+1]) != string([]rune(before[y])[:sw+1]) {
			t.Errorf("rectangle invaded the tree on line %d: %q", y, after[y])
		}
	}
	m = mouse(m, 1, listTop+15, tea.MouseActionRelease, false)
	// drag starting in the tree: never draws
	m = mouse(m, 3, listTop+2, tea.MouseActionPress, false)
	m = mouse(m, sw+40, listTop+10, tea.MouseActionMotion, false)
	if v := ansi.Strip(m.View()); strings.Contains(v, "▏") || strings.Contains(v, "▕") {
		t.Error("drag started in the tree drew a rectangle")
	}
}
