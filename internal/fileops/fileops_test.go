package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/robertocjunior/navi/internal/i18n"
)

func write(t *testing.T, p, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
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

func TestUniqueName(t *testing.T) {
	d := t.TempDir()
	if got := UniqueName(d, "a.txt"); got != filepath.Join(d, "a.txt") {
		t.Errorf("free: %s", got)
	}
	write(t, filepath.Join(d, "a.txt"), "")
	if got := filepath.Base(UniqueName(d, "a.txt")); got != "a - Copy.txt" {
		t.Errorf("1st conflict: %s", got)
	}
	write(t, filepath.Join(d, "a - Copy.txt"), "")
	if got := filepath.Base(UniqueName(d, "a.txt")); got != "a - Copy (2).txt" {
		t.Errorf("2nd conflict: %s", got)
	}
	write(t, filepath.Join(d, ".bashrc"), "")
	if got := filepath.Base(UniqueName(d, ".bashrc")); got != ".bashrc - Copy" {
		t.Errorf("hidden: %s", got)
	}
}

func TestUniqueNameFollowsTheLanguage(t *testing.T) {
	i18n.SetLanguage("pt-BR")
	t.Cleanup(func() { i18n.SetLanguage("en") })
	d := t.TempDir()
	write(t, filepath.Join(d, "a.txt"), "")
	if got := filepath.Base(UniqueName(d, "a.txt")); got != "a - Cópia.txt" {
		t.Errorf("pt-BR: %s", got)
	}
	write(t, filepath.Join(d, "a - Cópia.txt"), "")
	if got := filepath.Base(UniqueName(d, "a.txt")); got != "a - Cópia (2).txt" {
		t.Errorf("pt-BR 2nd: %s", got)
	}
}

func TestCopyFileAndFolder(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "f.txt"), "content")
	write(t, filepath.Join(src, "folder", "sub", "g.txt"), "g")
	if err := os.Symlink("sub/g.txt", filepath.Join(src, "folder", "link")); err != nil {
		t.Fatal(err)
	}
	var last int64
	res := Run(context.Background(), Copy, []string{filepath.Join(src, "f.txt"), filepath.Join(src, "folder")}, dst,
		func(done, total int64, _ string) { last = done })
	if len(res.Errors) > 0 || len(res.Created) != 2 {
		t.Fatalf("%+v", res)
	}
	if read(t, filepath.Join(dst, "f.txt")) != "content" || read(t, filepath.Join(dst, "folder", "sub", "g.txt")) != "g" {
		t.Error("wrong content")
	}
	if tg, err := os.Readlink(filepath.Join(dst, "folder", "link")); err != nil || tg != "sub/g.txt" {
		t.Errorf("symlink not copied as a symlink: %q %v", tg, err)
	}
	if fi, _ := os.Stat(filepath.Join(dst, "f.txt")); fi.Mode().Perm() != 0o640 {
		t.Errorf("permissions: %v", fi.Mode().Perm())
	}
	if last != int64(len("content")+1) {
		t.Errorf("final progress %d", last)
	}
	// source untouched
	if read(t, filepath.Join(src, "f.txt")) != "content" {
		t.Error("source changed")
	}
}

func TestCopyIntoSameFolderNeverOverwrites(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a.txt"), "original")
	res := Run(context.Background(), Copy, []string{filepath.Join(d, "a.txt")}, d, nil)
	if len(res.Created) != 1 || filepath.Base(res.Created[0]) != "a - Copy.txt" {
		t.Fatalf("%+v", res)
	}
	if read(t, filepath.Join(d, "a.txt")) != "original" {
		t.Error("original overwritten")
	}
}

func TestMoveNeverOverwrites(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new")
	write(t, filepath.Join(dst, "a.txt"), "existing")
	res := Run(context.Background(), Move, []string{filepath.Join(src, "a.txt")}, dst, nil)
	if len(res.Errors) > 0 || len(res.Created) != 1 {
		t.Fatalf("%+v", res)
	}
	if read(t, filepath.Join(dst, "a.txt")) != "existing" || read(t, filepath.Join(dst, "a - Copy.txt")) != "new" {
		t.Error("conflict handled wrong")
	}
	if _, err := os.Stat(filepath.Join(src, "a.txt")); !os.IsNotExist(err) {
		t.Error("source not removed")
	}
}

func TestMoveIntoSameFolderSkips(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a.txt"), "x")
	res := Run(context.Background(), Move, []string{filepath.Join(d, "a.txt")}, d, nil)
	if res.Skipped != 1 || len(res.Created) != 0 || read(t, filepath.Join(d, "a.txt")) != "x" {
		t.Errorf("%+v", res)
	}
}

func TestFolderIntoItself(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "p")
	write(t, filepath.Join(p, "sub", "x"), "x")
	for _, mode := range []Mode{Copy, Move} {
		for _, dest := range []string{p, filepath.Join(p, "sub")} {
			res := Run(context.Background(), mode, []string{p}, dest, nil)
			if len(res.Errors) != 1 || !errors.Is(res.Errors[0], ErrIntoItself) {
				t.Errorf("mode %d → %s: %+v", mode, dest, res)
			}
		}
	}
	// "p2" is not inside "p" (a string prefix does not count)
	p2 := filepath.Join(d, "p2")
	if err := os.Mkdir(p2, 0o755); err != nil {
		t.Fatal(err)
	}
	if res := Run(context.Background(), Copy, []string{p}, p2, nil); len(res.Errors) != 0 {
		t.Errorf("p → p2: %+v", res)
	}
}

func TestCancellation(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a"), "a")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := Run(ctx, Copy, []string{filepath.Join(src, "a")}, dst, nil)
	if len(res.Errors) == 0 || len(res.Created) != 0 {
		t.Errorf("%+v", res)
	}
	if _, err := os.Stat(filepath.Join(dst, "a")); !os.IsNotExist(err) {
		t.Error("file created despite cancellation")
	}
}
