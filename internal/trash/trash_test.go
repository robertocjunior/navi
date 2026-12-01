package trash

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func fixedNow() time.Time { return time.Date(2026, 3, 4, 5, 6, 7, 0, time.Local) }

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func exists(p string) bool { _, err := os.Lstat(p); return err == nil }

func homeCan(t *testing.T) *Can {
	return &Can{Home: filepath.Join(t.TempDir(), "share", "Trash"), UID: os.Getuid(), Now: fixedNow}
}

func TestDefaultUsesXDG(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", "/x/data")
	if c := Default(); c.Home != "/x/data/Trash" {
		t.Errorf("Home: %s", c.Home)
	}
	t.Setenv("XDG_DATA_HOME", "relative") // invalid per the spec
	if c := Default(); !strings.HasSuffix(c.Home, ".local/share/Trash") {
		t.Errorf("Home: %s", c.Home)
	}
}

func TestPutAndRestore(t *testing.T) {
	c := homeCan(t)
	d := t.TempDir()
	p := filepath.Join(d, "my file%.txt")
	write(t, p, "x")
	if !c.Fast(p) {
		t.Error("same volume should be fast")
	}
	it, err := c.Put(p)
	if err != nil {
		t.Fatal(err)
	}
	if exists(p) || read(t, it.FilePath()) != "x" || it.Orig != p {
		t.Fatalf("Put: %+v", it)
	}
	info := read(t, it.InfoPath())
	want := "[Trash Info]\nPath=" + strings.ReplaceAll(strings.ReplaceAll(p, " ", "%20"), "%.", "%25.") +
		"\nDeletionDate=2026-03-04T05:06:07\n"
	if info != want {
		t.Errorf("trashinfo:\n%s\nwant:\n%s", info, want)
	}
	if fi, _ := os.Stat(c.Home); fi.Mode().Perm() != 0o700 {
		t.Errorf("trash permissions: %v", fi.Mode())
	}
	// a repeated name gets a suffix
	write(t, p, "y")
	it2, err := c.Put(p)
	if err != nil || it2.Name != "my file%.2.txt" || read(t, it2.FilePath()) != "y" {
		t.Fatalf("second: %+v %v", it2, err)
	}
	if err := c.Restore(it); err != nil || read(t, p) != "x" || exists(it.InfoPath()) || exists(it.FilePath()) {
		t.Fatalf("restore: %v", err)
	}
	// destination taken: does not restore
	if err := c.Restore(it2); !errors.Is(err, os.ErrExist) || read(t, p) != "x" || !exists(it2.FilePath()) {
		t.Fatalf("restored over an existing item: %v", err)
	}
	// already restored: no longer in the trash
	if err := c.Restore(it); !errors.Is(err, ErrNotInTrash) {
		t.Errorf("restore twice: %v", err)
	}
}

func TestPutFolderAndLinkNotFollowed(t *testing.T) {
	c := homeCan(t)
	d := t.TempDir()
	write(t, filepath.Join(d, "folder", "a", "b.txt"), "b")
	if err := os.Symlink(filepath.Join(d, "folder"), filepath.Join(d, "shortcut")); err != nil {
		t.Fatal(err)
	}
	it, err := c.Put(filepath.Join(d, "shortcut"))
	if err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Lstat(it.FilePath()); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Error("the link should go to the trash as a link")
	}
	if read(t, filepath.Join(d, "folder", "a", "b.txt")) != "b" {
		t.Fatal("followed the link")
	}
	it, err = c.Put(filepath.Join(d, "folder"))
	if err != nil || read(t, filepath.Join(it.FilePath(), "a", "b.txt")) != "b" {
		t.Fatal(err)
	}
	if err := c.Restore(it); err != nil || read(t, filepath.Join(d, "folder", "a", "b.txt")) != "b" {
		t.Fatal(err)
	}
}

