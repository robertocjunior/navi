package explorer

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/fileops"
	"github.com/robertocjunior/navi/internal/i18n"
	"github.com/robertocjunior/navi/internal/opener"
)

// Copy path end to end with real files: control characters in a name are
// refused with a translated message (both formats, both languages); smart
// quotes and accents are plain text and are copied verbatim.
func TestQAV05CopyPathRealNames(t *testing.T) {
	origCfg := config.Get()
	t.Cleanup(func() { config.Set(origCfg); i18n.SetLanguage("en") })
	d := t.TempDir()
	names := map[string]bool{ // name -> must be refused
		"it’s “quoted”.txt": false,
		"a‘b.txt":           false,
		"café ç.txt":        false,
		"new\nline.txt":     true,
		"esc\x1b[31m.txt":   true,
		"bidi‮gnp.txt":      true,
		"c1\u0085.txt":      true,
	}
	for n := range names {
		if err := os.WriteFile(filepath.Join(d, n), []byte("x"), 0o644); err != nil {
			t.Skipf("filesystem refuses %q: %v", n, err)
		}
	}
	checks := 0
	for _, wsl := range []bool{false, true} {
		for _, winFmt := range []bool{false, true} {
			if winFmt && !wsl {
				continue
			}
			for _, lang := range []string{"en", "pt-BR"} {
				i18n.SetLanguage(lang)
				c := config.Defaults()
				if winFmt {
					c.CopyPathFormat = "windows"
				}
				config.Set(c)
				env := envFor(wsl, map[string]string{"DISPLAY": ":0"}, "xclip", "wt.exe", "explorer.exe")
				installSys(t, opener.DetectWith(env))
				copied := installFakeClipboard(t, nil)
				m := sized(New(d), 100, 30)
				for n, refuse := range names {
					before := len(*copied)
					m.cursor = IndexOf(m.entries, n)
					if m.cursor < 0 {
						t.Fatalf("%q not listed", n)
					}
					m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("c"), Alt: true})
					m = drain(m, cmd)
					got := len(*copied) - before
					checks++
					switch {
					case refuse && (got != 0 || !m.msgErr || !strings.Contains(m.msg, i18n.T("sys.err_unsafe_text"))):
						t.Errorf("wsl=%v win=%v %s %q: copied=%d msg=%q err=%v, want translated refusal", wsl, winFmt, lang, n, got, m.msg, m.msgErr)
					case !refuse && (got != 1 || m.msgErr || !strings.Contains((*copied)[len(*copied)-1], n)):
						t.Errorf("wsl=%v win=%v %s %q: copied=%d msg=%q err=%v, want verbatim copy", wsl, winFmt, lang, n, got, m.msg, m.msgErr)
					}
				}
			}
		}
	}
	if checks != 3*7*2 {
		t.Errorf("ran %d checks, want %d", checks, 3*7*2)
	}
	if i18n.T("sys.err_unsafe_text") == "sys.err_unsafe_text" {
		t.Error("refusal key missing")
	}
	i18n.SetLanguage("pt-BR")
	if got := i18n.T("sys.err_unsafe_text"); got == "the path has control or invisible characters" {
		t.Error("refusal not translated to pt-BR")
	}
}

