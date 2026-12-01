package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---------- archive generators (including malicious ones) ----------

type zent struct {
	name    string
	body    string
	mode    fs.FileMode // 0 = file 0644
	symlink string      // != "" → symbolic link with this target
	big     int         // > 0 → body = big zeros (high compression)
}

func writeZip(t *testing.T, path string, ents []zent) {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, e := range ents {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate, Modified: time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)}
		switch {
		case e.symlink != "":
			h.SetMode(fs.ModeSymlink | 0o777)
		case e.mode != 0:
			h.SetMode(e.mode)
		default:
			h.SetMode(0o644)
		}
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		body := []byte(e.body)
		if e.symlink != "" {
			body = []byte(e.symlink)
		}
		if e.big > 0 {
			body = make([]byte, e.big)
		}
		if _, err := w.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

type tent struct {
	name, body, link string
	typ              byte
	mode             int64
}

func writeTar(t *testing.T, path string, gz bool, ents []tent) {
	t.Helper()
	var buf bytes.Buffer
	var tw *tar.Writer
	var gw *gzip.Writer
	if gz {
		gw = gzip.NewWriter(&buf)
		tw = tar.NewWriter(gw)
	} else {
		tw = tar.NewWriter(&buf)
	}
	for _, e := range ents {
		mode := e.mode
		if mode == 0 {
			mode = 0o644
		}
		typ := e.typ
		if typ == 0 {
			typ = tar.TypeReg
		}
		h := &tar.Header{Name: e.name, Typeflag: typ, Mode: mode, Linkname: e.link, ModTime: time.Unix(1600000000, 0)}
		if typ == tar.TypeReg {
			h.Size = int64(len(e.body))
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if typ == tar.TypeReg {
			if _, err := tw.Write([]byte(e.body)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if gw != nil {
		if err := gw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

// sandbox: base/ holds "arc" (where the archive lives), "dest" (extraction)
// and "outside" (must not be touched).
func sandbox(t *testing.T) (arc, dest, outside string) {
	t.Helper()
	base := t.TempDir()
	arc, dest, outside = filepath.Join(base, "arc"), filepath.Join(base, "dest"), filepath.Join(base, "outside")
	for _, d := range []string{arc, dest, outside} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return
}

func listAll(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if p != root {
			r, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(r))
		}
		return nil
	})
	return out
}

func mustEmpty(t *testing.T, dir string) {
	t.Helper()
	if l := listAll(t, dir); len(l) > 0 {
		t.Fatalf("wrote outside the extraction folder: %v", l)
	}
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func extract(t *testing.T, a, dest string, newFolder bool, lim Limits) (Result, error) {
	t.Helper()
	return Extract(context.Background(), a, dest, newFolder, lim, nil)
}

// ---------- tests ----------

func TestSafeRel(t *testing.T) {
	ok := map[string]string{"a/b.txt": "a/b.txt", "./a//b/": "a/b", `a\b`: "a/b", "": "", "./": "", "x/a:b": "x/a:b"}
	for in, want := range ok {
		got, err := SafeRel(in)
		if err != nil || got != want {
			t.Errorf("SafeRel(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"../x", "a/../../x", "a/..", "/etc/passwd", `\\srv\share\x`, `C:\Windows\x`, "c:x", "a:b",
		`..\..\x`, `a\..\..\x`, "x\x00y", "//x"} {
		if got, err := SafeRel(in); err == nil {
			t.Errorf("SafeRel(%q) accepted: %q", in, got)
		}
	}
}

func TestCompressAndExtractRoundTrip(t *testing.T) {
	src := t.TempDir()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(src, "folder", "sub"), 0o755))
	must(os.WriteFile(filepath.Join(src, "folder", "a.txt"), []byte("hello"), 0o640))
	must(os.WriteFile(filepath.Join(src, "folder", "sub", "run.sh"), []byte("#!/bin/sh\n"), 0o755))
	must(os.Symlink("a.txt", filepath.Join(src, "folder", "link")))
	mt := time.Date(2021, 5, 6, 7, 8, 9, 0, time.Local)
	must(os.Chtimes(filepath.Join(src, "folder", "a.txt"), mt, mt))
	fifo := filepath.Join(src, "folder", "fifo")
	hasFifo := mkfifo(fifo) == nil

	out := t.TempDir()
	res, err := Compress(context.Background(), out, "folder.zip", []string{filepath.Join(src, "folder")}, nil)
	must(err)
	if len(res.Created) != 1 || filepath.Base(res.Created[0]) != "folder.zip" {
		t.Fatalf("Created = %v", res.Created)
	}
	if hasFifo && (len(res.Warnings) != 1 || res.Warnings[0].Name != "folder/fifo" || res.Warnings[0].Code != WarnSpecial) {
		t.Errorf("FIFO should produce a warning: %v", res.Warnings)
	}
	// names with "/" and folders with a trailing slash
	zr, err := zip.OpenReader(res.Created[0])
	must(err)
	var names []string
	for _, f := range zr.File {
		names = append(names, f.Name)
	}
	zr.Close()
	want := "folder/ folder/a.txt folder/link folder/sub/ folder/sub/run.sh"
	if strings.Join(names, " ") != want {
		t.Errorf("entries = %v", names)
	}

	// second ZIP with the same name: never overwrites
	res2, err := Compress(context.Background(), out, "folder.zip", []string{filepath.Join(src, "folder")}, nil)
	must(err)
	if filepath.Base(res2.Created[0]) != "folder (2).zip" {
		t.Errorf("unique name = %v", res2.Created)
	}

	dest := t.TempDir()
	r, err := extract(t, res.Created[0], dest, false, DefaultLimits)
	must(err)
	if len(r.Warnings) > 0 {
		t.Errorf("unexpected warnings: %v", r.Warnings)
	}
	if readFile(t, filepath.Join(dest, "folder", "a.txt")) != "hello" {
		t.Error("content")
	}
	fi, err := os.Stat(filepath.Join(dest, "folder", "sub", "run.sh"))
	must(err)
	if fi.Mode().Perm()&0o100 == 0 {
		t.Errorf("lost the execute bit: %v", fi.Mode())
	}
	fi, _ = os.Stat(filepath.Join(dest, "folder", "a.txt"))
	if !fi.ModTime().Equal(mt) {
		t.Errorf("time = %v; want %v", fi.ModTime(), mt)
	}
	if l, err := os.Readlink(filepath.Join(dest, "folder", "link")); err != nil || l != "a.txt" {
		t.Errorf("link = %q, %v", l, err)
	}

	// Extract here again: the conflict becomes "folder (2)"
	r, err = extract(t, res.Created[0], dest, false, DefaultLimits)
	must(err)
	if len(r.Created) != 1 || filepath.Base(r.Created[0]) != "folder (2)" {
		t.Errorf("conflict: %v", r.Created)
	}
	// Extract to a new folder: "folder", then "folder (2)"
	d2 := t.TempDir()
	r, err = extract(t, res.Created[0], d2, true, DefaultLimits)
	must(err)
	if filepath.Base(r.Created[0]) != "folder" || readFile(t, filepath.Join(d2, "folder", "folder", "a.txt")) != "hello" {
		t.Errorf("new folder: %v", r.Created)
	}
	r, err = extract(t, res.Created[0], d2, true, DefaultLimits)
	must(err)
	if filepath.Base(r.Created[0]) != "folder (2)" {
		t.Errorf("unique new folder: %v", r.Created)
	}
}

func TestZipSlip(t *testing.T) {
	arc, dest, outside := sandbox(t)
	a := filepath.Join(arc, "mal.zip")
	writeZip(t, a, []zent{
		{name: "../outside/evil1.txt", body: "x"},
		{name: "ok/../../outside/evil2.txt", body: "x"},
		{name: `..\outside\evil3.txt`, body: "x"},
		{name: `ok\..\..\outside\evil4.txt`, body: "x"},
		{name: "/tmp/evil5.txt", body: "x"},
		{name: `C:\evil6.txt`, body: "x"},
		{name: "C:evil7.txt", body: "x"},
		{name: "good.txt", body: "ok"},
	})
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	mustEmpty(t, outside)
	if got := listAll(t, dest); strings.Join(got, ",") != "good.txt" {
		t.Errorf("destination = %v", got)
	}
	if len(res.Warnings) != 7 {
		t.Errorf("warnings = %d: %v", len(res.Warnings), res.Warnings)
	}
	if _, err := os.Lstat("/tmp/evil5.txt"); err == nil {
		t.Error("absolute path was written")
	}
}

func TestTarSlipAndSymlinks(t *testing.T) {
	arc, dest, outside := sandbox(t)
	a := filepath.Join(arc, "mal.tar.gz")
	writeTar(t, a, true, []tent{
		{name: "../outside/evil.txt", body: "x"},
		{name: "/abs.txt", body: "x"},
		// symlink pointing outside, then a file written "through" it
		{name: "escape", typ: tar.TypeSymlink, link: "../outside"},
		{name: "escape/evil.txt", body: "x"},
		{name: "abs", typ: tar.TypeSymlink, link: outside},
		{name: "abs/evil.txt", body: "x"},
		{name: "d/deep", typ: tar.TypeSymlink, link: "../../outside"},
		// symlink pointing inside (valid) and a file written through it: blocked
		{name: "sub/", typ: tar.TypeDir, mode: 0o755},
		{name: "inside", typ: tar.TypeSymlink, link: "sub"},
		{name: "inside/x.txt", body: "x"},
		{name: "sub/l2", typ: tar.TypeSymlink, link: "../inside"},
		{name: "sub/l2/y.txt", body: "x"},
		// hard link to outside the archive
		{name: "hl", typ: tar.TypeLink, link: "../outside/secret"},
		// special types
		{name: "fifo", typ: tar.TypeFifo},
		{name: "dev", typ: tar.TypeChar},
		// setuid stripped
		{name: "suid", body: "x", mode: 0o4755},
	})
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if got := listAll(t, outside); strings.Join(got, ",") != "secret" {
		t.Fatalf("outside folder changed: %v", got)
	}
	// "escape/evil.txt" and "abs/evil.txt" become plain folders (the links were refused)
	for _, p := range []string{"escape", "abs", "d/deep", "hl", "fifo", "dev", "sub/l2/y.txt", "inside/x.txt"} {
		fi, err := os.Lstat(filepath.Join(dest, p))
		if p == "escape" || p == "abs" {
			if err != nil || fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
				t.Errorf("%s should be a plain folder: %v %v", p, fi, err)
			}
			continue
		}
		if err == nil {
			t.Errorf("%s should not exist (%v)", p, fi.Mode())
		}
	}
	if l, err := os.Readlink(filepath.Join(dest, "inside")); err != nil || l != "sub" {
		t.Errorf("valid internal symlink should exist: %q %v", l, err)
	}
	if l, err := os.Readlink(filepath.Join(dest, "sub", "l2")); err != nil || l != "../inside" {
		t.Errorf("internal symlink l2: %q %v", l, err)
	}
	if entries, _ := os.ReadDir(filepath.Join(dest, "sub")); len(entries) != 1 {
		t.Errorf("nothing may be written through links: %v", entries)
	}
	fi, err := os.Stat(filepath.Join(dest, "suid"))
	if err != nil || fi.Mode()&(fs.ModeSetuid|fs.ModeSetgid|fs.ModeSticky) != 0 {
		t.Errorf("setuid not stripped: %v %v", fi, err)
	}
	if len(res.Warnings) < 10 {
		t.Errorf("warnings = %v", res.Warnings)
	}
}

func TestZipSymlinkToOutside(t *testing.T) {
	arc, dest, outside := sandbox(t)
	a := filepath.Join(arc, "mal.zip")
	writeZip(t, a, []zent{
		{name: "l", symlink: "../outside"},
		{name: "l/x.txt", body: "x"},
		{name: "a/b", symlink: "../../outside/x"},
		{name: "c", symlink: "/etc/passwd"},
		{name: "ok", symlink: "a"},
	})
	if _, err := extract(t, a, dest, true, DefaultLimits); err != nil {
		t.Fatal(err)
	}
	mustEmpty(t, outside)
	root := filepath.Join(dest, "mal")
	if fi, err := os.Lstat(filepath.Join(root, "l")); err != nil || !fi.IsDir() {
		t.Errorf("l should be a plain folder: %v", err)
	}
	for _, p := range []string{"a/b", "c"} {
		if _, err := os.Lstat(filepath.Join(root, p)); err == nil {
			t.Errorf("%s should not exist", p)
		}
	}
	if l, _ := os.Readlink(filepath.Join(root, "ok")); l != "a" {
		t.Errorf("internal link ok = %q", l)
	}
}

func TestDoesNotTraverseExistingLinkInDestination(t *testing.T) {
	arc, dest, outside := sandbox(t)
	if err := os.Symlink(outside, filepath.Join(dest, "docs")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dest, "a.txt"), []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(arc, "x.zip")
	writeZip(t, a, []zent{{name: "docs/passwd", body: "evil"}, {name: "a.txt", body: "new"}})
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	mustEmpty(t, outside)
	if readFile(t, filepath.Join(dest, "a.txt")) != "original" {
		t.Error("overwrote an existing file")
	}
	if readFile(t, filepath.Join(dest, "docs (2)", "passwd")) != "evil" || readFile(t, filepath.Join(dest, "a (2).txt")) != "new" {
		t.Errorf("conflicts should become \"(2)\": %v", listAll(t, dest))
	}
	if len(res.Created) != 2 {
		t.Errorf("Created = %v", res.Created)
	}
}

func TestDuplicateEntry(t *testing.T) {
	arc, dest, _ := sandbox(t)
	a := filepath.Join(arc, "dup.zip")
	writeZip(t, a, []zent{
		{name: "a.txt", body: "first"}, {name: "a.txt", body: "second"},
		{name: "d/b.txt", body: "1"}, {name: "d/b.txt", body: "2"},
		{name: "s", symlink: "a.txt"}, {name: "s/x", body: "through link"},
	})
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dest, "a.txt")) != "first" || readFile(t, filepath.Join(dest, "d", "b.txt")) != "1" {
		t.Error("duplicate entry overwrote")
	}
	if readFile(t, filepath.Join(dest, "a.txt")) != "first" {
		t.Error("wrote through the link")
	}
	if len(res.Warnings) != 3 {
		t.Errorf("warnings = %v", res.Warnings)
	}
	if got := strings.Join(listAll(t, dest), ","); got != "a.txt,d,d/b.txt,s" {
		t.Errorf("destination = %s", got)
	}
}

func TestBombs(t *testing.T) {
	arc, dest, _ := sandbox(t)
	a := filepath.Join(arc, "bomb.zip")
	writeZip(t, a, []zent{{name: "ok.txt", body: "x"}, {name: "zeros.bin", big: 4 << 20}})

	cases := []struct {
		name string
		lim  Limits
	}{
		{"total", Limits{MaxTotal: 1 << 20, MaxEntries: 100, MaxRatio: 1 << 40, RatioMinBytes: 1 << 40}},
		{"ratio", Limits{MaxTotal: 1 << 40, MaxEntries: 100, MaxRatio: 50, RatioMinBytes: 64 << 10}},
		{"entries", Limits{MaxTotal: 1 << 40, MaxEntries: 1, MaxRatio: 1 << 40, RatioMinBytes: 1 << 40}},
	}
	for _, c := range cases {
		for _, nf := range []bool{false, true} {
			_, err := extract(t, a, dest, nf, c.lim)
			if !errors.Is(err, ErrLimit) {
				t.Errorf("%s (new folder=%v): error = %v", c.name, nf, err)
			}
			mustEmpty(t, dest) // nothing is left behind
		}
	}

	// tar.gz: uncompressed total unknown in advance; aborts midway
	tgz := filepath.Join(arc, "bomb.tgz")
	writeTar(t, tgz, true, []tent{{name: "a.txt", body: "1"}, {name: "z.bin", body: strings.Repeat("\x00", 2<<20)}})
	_, err := extract(t, tgz, dest, false, Limits{MaxTotal: 1 << 40, MaxEntries: 100, MaxRatio: 20, RatioMinBytes: 32 << 10})
	if !errors.Is(err, ErrLimit) {
		t.Errorf("tgz ratio: %v", err)
	}
	mustEmpty(t, dest)
}

func TestInternalHardlinkAndCancellation(t *testing.T) {
	arc, dest, _ := sandbox(t)
	a := filepath.Join(arc, "h.tar")
	writeTar(t, a, false, []tent{{name: "a.txt", body: "content"}, {name: "b.txt", typ: tar.TypeLink, link: "a.txt"}})
	if _, err := extract(t, a, dest, false, DefaultLimits); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(dest, "b.txt")) != "content" {
		t.Error("internal hard link not copied")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Extract(ctx, a, t.TempDir(), false, DefaultLimits, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation: %v", err)
	}
	if _, err := Compress(ctx, t.TempDir(), "x.zip", []string{a}, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("cancellation while compressing: %v", err)
	}
}

// tarBz2B64: tar.bz2 generated externally (the stdlib only reads bzip2) with
// "ok.txt" and "../outside/evil".
const tarBz2B64 = "QlpoOTFBWSZTWR7vJxgAAJV7gMkAAAJAAf+AIBB2LJ9QCAggAJKEqjJoyAABo0zUEkjU001GhtIPUGjTNvOlAigDX/CQJDjJCGr9KlAuMsryIhDCZT6afIVJBRgLxgRM8WcCL5yIOWdi0iknWZFXLRSjEWGwkIPikmQZEch84V1Irfe1MRINxdyRThQkB7vJxgA="

func TestTarBz2(t *testing.T) {
	arc, dest, outside := sandbox(t)
	b, err := base64.StdEncoding.DecodeString(tarBz2B64)
	if err != nil {
		t.Fatal(err)
	}
	a := filepath.Join(arc, "x.tbz2")
	if err := os.WriteFile(a, b, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	mustEmpty(t, outside)
	if readFile(t, filepath.Join(dest, "ok.txt")) != "bz" || len(res.Warnings) != 1 {
		t.Errorf("bz2: %v", res.Warnings)
	}
}

func TestNames(t *testing.T) {
	for in, want := range map[string]Format{"a.zip": Zip, "A.TGZ": TarGz, "x.tar.gz": TarGz, "x.tar.bz2": TarBz2,
		"x.tbz2": TarBz2, "x.tar": Tar, "x.gz": None, ".zip": None, "zip": None} {
		if got := Detect(in); got != want {
			t.Errorf("Detect(%q) = %v", in, got)
		}
	}
	if StemName("Photos.Tar.GZ") != "Photos" || StemName("a.zip") != "a" {
		t.Error("StemName")
	}
	d := t.TempDir()
	_ = os.WriteFile(filepath.Join(d, "rel.pdf"), nil, 0o644)
	_ = os.Mkdir(filepath.Join(d, "folder.v2"), 0o755)
	if n := ZipNameFor(d, []string{filepath.Join(d, "rel.pdf")}); n != "rel.zip" {
		t.Errorf("file: %s", n)
	}
	if n := ZipNameFor(d, []string{filepath.Join(d, "folder.v2")}); n != "folder.v2.zip" {
		t.Errorf("folder: %s", n)
	}
	if n := ZipNameFor(d, []string{"a", "b"}); n != filepath.Base(d)+".zip" {
		t.Errorf("several: %s", n)
	}
	if n := ZipNameFor("/", []string{"/a", "/b"}); n != "Archive.zip" {
		t.Errorf("root: %s", n)
	}
}

func TestInvalidArchiveLeavesNoEmptyFolder(t *testing.T) {
	arc, dest, _ := sandbox(t)
	a := filepath.Join(arc, "bad.zip")
	if err := os.WriteFile(a, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := extract(t, a, dest, true, DefaultLimits)
	if err == nil || len(res.Created) != 0 {
		t.Fatalf("err=%v created=%v", err, res.Created)
	}
	mustEmpty(t, dest)
}

// The package returns typed errors and warnings (translated by the UI), never
// UI text.
func TestTypedErrorsAndWarnings(t *testing.T) {
	for in, want := range map[string]error{"../x": ErrDotDot, "/etc/passwd": ErrAbsolute, "C:x": ErrDriveLetter, "x\x00y": ErrNulName} {
		if _, err := SafeRel(in); !errors.Is(err, want) {
			t.Errorf("SafeRel(%q) = %v; want %v", in, err, want)
		}
	}
	arc, dest, _ := sandbox(t)
	if _, err := extract(t, filepath.Join(arc, "x.rar"), dest, false, DefaultLimits); !errors.Is(err, ErrUnsupported) {
		t.Errorf("unsupported: %v", err)
	}
	bad := filepath.Join(arc, "bad.zip")
	if err := os.WriteFile(bad, []byte("not a zip"), 0o644); err != nil {
		t.Fatal(err)
	}
	var fe *FormatError
	if _, err := extract(t, bad, dest, false, DefaultLimits); !errors.As(err, &fe) || fe.Format != "ZIP" {
		t.Errorf("format error: %v", err)
	}
	a := filepath.Join(arc, "many.zip")
	writeZip(t, a, []zent{{name: "a", body: "1"}, {name: "b", body: "2"}})
	var le *LimitError
	_, err := extract(t, a, dest, false, Limits{MaxTotal: 1 << 40, MaxEntries: 1, MaxRatio: 1 << 40, RatioMinBytes: 1 << 40})
	if !errors.As(err, &le) || le.Kind != LimitEntries || le.Max != 1 || !errors.Is(err, ErrLimit) {
		t.Errorf("limit error: %#v", err)
	}
	w := Warning{Name: "l", Code: WarnSymlinkOutside, Detail: "../x"}
	if got := w.String(); got != `l: symbolic link to "../x" points outside the folder` {
		t.Errorf("Warning.String = %q", got)
	}
}
