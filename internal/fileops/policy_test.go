package fileops

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// discardTo moves the existing item to the bin folder (simulates the Trash).
func discardTo(t *testing.T, bin string, got *[]string) func(string) error {
	return func(p string) error {
		*got = append(*got, p)
		return os.Rename(p, filepath.Join(bin, filepath.Base(p)+"."+string(rune('a'+len(*got)))))
	}
}

func TestDefaultKeepsBoth(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new")
	write(t, filepath.Join(dst, "a.txt"), "old")
	res := Run(context.Background(), Copy, []string{filepath.Join(src, "a.txt")}, dst, nil)
	if len(res.Errors) > 0 || read(t, filepath.Join(dst, "a.txt")) != "old" || read(t, filepath.Join(dst, "a - Copy.txt")) != "new" {
		t.Fatalf("%+v", res)
	}
	if len(res.Changes) != 1 || res.Changes[0].Dst != filepath.Join(dst, "a - Copy.txt") || res.Changes[0].Src != "" {
		t.Errorf("changes: %+v", res.Changes)
	}
}

func TestReplaceFile(t *testing.T) {
	src, dst, bin := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new")
	write(t, filepath.Join(dst, "a.txt"), "old")
	var gone []string
	res := RunOpts(context.Background(), Copy, []string{filepath.Join(src, "a.txt")}, dst, nil,
		Options{Policy: Replace, Discard: discardTo(t, bin, &gone)})
	if len(res.Errors) > 0 || read(t, filepath.Join(dst, "a.txt")) != "new" || len(gone) != 1 {
		t.Fatalf("%+v %v", res, gone)
	}
	if exists(filepath.Join(dst, "a - Copy.txt")) {
		t.Error("created a copy when replacing")
	}
}

func TestReplaceWithoutDiscardKeepsBoth(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new")
	write(t, filepath.Join(dst, "a.txt"), "old")
	RunOpts(context.Background(), Copy, []string{filepath.Join(src, "a.txt")}, dst, nil, Options{Policy: Replace})
	if read(t, filepath.Join(dst, "a.txt")) != "old" {
		t.Fatal("overwrote without Discard")
	}
}

func TestSkipFile(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "a.txt"), "new")
	write(t, filepath.Join(src, "b.txt"), "b")
	write(t, filepath.Join(dst, "a.txt"), "old")
	res := RunOpts(context.Background(), Move, []string{filepath.Join(src, "a.txt"), filepath.Join(src, "b.txt")}, dst, nil,
		Options{Policy: Skip})
	if read(t, filepath.Join(dst, "a.txt")) != "old" || !exists(filepath.Join(src, "a.txt")) || res.Skipped != 1 {
		t.Fatalf("%+v", res)
	}
	if !exists(filepath.Join(dst, "b.txt")) || exists(filepath.Join(src, "b.txt")) {
		t.Error("item without conflict was not moved")
	}
	if len(res.Changes) != 1 || res.Changes[0].Src != filepath.Join(src, "b.txt") {
		t.Errorf("changes: %+v", res.Changes)
	}
}

func TestMergeFoldersWithReplace(t *testing.T) {
	src, dst, bin := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "p", "same.txt"), "new")
	write(t, filepath.Join(src, "p", "source-only.txt"), "o")
	write(t, filepath.Join(src, "p", "sub", "x.txt"), "x-new")
	write(t, filepath.Join(src, "p", "kind"), "file") // file vs folder
	write(t, filepath.Join(dst, "p", "same.txt"), "old")
	write(t, filepath.Join(dst, "p", "dest-only.txt"), "d")
	write(t, filepath.Join(dst, "p", "sub", "x.txt"), "x-old")
	write(t, filepath.Join(dst, "p", "kind", "inside.txt"), "")
	var gone []string
	res := RunOpts(context.Background(), Move, []string{filepath.Join(src, "p")}, dst, nil,
		Options{Policy: Replace, Discard: discardTo(t, bin, &gone)})
	if len(res.Errors) > 0 {
		t.Fatalf("%+v", res)
	}
	p := filepath.Join(dst, "p")
	if read(t, filepath.Join(p, "same.txt")) != "new" || read(t, filepath.Join(p, "sub", "x.txt")) != "x-new" ||
		read(t, filepath.Join(p, "dest-only.txt")) != "d" || read(t, filepath.Join(p, "source-only.txt")) != "o" {
		t.Error("wrong merge")
	}
	if !exists(filepath.Join(p, "kind", "inside.txt")) || read(t, filepath.Join(p, "kind - Copy")) != "file" {
		t.Error("file vs folder should keep both")
	}
	if len(gone) != 2 {
		t.Errorf("discarded: %v", gone)
	}
	if exists(filepath.Join(src, "p")) {
		t.Error("empty source folder should be removed after moving")
	}
	if len(res.Created) != 1 || res.Created[0] != p || len(res.Changes) != 4 {
		t.Errorf("created %v changes %+v", res.Created, res.Changes)
	}
}

