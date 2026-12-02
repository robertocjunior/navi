package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// simulateEXDEV makes every rename fail as a move between partitions, so the
// copy + remove-source path is exercised.
func simulateEXDEV(t *testing.T) {
	t.Helper()
	orig := renameNoReplace
	renameNoReplace = func(o, n string) error {
		return &os.LinkError{Op: "rename", Old: o, New: n, Err: syscall.EXDEV}
	}
	t.Cleanup(func() { renameNoReplace = orig })
}

func TestMoveAcrossPartitionsCopiesThenRemovesSource(t *testing.T) {
	simulateEXDEV(t)
	d := t.TempDir()
	src, dst := filepath.Join(d, "src"), filepath.Join(d, "dst")
	if err := os.MkdirAll(filepath.Join(src, "dir", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(dst, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "dir", "sub", "f.txt"), []byte("data"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("A"), 0o600); err != nil {
		t.Fatal(err)
	}

	res := Run(context.Background(), Move, []string{filepath.Join(src, "dir"), filepath.Join(src, "a.txt")}, dst, nil)
	if len(res.Errors) != 0 {
		t.Fatalf("errors: %v", res.Errors)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "dir", "sub", "f.txt")); err != nil || string(b) != "data" {
		t.Errorf("folder content not copied: %q %v", b, err)
	}
	if fi, err := os.Stat(filepath.Join(dst, "a.txt")); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file not copied with its mode: %v %v", fi, err)
	}
	for _, p := range []string{filepath.Join(src, "dir"), filepath.Join(src, "a.txt")} {
		if _, err := os.Lstat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("source %s not removed after the copy", p)
		}
	}
	if len(res.Changes) != 2 || res.Changes[0].Src == "" || res.Changes[0].Dst == "" {
		t.Errorf("undo information incomplete: %+v", res.Changes)
	}
}

// If the copy fails, the source must stay intact (never delete before copying).
func TestMoveAcrossPartitionsKeepsSourceWhenCopyFails(t *testing.T) {
	simulateEXDEV(t)
	d := t.TempDir()
	src := filepath.Join(d, "a.txt")
	if err := os.WriteFile(src, []byte("A"), 0o644); err != nil {
		t.Fatal(err)
	}
	// destination parent missing in a read-only folder: the copy cannot happen
	ro := filepath.Join(d, "ro")
	if err := os.Mkdir(ro, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ro, 0o700) })
	if os.Geteuid() == 0 {
		t.Skip("root ignores permissions")
	}
	if err := MoveTo(context.Background(), src, filepath.Join(ro, "a.txt")); err == nil {
		t.Fatal("copy into a read-only folder should fail")
	}
	if b, err := os.ReadFile(src); err != nil || string(b) != "A" {
		t.Errorf("source lost after a failed move: %q %v", b, err)
	}
	res := Run(context.Background(), Move, []string{src}, ro, nil)
	if len(res.Errors) == 0 || len(res.Created) != 0 {
		t.Errorf("failed move reported as success: %+v", res)
	}
	if _, err := os.Stat(src); err != nil {
		t.Errorf("source lost after a failed Run(Move): %v", err)
	}
}

func TestMoveToAcrossPartitions(t *testing.T) {
	simulateEXDEV(t)
	d := t.TempDir()
	src := filepath.Join(d, "tree")
	if err := os.MkdirAll(filepath.Join(src, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "x", "f"), []byte("F"), 0o644); err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(d, "new", "parent", "tree") // parent created by MoveTo
	if err := MoveTo(context.Background(), src, dst); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(dst, "x", "f")); err != nil || string(b) != "F" {
		t.Errorf("not copied: %q %v", b, err)
	}
	if _, err := os.Lstat(src); !errors.Is(err, os.ErrNotExist) {
		t.Error("source not removed")
	}

	// cancelled copy: partial destination removed, source kept
	src2 := filepath.Join(d, "tree2")
	if err := os.MkdirAll(src2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src2, "f"), []byte("F"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	dst2 := filepath.Join(d, "dst2")
	if err := MoveTo(ctx, src2, dst2); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled move: %v", err)
	}
	if _, err := os.Lstat(dst2); !errors.Is(err, os.ErrNotExist) {
		t.Error("partial destination left behind")
	}
	if _, err := os.Stat(filepath.Join(src2, "f")); err != nil {
		t.Error("source lost after a cancelled move")
	}
}
