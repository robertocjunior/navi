package explorer

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/navi/internal/config"
)

func TestResizeSidebarByDraggingDivider(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)
	if m.sideWidth() != 30 {
		t.Fatalf("initial sideWidth = %d, want 30", m.sideWidth())
	}

	// press on the divider at column 30 (pane title row)
	var cmd tea.Cmd
	m, cmd = m.Update(tea.MouseMsg{X: 30, Y: listTop - 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.sepDrag == nil || m.drag != nil {
		t.Fatalf("expected sepDrag active and drag nil, got sepDrag=%v drag=%v", m.sepDrag, m.drag)
	}
	if cmd != nil {
		t.Fatal("press should not emit a command")
	}

	// drag right to column 42
	m, cmd = m.Update(tea.MouseMsg{X: 42, Y: listTop + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if cmd != nil {
		t.Fatal("motion should not emit a command")
	}
	if m.sideWidth() != 42 {
		t.Fatalf("after drag to 42: sideWidth=%d, want 42", m.sideWidth())
	}
	if config.Get().SidebarWidth != 30 {
		t.Fatalf("config sidebar_width should remain untouched (30), got %d", config.Get().SidebarWidth)
	}
	if !strings.Contains(ansi.Strip(m.View()), "┃") {
		t.Error("active divider should render as ┃ while dragging")
	}
	checkFits(t, m.View(), 100, 30)

	// release keeps the session width without modifying config
	m, cmd = m.Update(tea.MouseMsg{X: 42, Y: listTop + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sepDrag != nil || cmd != nil {
		t.Fatalf("after release: sepDrag=%v cmd=%v", m.sepDrag, cmd)
	}
	if m.sideWidth() != 42 || config.Get().SidebarWidth != 30 {
		t.Fatalf("after release: sideWidth=%d cfg=%d", m.sideWidth(), config.Get().SidebarWidth)
	}
	if len(m.marked) != 0 {
		t.Errorf("dragging divider should not mark items: %v", m.marked)
	}
	if strings.Contains(ansi.Strip(m.View()), "┃") {
		t.Error("divider should return to │ after release")
	}
}

func TestResizeSidebarClampsToBounds(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)

	// drag far left -> clamped to 15%
	m, _ = m.Update(tea.MouseMsg{X: 30, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 2, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sidePct != 15 {
		t.Fatalf("min clamp: got %d, want 15", m.sidePct)
	}
	checkFits(t, m.View(), 100, 30)

	// drag far right -> clamped to 50%
	m, _ = m.Update(tea.MouseMsg{X: 90, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sidePct != 50 {
		t.Fatalf("max clamp: got %d, want 50", m.sidePct)
	}
	checkFits(t, m.View(), 100, 30)

	m, _ = m.Update(tea.MouseMsg{X: 90, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 50 || config.Get().SidebarWidth != 30 {
		t.Fatalf("after release: sideWidth=%d cfg=%d", m.sideWidth(), config.Get().SidebarWidth)
	}
}

func TestResizeSidebarEscCancels(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)

	m, _ = m.Update(tea.MouseMsg{X: 30, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sideWidth() != 45 {
		t.Fatalf("during drag: got %d, want 45", m.sideWidth())
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd != nil || m.sepDrag != nil {
		t.Fatalf("Esc should cancel cleanly: cmd=%v sepDrag=%v", cmd, m.sepDrag)
	}
	if m.sideWidth() != 30 || m.sidePct != 0 {
		t.Fatalf("Esc should restore original width 30 (sidePct=0), got sideWidth=%d sidePct=%d", m.sideWidth(), m.sidePct)
	}
}

func TestResizeSidebarDoubleClickRestoresConfiguredWidth(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 25 })
	m := sized(New(mkTree(t)), 100, 30)
	now := time.Now()
	m.now = func() time.Time { return now }

	// drag from 25 to 45 for the session
	m, _ = m.Update(tea.MouseMsg{X: 25, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 45 {
		t.Fatalf("after drag: got %d, want 45", m.sideWidth())
	}

	// double-click on divider restores the configured startup width (25)
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	now = now.Add(100 * time.Millisecond)
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 25 || m.sidePct != 0 {
		t.Fatalf("double-click should restore configured width 25, got sideWidth=%d sidePct=%d", m.sideWidth(), m.sidePct)
	}
}

func TestResizeSidebarApplyConfigResetsOverride(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)

	m, _ = m.Update(tea.MouseMsg{X: 30, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 44, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m, _ = m.Update(tea.MouseMsg{X: 44, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 44 {
		t.Fatalf("session width = %d, want 44", m.sideWidth())
	}

	cfg := config.Get()
	cfg.SidebarWidth = 22
	config.Set(cfg)
	m, _ = m.ApplyConfig(cfg)
	if m.sideWidth() != 22 || m.sidePct != 0 {
		t.Fatalf("ApplyConfig should apply new configured width 22, got sideWidth=%d sidePct=%d", m.sideWidth(), m.sidePct)
	}
}

func TestResizeSidebarHoverAndHidden(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)

	// hover over divider
	m, _ = m.Update(tea.MouseMsg{X: 30, Y: listTop + 1, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
	if !m.sepHover {
		t.Fatal("expected sepHover true on divider")
	}
	// hover off divider
	m, _ = m.Update(tea.MouseMsg{X: 35, Y: listTop + 1, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
	if m.sepHover {
		t.Fatal("expected sepHover false away from divider")
	}

	// hidden sidebar (narrow window): clicking column 0 does not start resize
	m = sized(m, 45, 20)
	if m.sideWidth() != 0 {
		t.Fatalf("expected hidden sidebar, got %d", m.sideWidth())
	}
	m, _ = m.Update(tea.MouseMsg{X: 0, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.sepDrag != nil {
		t.Fatal("should not start divider resize when sidebar is hidden")
	}
}

func TestResizeSidebarFollowsPointerOnWideTerminal(t *testing.T) {
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 200, 30)
	if m.sideWidth() != 45 {
		t.Fatalf("configured width should be capped at 45 columns, got %d", m.sideWidth())
	}

	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 60, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sideWidth() != 60 {
		t.Fatalf("divider should follow the pointer to 60, got %d", m.sideWidth())
	}
	m, _ = m.Update(tea.MouseMsg{X: 100, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sideWidth() != 100 {
		t.Fatalf("divider should follow the pointer to 100, got %d", m.sideWidth())
	}
	checkFits(t, m.View(), 200, 30)
	m, _ = m.Update(tea.MouseMsg{X: 100, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 100 || m.sepDrag != nil {
		t.Fatalf("after release: sideWidth=%d sepDrag=%v", m.sideWidth(), m.sepDrag)
	}
}

// startSepDrag presses on the divider at column 30 and drags it to column 40.
func startSepDrag(t *testing.T) Model {
	t.Helper()
	withConfig(t, func(c *config.Config) { c.SidebarWidth = 30 })
	m := sized(New(mkTree(t)), 100, 30)
	m, _ = m.Update(tea.MouseMsg{X: 30, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 40, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if m.sepDrag == nil || m.sideWidth() != 40 {
		t.Fatalf("drag setup: sepDrag=%v sideWidth=%d", m.sepDrag, m.sideWidth())
	}
	return m
}

func TestResizeSidebarKeyDuringDragEndsDrag(t *testing.T) {
	m := startSepDrag(t)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF1})
	if m.sepDrag != nil {
		t.Fatal("a key opening the help should end the drag")
	}
	if !m.helpOpen {
		t.Fatal("F1 should still open the help")
	}
	// the release goes to the help window; the divider must not move afterwards
	m, _ = m.Update(tea.MouseMsg{X: 70, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	m.helpOpen = false
	m, _ = m.Update(tea.MouseMsg{X: 60, Y: listTop + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	m, _ = m.Update(tea.MouseMsg{X: 60, Y: listTop + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sepDrag != nil || m.sideWidth() != 40 {
		t.Fatalf("click after the drag should not resize: sepDrag=%v sideWidth=%d", m.sepDrag, m.sideWidth())
	}
}

func TestResizeSidebarMotionWithoutButtonEndsDrag(t *testing.T) {
	m := startSepDrag(t)
	// release lost (outside the window); the pointer moves with no button held
	m, _ = m.Update(tea.MouseMsg{X: 70, Y: listTop + 1, Button: tea.MouseButtonNone, Action: tea.MouseActionMotion})
	if m.sepDrag != nil {
		t.Fatal("motion without a button should end a stale drag")
	}
	if m.sideWidth() != 40 {
		t.Fatalf("stale motion should not resize, got %d", m.sideWidth())
	}
	if strings.Contains(ansi.Strip(m.View()), "┃") {
		t.Error("divider should no longer render as active")
	}
}

func TestResizeSidebarPressAfterLostReleaseClicksNormally(t *testing.T) {
	m := startSepDrag(t)
	// release lost; the next click on the list must not resize the sidebar
	m, _ = m.Update(tea.MouseMsg{X: 70, Y: listTop + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if m.sepDrag != nil {
		t.Fatal("a new press should end a stale drag")
	}
	m, _ = m.Update(tea.MouseMsg{X: 70, Y: listTop + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sideWidth() != 40 || m.sepDrag != nil {
		t.Fatalf("click after lost release: sideWidth=%d sepDrag=%v", m.sideWidth(), m.sepDrag)
	}
}

func TestResizeSidebarWheelDuringDragKeepsDragging(t *testing.T) {
	m := startSepDrag(t)
	m, _ = m.Update(tea.MouseMsg{X: 40, Y: listTop, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
	if m.sepDrag == nil || m.sideWidth() != 40 {
		t.Fatalf("the wheel should not end the drag nor resize: sepDrag=%v sideWidth=%d", m.sepDrag, m.sideWidth())
	}
}

func TestResizeSidebarOtherButtonDuringDragIsIgnored(t *testing.T) {
	m := startSepDrag(t)
	for _, b := range []tea.MouseButton{tea.MouseButtonRight, tea.MouseButtonMiddle} {
		m, _ = m.Update(tea.MouseMsg{X: 70, Y: listTop + 1, Button: b, Action: tea.MouseActionPress})
		if m.sepDrag == nil || m.menu != nil {
			t.Fatalf("button %v should be ignored while dragging: sepDrag=%v menu=%v", b, m.sepDrag, m.menu)
		}
	}
	// the drag goes on and the left release still commits the width
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	m, _ = m.Update(tea.MouseMsg{X: 45, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionRelease})
	if m.sepDrag != nil || m.sideWidth() != 45 {
		t.Fatalf("after release: sepDrag=%v sideWidth=%d", m.sepDrag, m.sideWidth())
	}
}

func TestResizeSidebarWideTerminalBounds(t *testing.T) {
	for _, tc := range []struct{ w, cfgPct int }{{300, 30}, {200, 50}, {55, 30}, {60, 15}} {
		withConfig(t, func(c *config.Config) { c.SidebarWidth = tc.cfgPct })
		m := sized(New(mkTree(t)), tc.w, 30)
		sw := m.sideWidth()
		m, _ = m.Update(tea.MouseMsg{X: sw, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
		for _, x := range []int{-5, 0, tc.w / 2, tc.w - 1, tc.w + 100} {
			m, _ = m.Update(tea.MouseMsg{X: x, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
			got := m.sideWidth()
			if got < 20 || got > tc.w*sidebarMaxPct/100 || got > tc.w-hideSide/2 || m.listWidth() < 1 {
				t.Fatalf("w=%d cfg=%d x=%d: sideWidth=%d listWidth=%d", tc.w, tc.cfgPct, x, got, m.listWidth())
			}
			checkFits(t, m.View(), tc.w, 30)
		}
	}
}

func TestResizeSidebarApplyConfigEndsDrag(t *testing.T) {
	m := startSepDrag(t)
	m, _ = m.ApplyConfig(config.Get())
	if m.sepDrag != nil {
		t.Fatal("ApplyConfig should end an active drag")
	}
}