func TestMergeFoldersWithSkipCopy(t *testing.T) {
	src, dst := t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "p", "same.txt"), "new")
	write(t, filepath.Join(src, "p", "new.txt"), "n")
	write(t, filepath.Join(dst, "p", "same.txt"), "old")
	res := RunOpts(context.Background(), Copy, []string{filepath.Join(src, "p")}, dst, nil, Options{Policy: Skip})
	if read(t, filepath.Join(dst, "p", "same.txt")) != "old" || read(t, filepath.Join(dst, "p", "new.txt")) != "n" {
		t.Fatalf("%+v", res)
	}
	if res.Skipped != 1 || len(res.Changes) != 1 || res.Changes[0].Dst != filepath.Join(dst, "p", "new.txt") {
		t.Errorf("%+v", res)
	}
}

func TestPolicyInSameFolderAlwaysCopies(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a.txt"), "a")
	var gone []string
	res := RunOpts(context.Background(), Copy, []string{filepath.Join(d, "a.txt")}, d, nil,
		Options{Policy: Replace, Discard: discardTo(t, t.TempDir(), &gone)})
	if len(gone) != 0 || read(t, filepath.Join(d, "a.txt")) != "a" || !exists(filepath.Join(d, "a - Copy.txt")) {
		t.Fatalf("%+v %v", res, gone)
	}
}

func TestDuplicateSourceNamesDoNotReplaceEachOther(t *testing.T) {
	s1, s2, dst := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(s1, "a.txt"), "1")
	write(t, filepath.Join(s2, "a.txt"), "2")
	var gone []string
	RunOpts(context.Background(), Copy, []string{filepath.Join(s1, "a.txt"), filepath.Join(s2, "a.txt")}, dst, nil,
		Options{Policy: Replace, Discard: discardTo(t, t.TempDir(), &gone)})
	if len(gone) != 0 || read(t, filepath.Join(dst, "a.txt")) != "1" || read(t, filepath.Join(dst, "a - Copy.txt")) != "2" {
		t.Fatalf("the second replaced the first: %v", gone)
	}
}

func TestLinkIsNotFollowedInMerge(t *testing.T) {
	src, dst, target := t.TempDir(), t.TempDir(), t.TempDir()
	write(t, filepath.Join(src, "p", "f.txt"), "f")
	write(t, filepath.Join(target, "f.txt"), "target")
	if err := os.Symlink(target, filepath.Join(dst, "p")); err != nil {
		t.Fatal(err)
	}
	var gone []string
	RunOpts(context.Background(), Copy, []string{filepath.Join(src, "p")}, dst, nil,
		Options{Policy: Replace, Discard: discardTo(t, t.TempDir(), &gone)})
	if read(t, filepath.Join(target, "f.txt")) != "target" || len(gone) != 0 || !exists(filepath.Join(dst, "p - Copy", "f.txt")) {
		t.Error("followed the destination link")
	}
}

func TestRenameNoReplaceAndMoveTo(t *testing.T) {
	d := t.TempDir()
	write(t, filepath.Join(d, "a"), "a")
	write(t, filepath.Join(d, "b"), "b")
	if err := RenameNoReplace(filepath.Join(d, "a"), filepath.Join(d, "b")); !errors.Is(err, os.ErrExist) {
		t.Fatalf("expected ErrExist: %v", err)
	}
	if read(t, filepath.Join(d, "b")) != "b" {
		t.Fatal("overwrote")
	}
	if err := MoveTo(context.Background(), filepath.Join(d, "a"), filepath.Join(d, "x", "y", "a")); err != nil {
		t.Fatal(err)
	}
	if read(t, filepath.Join(d, "x", "y", "a")) != "a" || exists(filepath.Join(d, "a")) {
		t.Error("MoveTo")
	}
	if err := MoveTo(context.Background(), filepath.Join(d, "b"), filepath.Join(d, "x", "y", "a")); !errors.Is(err, os.ErrExist) {
		t.Errorf("MoveTo onto existing: %v", err)
	}
}
