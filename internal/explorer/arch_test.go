package explorer

import (
	"archive/zip"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/robertocjunior/navi/internal/archive"
	"github.com/robertocjunior/navi/internal/i18n"
)

func hasLabel(m Model, label string) bool {
	return m.menu != nil && menuIndex(m, label) >= 0
}

func TestArchCompressAndExtractFromMenu(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	if hasLabel(m, "Extract here") {
		t.Error("a folder should not offer Extract")
	}
	m, cmd := choose(t, m, "Compress to ZIP file")
	if !m.archBusy() || !strings.Contains(m.msg, "Compressing") {
		t.Fatalf("did not start: %q", m.msg)
	}
	m = runOp(t, m, cmd)
	if m.archBusy() {
		t.Fatal("task did not finish")
	}
	if m.cursor != IndexOf(m.entries, "alpha.zip") || m.msgErr {
		t.Fatalf("focus/message: cursor=%d msg=%q", m.cursor, m.msg)
	}
	zr, err := zip.OpenReader(filepath.Join(d, "alpha.zip"))
	if err != nil {
		t.Fatal(err)
	}
	zr.Close()

	// again: never overwrites
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	m, cmd = choose(t, m, "Compress to ZIP file")
	m = runOp(t, m, cmd)
	if IndexOf(m.entries, "alpha (2).zip") < 0 {
		t.Errorf("unique name: %q", m.msg)
	}

	// Extract to "alpha/" → new folder "alpha (2)" (alpha already exists)
	m.cursor = IndexOf(m.entries, "alpha.zip")
	m = rclickItem(m, "alpha.zip")
	if !hasLabel(m, "Extract here") || !hasLabel(m, `Extract to "alpha/"`) {
		t.Fatalf("zip menu: %v", menuLabels(m))
	}
	m, cmd = choose(t, m, `Extract to "alpha/"`)
	m = runOp(t, m, cmd)
	if m.cursor != IndexOf(m.entries, "alpha (2)") {
		t.Fatalf("focus after extracting: %d %q", m.cursor, m.msg)
	}
	if fi, err := os.Stat(filepath.Join(d, "alpha (2)", "alpha", "sub1")); err != nil || !fi.IsDir() {
		t.Errorf("extracted content: %v (%s)", err, m.msg)
	}

	// Extract here: "alpha" exists → "alpha (3)"
	m.cursor = IndexOf(m.entries, "alpha.zip")
	m = rclickItem(m, "alpha.zip")
	m, cmd = choose(t, m, "Extract here")
	m = runOp(t, m, cmd)
	if m.cursor != IndexOf(m.entries, "alpha (3)") || m.msgErr {
		t.Errorf("extract here: cursor=%d msg=%q", m.cursor, m.msg)
	}
}

func TestArchSeveralItemsUseFolderName(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = key(m, " ")
	m.cursor = IndexOf(m.entries, "file.txt")
	m = rclickItem(m, "file.txt")
	if hasLabel(m, "Extract here") {
		t.Error("a multiple selection does not extract")
	}
	m, cmd := choose(t, m, "Compress to ZIP file")
	m = runOp(t, m, cmd)
	want := filepath.Base(d) + ".zip"
	if IndexOf(m.entries, want) < 0 {
		t.Fatalf("missing %s: %q", want, m.msg)
	}
	zr, err := zip.OpenReader(filepath.Join(d, want))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "alpha/,alpha/sub1/,alpha/sub2/,file.txt" {
		t.Errorf("entries: %v", names)
	}
}

func TestArchBombShowsErrorAndLeavesNoLitter(t *testing.T) {
	d := t.TempDir()
	a := filepath.Join(d, "b.zip")
	f, _ := os.Create(a)
	zw := zip.NewWriter(f)
	w, _ := zw.Create("zeros.bin")
	_, _ = w.Write(make([]byte, 2<<20))
	_ = zw.Close()
	_ = f.Close()
	old := archLimits
	archLimits = archive.Limits{MaxTotal: 1 << 20, MaxEntries: 10, MaxRatio: 1 << 40, RatioMinBytes: 1 << 40}
	defer func() { archLimits = old }()

	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "b.zip")
	m = rclickItem(m, "b.zip")
	m, cmd := choose(t, m, `Extract to "b/"`)
	m = runOp(t, m, cmd)
	if !m.msgErr || !strings.Contains(m.msg, "compression bomb") {
		t.Errorf("msg = %q", m.msg)
	}
	if ents, _ := os.ReadDir(d); len(ents) != 1 {
		t.Errorf("litter left behind: %v", ents)
	}
}

