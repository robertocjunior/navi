package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestCopyTreePreservesStructureAndSymlinksWithoutOverwriting(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src")
	sub := filepath.Join(src, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "hello.txt"), []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("hello.txt", filepath.Join(sub, "link.txt")); err != nil {
		t.Fatal(err)
	}

	dst := filepath.Join(root, "dst")
	if err := CopyTree(context.Background(), src, dst); err != nil {
		t.Fatalf("CopyTree: %v", err)
	}

	got, err := os.ReadFile(filepath.Join(dst, "sub", "hello.txt"))
	if err != nil || string(got) != "hello world" {
		t.Fatalf("copied file = %q, err=%v", got, err)
	}
	lfi, err := os.Lstat(filepath.Join(dst, "sub", "link.txt"))
	if err != nil || lfi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("expected symlink preserved, mode=%v err=%v", lfi, err)
	}
	target, err := os.Readlink(filepath.Join(dst, "sub", "link.txt"))
	if err != nil || target != "hello.txt" {
		t.Fatalf("symlink target = %q, err=%v", target, err)
	}

	// Copying onto an existing destination must fail without overwriting.
	if err := CopyTree(context.Background(), src, dst); err == nil {
		t.Fatal("expected CopyTree to fail when destination already exists")
	}

	// Cancelled context aborts copy.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := CopyTree(ctx, src, filepath.Join(root, "dst2")); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
}

func TestRenameCheckedRefusesOverwrite(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.txt")
	b := filepath.Join(dir, "b.txt")
	c := filepath.Join(dir, "c.txt")
	if err := os.WriteFile(a, []byte("from-a"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("keep-b"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Must refuse to overwrite b.txt.
	if err := renameChecked(a, b); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected os.ErrExist, got %v", err)
	}
	if got, _ := os.ReadFile(b); string(got) != "keep-b" {
		t.Fatalf("b.txt was overwritten: %q", got)
	}

	// Must succeed when destination is free.
	if err := renameChecked(a, c); err != nil {
		t.Fatalf("renameChecked to free dst: %v", err)
	}
	if got, err := os.ReadFile(c); err != nil || string(got) != "from-a" {
		t.Fatalf("c.txt = %q, err=%v", got, err)
	}
	if _, err := os.Lstat(a); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected a.txt removed after rename, err=%v", err)
	}
}
