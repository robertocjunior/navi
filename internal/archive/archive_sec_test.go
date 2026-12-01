//go:build unix

package archive

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// SEC: a link whose target goes through another link before a ".." is
// resolved by the kernel from the first link's target and would escape the
// folder, although it looks local lexically ("a/../outside" → "outside").
func TestSecChainedLinkDoesNotEscape(t *testing.T) {
	arc, dest, outside := sandbox(t)
	a := filepath.Join(arc, "x.tar")
	writeTar(t, a, false, []tent{
		{name: "a", typ: tar.TypeSymlink, link: "."},
		{name: "b", typ: tar.TypeSymlink, link: "a/../outside"},
		{name: "sub/c", typ: tar.TypeSymlink, link: "../a/../../outside"},
		{name: "sub/ok", typ: tar.TypeSymlink, link: "../a"},
	})
	res, err := extract(t, a, dest, false, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"b", "sub/c"} {
		if _, err := os.Lstat(filepath.Join(dest, n)); err == nil {
			t.Errorf("%s: link escaping through another link was created", n)
		}
	}
	if _, err := os.Lstat(filepath.Join(dest, "sub/ok")); err != nil {
		t.Errorf("legitimate link ../a was not created: %v", err)
	}
	if len(res.Warnings) < 2 {
		t.Errorf("warnings: %v", res.Warnings)
	}
	mustEmpty(t, outside)
	for _, c := range []struct {
		t  string
		ok bool
	}{{"x", true}, {"../x", true}, {"../../a/b", true}, {"./../x", true}, {"a/../x", false}, {"a/./../x", false}, {"../a/../x", false}} {
		if linkTargetOK(c.t) != c.ok {
			t.Errorf("linkTargetOK(%q) = %v", c.t, !c.ok)
		}
	}
}

// SEC: skipped entries (name with "..") are decompressed by tar.Reader too, to
// be skipped; the limits must apply to them.
func TestSecBombInSkippedEntry(t *testing.T) {
	arc, dest, _ := sandbox(t)
	tgz := filepath.Join(arc, "b.tgz")
	writeTar(t, tgz, true, []tent{{name: "../skipped.bin", body: strings.Repeat("\x00", 4<<20)}, {name: "ok.txt", body: "x"}})
	_, err := extract(t, tgz, dest, false, Limits{MaxTotal: 1 << 40, MaxEntries: 100, MaxRatio: 20, RatioMinBytes: 32 << 10})
	if !errors.Is(err, ErrLimit) {
		t.Errorf("ratio in skipped entry: %v", err)
	}
	mustEmpty(t, dest)
	_, err = extract(t, tgz, dest, true, Limits{MaxTotal: 1 << 20, MaxEntries: 1, MaxRatio: 1 << 40, RatioMinBytes: 1 << 40})
	if !errors.Is(err, ErrLimit) {
		t.Errorf("total in skipped entry: %v", err)
	}
	mustEmpty(t, dest)
}

// SEC: compressing does not follow a link that replaced a file after it was
// listed (the target's content must not go into the ZIP).
func TestSecCompressDoesNotFollowSwappedItem(t *testing.T) {
	d := t.TempDir()
	secret := filepath.Join(d, "secret")
	os.WriteFile(secret, []byte("TOPSECRET"), 0o600)
	normal := filepath.Join(d, "normal")
	os.WriteFile(normal, []byte("ok"), 0o644)
	fi, _ := os.Lstat(normal)
	swapped := filepath.Join(d, "swapped")
	os.Symlink(secret, swapped)

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	var res Result
	var done int64
	// fi (of a regular file) with the path already swapped for a link
	if err := addEntry(zw, swapped, "swapped", fi, &done, func(string, bool) {}, &res); err != nil {
		t.Fatal(err)
	}
	// a regular file other than the listed one
	if err := addEntry(zw, secret, "secret", fi, &done, func(string, bool) {}, &res); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	if bytes.Contains(buf.Bytes(), []byte("TOPSECRET")) || res.Files != 0 || len(res.Warnings) != 2 {
		t.Errorf("followed the swapped item: files=%d warnings=%v", res.Files, res.Warnings)
	}
}