func TestArchEscCancels(t *testing.T) {
	d := mkTree(t)
	m := sized(New(d), 120, 30)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	m, cmd := choose(t, m, "Compress to ZIP file")
	// a second task is refused while the first runs
	m2, _ := m.compressPaths([]string{filepath.Join(d, "file.txt")})
	if !strings.Contains(m2.msg, "Please wait") {
		t.Errorf("second task: %q", m2.msg)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.arch.task.canceling || !strings.Contains(m.msg, "canceling") {
		t.Fatalf("Esc did not cancel: %q", m.msg)
	}
	m = runOp(t, m, cmd)
	if m.archBusy() {
		t.Error("task hung")
	}
	// canceled in time: the partial ZIP is removed; if it had already finished, it exists whole
	if strings.Contains(m.msg, "Canceled") {
		if _, err := os.Lstat(filepath.Join(d, "alpha.zip")); err == nil {
			t.Error("partial ZIP left behind")
		}
	}
}

// ---------- permissions ----------

func openPropsOn(t *testing.T, m Model, name string) Model {
	t.Helper()
	m.cursor = IndexOf(m.entries, name)
	m, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter, Alt: true})
	if m.props == nil {
		t.Fatal("properties did not open")
	}
	return drain(m, cmd)
}

func modeOf(t *testing.T, p string) os.FileMode {
	t.Helper()
	fi, err := os.Lstat(p)
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestPermissionsKeyboardOKApplies(t *testing.T) {
	d := mkTree(t)
	p := filepath.Join(d, "file.txt")
	m := openPropsOn(t, sized(New(d), 120, 40), "file.txt")
	v := ansi.Strip(m.View())
	for _, want := range []string{"Read", "Write", "Execute", "Owner", "Group", "Others", "(644)", "Apply", "Cancel"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q", want)
		}
	}
	// initial focus: Owner/Read → right = Owner/Write; Space unchecks
	m = key(m, "right")
	m = key(m, " ")
	if !strings.Contains(ansi.Strip(m.View()), "(444)") {
		t.Error("octal did not follow")
	}
	if modeOf(t, p) != 0o644 {
		t.Fatal("applied before OK")
	}
	// Esc cancels without applying
	m = key(m, "esc")
	if m.props != nil || modeOf(t, p) != 0o644 {
		t.Fatal("Esc should close without applying")
	}
	// again, now with Enter (OK)
	m = openPropsOn(t, m, "file.txt")
	m = key(m, "down")  // Group/Read
	m = key(m, "right") // Group/Write
	m = key(m, "right") // Group/Execute
	m = key(m, " ")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.props != nil {
		t.Fatalf("OK did not close: %+v", m.props.perm)
	}
	if got := modeOf(t, p); got != 0o654 {
		t.Errorf("mode = %o; want 654", got)
	}
}

func TestPermissionsMouseAndApply(t *testing.T) {
	d := mkTree(t)
	p := filepath.Join(d, "file.txt")
	m := openPropsOn(t, sized(New(d), 120, 40), "file.txt")
	render(m)
	m = click(t, m, m.permBoxID(8)) // Others/Execute
	if m.props.perm.cur != 0o645 {
		t.Fatalf("click did not toggle: %o", m.props.perm.cur)
	}
	render(m)
	m = click(t, m, m.permApplyID())
	if m.props == nil {
		t.Fatal("Apply must not close")
	}
	if modeOf(t, p) != 0o645 || m.props.perm.dirty() {
		t.Errorf("Apply: mode %o", modeOf(t, p))
	}
	// the read-only attribute follows the actual mode
	render(m)
	m = click(t, m, m.permBoxID(1)) // Owner/Write
	render(m)
	m = click(t, m, m.permApplyID())
	if m.props.perm.orig&0o200 != 0 || !strings.Contains(ansi.Strip(m.View()), attrText(m.props.perm.orig.Perm(), m.props.hidden)) {
		t.Error("read-only attribute did not update")
	}
	render(m)
	m = click(t, m, m.permCancelID())
	if m.props != nil {
		t.Error("Cancel did not close")
	}
}