func TestExplorerValueSemanticsNoAliasing(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 100, 30)

	// 1. toggleMark / setMark must not mutate previous model's marked map.
	idx := IndexOf(m.entries, "file.txt")
	m1 := m.toggleMark(idx)
	m2 := m1.toggleMark(idx)
	if !m1.marked["file.txt"] {
		t.Fatal("toggleMark mutated previous model's marked map")
	}
	if m2.marked["file.txt"] {
		t.Fatal("second toggleMark did not unmark file.txt")
	}

	// 2. handleOpMsg / cancelOp must not mutate previous model's *op.
	mOp := m
	mOp.op = &op{
		ch:     make(chan tea.Msg, 1),
		cancel: func() {},
		mode:   fileops.Copy,
		text:   "initial",
	}
	mOpNext, _ := mOp.handleOpMsg(opProgressMsg{done: 50, total: 100, current: "file.txt"})
	if mOp.op.text != "initial" {
		t.Fatalf("handleOpMsg mutated previous model's op.text to %q", mOp.op.text)
	}
	if mOpNext.op.text == "initial" {
		t.Fatal("handleOpMsg did not update next model's op.text")
	}
	mOpCancel := mOpNext.cancelOp()
	if mOpNext.op.text == i18n.T("status.canceling") {
		t.Fatal("cancelOp mutated previous model's op.text")
	}
	if mOpCancel.op.text != i18n.T("status.canceling") {
		t.Fatalf("cancelOp text = %q, want %q", mOpCancel.op.text, i18n.T("status.canceling"))
	}

	// 3. dragMotion must not mutate previous model's *dragState.
	mDrag := m.dragPress(tea.MouseMsg{X: m.sideWidth() + 5, Y: listTop + 1, Button: tea.MouseButtonLeft, Action: tea.MouseActionPress})
	if mDrag.drag == nil {
		t.Fatal("dragPress did not start drag")
	}
	origX, origY, origMoved := mDrag.drag.curX, mDrag.drag.curY, mDrag.drag.moved
	mDragNext := mDrag.dragMotion(tea.MouseMsg{X: m.sideWidth() + 12, Y: listTop + 2, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if mDrag.drag.curX != origX || mDrag.drag.curY != origY || mDrag.drag.moved != origMoved {
		t.Fatalf("dragMotion mutated previous model's dragState: got (%d,%d,%v), want (%d,%d,%v)",
			mDrag.drag.curX, mDrag.drag.curY, mDrag.drag.moved, origX, origY, origMoved)
	}
	if !mDragNext.drag.moved {
		t.Fatal("dragMotion did not mark moved on next model")
	}

	// 4. sepDragMouse must not mutate previous model's *sepDragState.
	mSep := m
	mSep.sepDrag = &sepDragState{startPct: 30, moved: false}
	mSepNext, _, _ := mSep.sepDragMouse(tea.MouseMsg{X: 35, Y: listTop, Button: tea.MouseButtonLeft, Action: tea.MouseActionMotion})
	if mSep.sepDrag.moved {
		t.Fatal("sepDragMouse mutated previous model's sepDrag.moved")
	}
	if !mSepNext.sepDrag.moved {
		t.Fatal("sepDragMouse did not set moved on next model")
	}

	// 5. confirmRename in search mode must not mutate previous model's entries slice.
	mSearch := m
	mSearch.search = &searchState{active: true}
	mSearch.entries = []Entry{{Name: "file.txt"}}
	mSearch = mSearch.openRename(filepath.Join(d, "file.txt"))
	mSearch.rename.input = newInput("file-renamed.txt", len("file-renamed.txt"))
	prevEntries := mSearch.entries
	mSearchNext := mSearch.confirmRename()
	if prevEntries[0].Name != "file.txt" {
		t.Fatalf("confirmRename mutated previous entries slice: got %q", prevEntries[0].Name)
	}
	if len(mSearchNext.entries) == 0 || mSearchNext.entries[0].Name != "file-renamed.txt" {
		t.Fatalf("confirmRename did not update search entries: %+v", mSearchNext.entries)
	}
}

func TestApplyConfigSortBySizeStartsComputationImmediately(t *testing.T) {
	origCfg := config.Get()
	t.Cleanup(func() { config.Set(origCfg) })

	d := t.TempDir()
	sub := filepath.Join(d, "folder")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "big.bin"), make([]byte, 2048), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Defaults()
	cfg.SortBy = "name"
	config.Set(cfg)
	m := sized(New(d), 100, 24)

	cfg.SortBy = "size"
	config.Set(cfg)
	var cmd tea.Cmd
	m, cmd = m.ApplyConfig(cfg)
	if cmd == nil {
		t.Fatal("ApplyConfig with SortBy=size did not start folder size computation")
	}
	// Drain the size computation command and verify folder size was populated.
	for i := 0; i < 10 && cmd != nil; i++ {
		msg := cmd()
		if msg == nil {
			break
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			cmd = nil
			for _, c := range batch {
				if c != nil {
					var next tea.Cmd
					m, next = m.Update(c())
					if next != nil {
						cmd = next
					}
				}
			}
			continue
		}
		m, cmd = m.Update(msg)
	}
	if got := m.nav.dsizes["folder"]; got != 2048 {
		t.Fatalf("computed folder size = %d, want 2048", got)
	}
}

func TestHelpNoDuplicateDeleteEntry(t *testing.T) {
	lines := allHelpLines()
	delCount := 0
	for _, l := range lines {
		if strings.Contains(l[0], "Del") {
			delCount++
		}
	}
	// Only Delete and Shift+Delete from base help (not a third duplicate from opsHelp).
	if delCount != 2 {
		t.Fatalf("expected exactly 2 Delete help rows (Delete + Shift+Delete), got %d", delCount)
	}
}