func TestPutRejectsTheTrashItself(t *testing.T) {
	c := homeCan(t)
	write(t, filepath.Join(c.Home, "files", "x"), "")
	if _, err := c.Put(c.Home); !errors.Is(err, ErrIsTrash) {
		t.Errorf("moved the trash to the trash: %v", err)
	}
	if _, err := c.Put(filepath.Join(c.Home, "files", "x")); !errors.Is(err, ErrIsTrash) {
		t.Errorf("item already in the trash: %v", err)
	}
}

func TestOtherVolumeCopiesAndRemoves(t *testing.T) {
	c := homeCan(t)
	d := t.TempDir()
	write(t, filepath.Join(d, "p", "f.txt"), "f")
	old := renameNoReplace
	renameNoReplace = func(o, n string) error { return &os.LinkError{Op: "rename", Old: o, New: n, Err: syscall.EXDEV} }
	defer func() { renameNoReplace = old }()
	it, err := c.Put(filepath.Join(d, "p"))
	if err != nil {
		t.Fatal(err)
	}
	if exists(filepath.Join(d, "p")) || read(t, filepath.Join(it.FilePath(), "f.txt")) != "f" {
		t.Fatal("copy fallback")
	}
	renameNoReplace = old
	if err := c.Restore(it); err != nil || read(t, filepath.Join(d, "p", "f.txt")) != "f" {
		t.Fatal(err)
	}
}

func TestVolumeTrash(t *testing.T) {
	top := t.TempDir()
	c := &Can{UID: os.Getuid(), Now: fixedNow, TopDir: func(string) (string, error) { return top, nil }}
	p := filepath.Join(top, "dir", "a b.txt")
	write(t, p, "a")
	if !c.Fast(p) {
		t.Fatal("volume trash should be fast")
	}
	it, err := c.Put(p)
	if err != nil {
		t.Fatal(err)
	}
	vt := filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))
	if it.Dir != vt {
		t.Fatalf("dir: %s", it.Dir)
	}
	if fi, _ := os.Lstat(vt); fi.Mode().Perm() != 0o700 {
		t.Errorf("permissions: %v", fi.Mode())
	}
	if !strings.Contains(read(t, it.InfoPath()), "Path=dir/a%20b.txt\n") {
		t.Errorf("path relative to the top: %s", read(t, it.InfoPath()))
	}
	if err := c.Restore(it); err != nil || read(t, p) != "a" {
		t.Fatal(err)
	}
}

func TestVolumeTrashAdminWithSticky(t *testing.T) {
	top := t.TempDir()
	if err := os.Mkdir(filepath.Join(top, ".Trash"), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(top, ".Trash"), 0o777|os.ModeSticky); err != nil {
		t.Fatal(err)
	}
	c := &Can{UID: os.Getuid(), TopDir: func(string) (string, error) { return top, nil }}
	write(t, filepath.Join(top, "f"), "")
	it, err := c.Put(filepath.Join(top, "f"))
	if err != nil || it.Dir != filepath.Join(top, ".Trash", strconv.Itoa(os.Getuid())) {
		t.Fatalf("%+v %v", it, err)
	}
}

func TestVolumeTrashRejectsLink(t *testing.T) {
	top, other := t.TempDir(), t.TempDir()
	if err := os.Symlink(other, filepath.Join(top, ".Trash-"+strconv.Itoa(os.Getuid()))); err != nil {
		t.Fatal(err)
	}
	c := &Can{UID: os.Getuid(), TopDir: func(string) (string, error) { return top, nil }}
	write(t, filepath.Join(top, "f"), "")
	if _, err := c.Put(filepath.Join(top, "f")); err == nil {
		t.Fatal("used a trash that is a link")
	}
	if !exists(filepath.Join(top, "f")) {
		t.Fatal("item vanished")
	}
}

func TestTopDirByDevice(t *testing.T) {
	c := &Can{}
	d := t.TempDir()
	top, err := c.topDir(filepath.Join(d, "x"))
	if err != nil || !isWithin(d, top) {
		t.Errorf("top %q of %q: %v", top, d, err)
	}
}
