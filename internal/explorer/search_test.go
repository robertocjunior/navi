package explorer

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// mkSearchTree:
//
//	d/Café Report.pdf (2 KB)   d/notes.txt
//	d/docs/cafe-2025.PDF      d/docs/photos/photo01.png    d/docs/photos/photo02.png
//	d/docs/Project/                d/.hidden/secret.txt       d/link -> docs (not followed)
func mkSearchTree(t *testing.T) string {
	t.Helper()
	d := t.TempDir()
	files := map[string]int{
		// Names are kept as-is: other files' tests (nav_test.go) depend on them.
		"Café Report.pdf":         2048,
		"notes.txt":               10,
		"docs/cafe-2025.PDF":      100,
		"docs/photos/photo01.png": 300 << 10,
		"docs/photos/photo02.png": 20 << 20,
		".hidden/secret.txt":      1,
	}
	for p, n := range files {
		full := filepath.Join(d, p)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, make([]byte, n), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(d, "docs", "Project"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("docs", filepath.Join(d, "link")); err != nil {
		t.Fatal(err)
	}
	return d
}

// search runs the query through the real UI path (Ctrl+F, type, Enter).
func search(t *testing.T, m Model, q string) Model {
	t.Helper()
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	if m.search == nil || !m.search.focused {
		t.Fatal("Ctrl+F did not focus the box")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(q)})
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	return drain(m, cmd)
}

func resultNames(m Model) []string {
	var out []string
	for _, e := range m.entries {
		out = append(out, e.Name)
	}
	sort.Strings(out)
	return out
}

func TestParseQueryAndMatch(t *testing.T) {
	size := func(n int64) func() int64 { return func() int64 { return n } }
	cases := []struct {
		q, name string
		dir     bool
		sz      int64
		want    bool
	}{
		{"cafe", "Café Report.pdf", false, 0, true},        // accents / case ignored
		{"cafe report", "Café Report.pdf", false, 0, true}, // AND between terms
		{"cafe 2030", "Café Report.pdf", false, 0, false},
		{`"report.pdf"`, "Café Report.pdf", false, 0, true},
		{"*.png", "photo01.png", false, 0, true},
		{"*.png", "photo01.jpg", false, 0, false},
		{"photo??.png", "photo01.png", false, 0, true},
		{"ext:pdf", "x.PDF", false, 0, true},
		{"ext:.pdf,docx", "a.docx", false, 0, true},
		{"ext:pdf", "pdf", true, 0, false},
		{"type:folder", "Project", true, 0, true},
		{"type:folder", "a.txt", false, 0, false},
		{"type:file photo", "photo01.png", false, 0, true},
		{"type:file", "Project", true, 0, false},
		{"kind:dir", "Project", true, 0, true},
		{"size:>1KB", "a.bin", false, 2048, true},
		{"size:>1KB", "b.bin", false, 10, false},
		{"size:>10MB", "big.png", false, 20 << 20, true},
		{"size:>10MB", "small.png", false, 300 << 10, false},
		{"size:<1KB", "tiny", false, 10, true},
		{"size:<1KB", "folder", true, 0, false},
		// Portuguese keywords keep working regardless of the UI language
		{"tipo:pasta", "Project", true, 0, true},
		{"tipo:pasta", "a.txt", false, 0, false},
		{"tipo:arquivo photo", "photo01.png", false, 0, true},
		{"tamanho:>10MB", "big.png", false, 20 << 20, true},
		{"tamanho:<1KB", "tiny", false, 10, true},
		{"extensao:pdf", "x.pdf", false, 0, true},
		{"http://x", "http://x", false, 0, true}, // unknown ":" becomes a term
	}
	for _, c := range cases {
		q, err := parseQuery(c.q)
		if err != nil {
			t.Errorf("%q: %v", c.q, err)
			continue
		}
		if got := q.match(c.name, c.dir, size(c.sz)); got != c.want {
			t.Errorf("%q ~ %q = %v, want %v", c.q, c.name, got, c.want)
		}
	}
	for _, bad := range []string{"", "   ", "tipo:xyz", "type:xyz", "tamanho:>abc", "size:>abc", "[a-"} {
		if _, err := parseQuery(bad); err == nil {
			t.Errorf("%q should fail", bad)
		}
	}
	// error messages are shown in the UI, in English by default
	if _, err := parseQuery("type:xyz"); err == nil || err.Error() != "type: use folder or file" {
		t.Errorf("type error: %v", err)
	}
	if _, err := parseQuery("size:>abc"); err == nil || !strings.HasPrefix(err.Error(), "size:") {
		t.Errorf("size error: %v", err)
	}
}

func TestSearchRecursive(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "cafe")
	got := strings.Join(resultNames(m), ",")
	if got != "Café Report.pdf,docs/cafe-2025.PDF" {
		t.Fatalf("results: %s", got)
	}
	if !m.searching() || m.search.running {
		t.Error("search should be active and finished")
	}
	v := ansi.Strip(m.View())
	for _, want := range []string{"Folder", "docs", "(this folder)", "2 results for “cafe”"} {
		if !strings.Contains(v, want) {
			t.Errorf("screen without %q", want)
		}
	}
	if m.dir != d {
		t.Error("searching must not change the current folder")
	}
}