func TestPermissionsErrorAndDrvfs(t *testing.T) {
	d := mkTree(t)
	oldC := permChmod
	defer func() { permChmod = oldC }()

	permChmod = func(string, os.FileMode) error {
		return &fs.PathError{Op: "chmod", Path: "x", Err: syscall.EPERM}
	}
	m := openPropsOn(t, sized(New(d), 120, 40), "file.txt")
	m = key(m, " ")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.props == nil || !strings.Contains(ansi.Strip(m.View()), "Permission denied") {
		t.Fatal("the chmod error should appear in the window")
	}
	m = key(m, "esc")

	// drvfs: chmod "works" but nothing changes
	permChmod = func(string, os.FileMode) error { return nil }
	m = openPropsOn(t, m, "file.txt")
	m = key(m, " ")
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.props == nil {
		t.Fatal("should stay open showing what actually applied")
	}
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "got 644") || !strings.Contains(v, "(644)") {
		t.Errorf("drvfs warning: %s", v)
	}
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter}) // nothing pending: OK closes
	if m.props != nil {
		t.Error("the second OK should close")
	}
}

func TestPermissionsSymlinkReadOnly(t *testing.T) {
	d := mkTree(t)
	if err := os.Symlink("file.txt", filepath.Join(d, "lnk")); err != nil {
		t.Skip(err)
	}
	m := openPropsOn(t, sized(New(d), 120, 40), "lnk")
	if m.props.perm != nil {
		t.Fatal("a link must not be editable")
	}
	if strings.Contains(ansi.Strip(m.propsView()), i18n.T("arch.btn_apply")) {
		t.Error("a link shows no permission grid")
	}
	m = key(m, " ")
	if m.props != nil {
		t.Error("Space closes as before")
	}
	if modeOf(t, filepath.Join(d, "file.txt")) != 0o644 {
		t.Error("target changed")
	}
}

func TestPermissionsFitIn80x24(t *testing.T) {
	m := openPropsOn(t, sized(New(mkTree(t)), 80, 24), "file.txt")
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "Apply") || !strings.Contains(v, "Others") {
		t.Errorf("window cut off:\n%s", v)
	}
}

// archive errors and warnings are typed values translated here.
func TestArchErrAndWarnText(t *testing.T) {
	le := &archive.LimitError{Kind: archive.LimitEntries, Max: 10}
	if got := archErrText(le); got != "suspicious archive (possible compression bomb): more than 10 entries" {
		t.Errorf("limit: %q", got)
	}
	w := archive.Warning{Name: "a\x1b[2Jb", Code: archive.WarnSymlinkOutside, Detail: "../x"}
	if got := archWarnText(w); strings.Contains(got, "\x1b") || !strings.HasSuffix(got, `: symbolic link to "../x" points outside the folder`) {
		t.Errorf("warning: %q", got)
	}
	w = archive.Warning{Name: "x", Code: archive.WarnError, Err: archive.ErrDotDot}
	if got := archWarnText(w); got != `x: path contains ".."` {
		t.Errorf("error warning: %q", got)
	}
}

// In Portuguese the menu and the permission grid use the pt-BR catalog.
func TestArchPortuguese(t *testing.T) {
	i18n.SetLanguage("pt-BR")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	d := mkTree(t)
	m := sized(New(d), 120, 40)
	m.cursor = IndexOf(m.entries, "alpha")
	m = rclickItem(m, "alpha")
	if !hasLabel(m, "Compactar para arquivo ZIP") {
		t.Errorf("menu: %v", menuLabels(m))
	}
	m.menu = nil
	m = openPropsOn(t, m, "file.txt")
	v := ansi.Strip(m.View())
	for _, want := range []string{"Ler  Gravar  Executar", "Dono", "Outros", "Aplicar", "Cancelar"} {
		if !strings.Contains(v, want) {
			t.Errorf("missing %q:\n%s", want, v)
		}
	}
}