func TestSearchHiddenAndLinks(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "*.png")
	if got := strings.Join(resultNames(m), ","); got != "docs/photos/photo01.png,docs/photos/photo02.png" {
		t.Errorf("link followed or missing: %s", got)
	}
	m = key(m, "esc")
	m = search(t, m, "secret")
	if len(m.entries) != 0 {
		t.Errorf("hidden folder searched without '.': %v", resultNames(m))
	}
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(".")}) // show hidden and repeat
	m = drain(m, cmd)
	if got := strings.Join(resultNames(m), ","); got != ".hidden/secret.txt" {
		t.Errorf("with hidden: %s", got)
	}
}

func TestSearchFilters(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	for q, want := range map[string]string{
		"ext:pdf":            "Café Report.pdf,docs/cafe-2025.PDF",
		"type:folder":        "docs,docs/Project,docs/photos,link", // the link points to a folder
		"tipo:pasta":         "docs,docs/Project,docs/photos,link",
		"size:>10MB":         "docs/photos/photo02.png",
		"tamanho:>10MB":      "docs/photos/photo02.png",
		"type:file photo":    "docs/photos/photo01.png,docs/photos/photo02.png",
		"tipo:arquivo photo": "docs/photos/photo01.png,docs/photos/photo02.png",
		"no-such-name-x":     "",
	} {
		m = search(t, m, q)
		if got := strings.Join(resultNames(m), ","); got != want {
			t.Errorf("%q: %s", q, got)
		}
		m = key(m, "esc")
	}
}

func TestSearchTypingWithPause(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")}) // "/" also focuses
	m, c1 := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("no")})
	m, c2 := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("tes")})
	if m.searching() {
		t.Fatal("should not search before the pause")
	}
	// the old tick is discarded; only the last one fires
	m, cmd := m.Update(c1())
	if cmd != nil || m.searching() {
		t.Fatal("old tick fired the search")
	}
	m, cmd = m.Update(c2())
	m = drain(m, cmd)
	if got := strings.Join(resultNames(m), ","); got != "notes.txt" {
		t.Errorf("results: %s", got)
	}
	if !m.search.focused {
		t.Error("the box should keep the focus while typing")
	}
}

func TestSearchOpenResults(t *testing.T) {
	f := &fakeOpen{}
	installFake(t, f)
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "photo01")
	m.cursor = 0
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil || f.edPath != filepath.Join(d, "docs", "photos", "photo01.png") {
		t.Fatalf("open result: %q", f.edPath)
	}
	m = key(m, "esc")
	m = search(t, m, "Project")
	m = key(m, "enter")
	if m.dir != filepath.Join(d, "docs", "Project") || m.searching() {
		t.Errorf("open result folder: dir=%s search=%v", m.dir, m.searching())
	}
	if m.trows[m.tcursor].Path != m.dir {
		t.Error("tree did not follow")
	}
}

func TestSearchEscClearsAndReturns(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "photo")
	m = key(m, "esc")
	if m.searching() || IndexOf(m.entries, "docs") < 0 {
		t.Error("Esc did not return to the folder")
	}
	// Esc inside the box: 1st clears, 2nd leaves the box
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyCtrlF})
	m = typeText(m, "abc")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.search == nil || !m.search.focused || m.search.input.String() != "" {
		t.Fatal("1st Esc should clear keeping the focus")
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.search != nil && m.search.focused {
		t.Error("2nd Esc should remove the focus")
	}
}

func TestSearchMouseBoxAndClear(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	render(m)
	m = click(t, m, m.searchBoxID())
	if m.search == nil || !m.search.focused {
		t.Fatal("click did not focus the box")
	}
	m = typeText(m, "notes")
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = drain(m, cmd)
	render(m)
	m = click(t, m, m.searchClearID())
	if m.searching() || m.search == nil || m.search.input.String() != "" {
		t.Error("✕ did not clear the search")
	}
}

func TestSearchDeleteAndRenameResult(t *testing.T) {
	d := mkSearchTree(t)
	m := sized(New(d), 140, 40)
	m = search(t, m, "photo")
	m.cursor = IndexOf(m.entries, "docs/photos/photo01.png")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyDelete})
	m = answerKey(m, "s")
	if exists(filepath.Join(d, "docs", "photos", "photo01.png")) {
		t.Fatal("not deleted")
	}
	if !m.searching() || IndexOf(m.entries, "docs/photos/photo01.png") >= 0 || IndexOf(m.entries, "docs/photos/photo02.png") < 0 {
		t.Errorf("results after delete: %v (search=%v)", resultNames(m), m.searching())
	}
	m.cursor = IndexOf(m.entries, "docs/photos/photo02.png")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyF2})
	m = typeText(m, "-b")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !exists(filepath.Join(d, "docs", "photos", "photo02-b.png")) {
		t.Fatal("not renamed")
	}
	if IndexOf(m.entries, "docs/photos/photo02-b.png") < 0 || !m.searching() {
		t.Errorf("renamed result: %v", resultNames(m))
	}
}

func TestSearchSkipsVirtualFolders(t *testing.T) {
	for _, p := range []string{"/proc", "/sys", "/dev", "/run"} {
		if !searchSkip[p] {
			t.Errorf("%s should be skipped", p)
		}
	}
}

func TestSearchFitsOnScreen(t *testing.T) {
	d := mkSearchTree(t)
	m := search(t, sized(New(d), 140, 40), "photo")
	for _, sz := range [][2]int{{140, 40}, {80, 24}, {45, 12}, {30, 8}, {20, 5}} {
		m = sized(m, sz[0], sz[1])
		checkFits(t, m.View(), sz[0], sz[1])
	}
}
