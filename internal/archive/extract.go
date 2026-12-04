package archive

import (
	"archive/tar"
	"archive/zip"
	"compress/bzip2"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// SafeRel validates an entry name and returns it as a clean relative path
// ("/"-separated). "" without error = root entry (skip it).
// Rejects: NUL, absolute paths, UNC, drive letters ("C:"), any ".." component
// (including one produced by "\", which is treated as a separator).
func SafeRel(name string) (string, error) {
	if strings.ContainsRune(name, 0) {
		return "", ErrNulName
	}
	n := strings.ReplaceAll(name, `\`, "/")
	if strings.HasPrefix(n, "/") {
		return "", ErrAbsolute
	}
	if len(n) >= 2 && n[1] == ':' && ((n[0] >= 'a' && n[0] <= 'z') || (n[0] >= 'A' && n[0] <= 'Z')) {
		return "", ErrDriveLetter
	}
	var parts []string
	for _, p := range strings.Split(n, "/") {
		switch p {
		case "", ".":
			continue
		case "..":
			return "", ErrDotDot
		}
		parts = append(parts, p)
	}
	rel := strings.Join(parts, "/")
	if rel != "" && !filepath.IsLocal(filepath.FromSlash(rel)) {
		return "", ErrOutside
	}
	return rel, nil
}

// sanitizePerm: rwx only (no setuid/setgid/sticky).
func sanitizePerm(m fs.FileMode) fs.FileMode { return m.Perm() }

// dirPerm: permissions of an extracted folder; the owner always keeps rwx to
// write the content and later manage what was extracted.
func dirPerm(m fs.FileMode) fs.FileMode { return sanitizePerm(m) | 0o700 }

type kind int

const (
	kFile kind = iota
	kDir
	kSymlink
	kHardlink
	kOther
)

// entry is the common view of a ZIP/TAR entry.
type entry struct {
	name     string
	kind     kind
	mode     fs.FileMode
	mtime    time.Time
	link     string // symlink / hard link target
	size     int64  // declared size
	csize    int64  // declared compressed size (ZIP; 0 = unknown)
	open     func() (io.ReadCloser, error)
	otherWhy WarnCode
	typeflag string // unsupported TAR type flag (WarnUnsupportedType)
}

type dirMeta struct {
	rel   string
	mode  fs.FileMode
	mtime time.Time
}

type extractor struct {
	ctx      context.Context
	root     *os.Root
	dir      string // extraction folder (absolute)
	lim      Limits
	res      *Result
	prog     Progress
	archSize int64
	isZip    bool

	topMap  map[string]string // top-level name in the archive → created name
	created []string          // created top-level names (for undo)
	files   map[string]string // original rel → actual rel (written files, for hard links)
	dirs    []dirMeta
	entries int
	written int64
	done    int64 // progress
	total   int64
	last    time.Time
}

// testHookNewFolder, when set by tests, runs right after the new folder is
// created and before it is opened (the window a concurrent swap would use).
var testHookNewFolder func(path string)

// Extract extracts archivePath. With newFolder, it creates in destDir a new
// folder named after the archive without its extension (unique name) and
// extracts into it; otherwise it extracts directly into destDir, renaming
// top-level items that already exist ("x (2)"). Nothing existing is
// overwritten or traversed.
// On ErrLimit everything created is removed; on cancellation, what was
// already extracted stays (as on Windows).
func Extract(ctx context.Context, archivePath, destDir string, newFolder bool, lim Limits, prog Progress) (Result, error) {
	var res Result
	format := Detect(archivePath)
	if format == None {
		return res, ErrUnsupported
	}
	af, err := openNonBlock(archivePath)
	if err != nil {
		return res, err
	}
	defer af.Close()
	afi, err := af.Stat()
	if err != nil {
		return res, err
	}
	if !afi.Mode().IsRegular() {
		return res, ErrNotRegular
	}

	dir := filepath.Clean(destDir)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return res, err
	}
	// parent/folder stay valid even if the new folder is swapped for a link
	// after Mkdir: the extraction goes through descriptors, never paths
	parent, folder := root, ""
	if newFolder {
		stem := StemName(filepath.Base(archivePath))
		name, err := createUnique(stem, true, func(c string) error {
			return parent.Mkdir(c, 0o755)
		})
		if err != nil {
			parent.Close()
			return res, err
		}
		if testHookNewFolder != nil {
			testHookNewFolder(filepath.Join(dir, name))
		}
		if root, err = parent.OpenRoot(name); err != nil {
			parent.Close()
			return res, err
		}
		folder, dir = name, filepath.Join(dir, name)
	}
	defer root.Close()
	if newFolder {
		defer parent.Close()
	}

	x := &extractor{ctx: ctx, root: root, dir: dir, lim: lim, res: &res, prog: prog,
		archSize: max(afi.Size(), 1), topMap: map[string]string{}, files: map[string]string{}}

	switch format {
	case Zip:
		err = x.zip(af, afi.Size())
	default:
		err = x.tar(af, format, afi.Size())
	}
	if err == nil {
		x.finishDirs()
	}

	if errors.Is(err, ErrLimit) {
		x.undo(newFolder)
		if newFolder {
			_ = parent.RemoveAll(folder)
		}
		res.Created = nil
		return res, err
	}
	if newFolder {
		res.Created = []string{dir}
		if err != nil && os.Remove(dir) == nil { // the new folder stayed empty: leave no litter
			res.Created = nil
		}
	} else {
		for _, c := range x.created {
			res.Created = append(res.Created, filepath.Join(dir, c))
		}
	}
	if x.prog != nil {
		x.prog(x.total, x.total, "")
	}
	return res, err
}

// undo removes what was created (only our top-level items; RemoveAll does not
// follow links).
func (x *extractor) undo(newFolder bool) {
	if newFolder {
		return // the caller removes the whole folder
	}
	for _, c := range x.created {
		_ = x.root.RemoveAll(c)
	}
}

func (x *extractor) report(cur string) {
	if x.prog != nil && time.Since(x.last) > 100*time.Millisecond {
		x.last = time.Now()
		x.prog(x.done, x.total, cur)
	}
}

// ---------- ZIP ----------

func (x *extractor) zip(af *os.File, size int64) error {
	zr, err := zip.NewReader(af, size)
	if err != nil {
		return &FormatError{Format: "ZIP", Err: err}
	}
	if len(zr.File) > x.lim.MaxEntries {
		return &LimitError{Kind: LimitEntries, Max: int64(x.lim.MaxEntries)}
	}
	var declared uint64
	for _, f := range zr.File {
		declared += f.UncompressedSize64
		if declared > uint64(x.lim.MaxTotal) {
			return &LimitError{Kind: LimitSize, Max: x.lim.MaxTotal}
		}
	}
	x.total, x.isZip = int64(declared), true
	for _, f := range zr.File {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		m := f.Mode()
		e := entry{name: f.Name, mode: m, mtime: f.Modified, size: int64(f.UncompressedSize64),
			csize: int64(f.CompressedSize64), open: f.Open}
		switch {
		case m&fs.ModeSymlink != 0:
			e.kind = kSymlink
			rc, err := f.Open()
			if err != nil {
				x.res.warnErr(f.Name, err)
				continue
			}
			b, err := io.ReadAll(io.LimitReader(rc, 4097))
			rc.Close()
			if err != nil || len(b) > 4096 {
				x.res.warn(f.Name, WarnBadSymlink, "")
				continue
			}
			e.link = string(b)
		case m.IsDir() || strings.HasSuffix(f.Name, "/"):
			e.kind = kDir
		case m.IsRegular():
			e.kind = kFile
		default:
			e.kind, e.otherWhy = kOther, WarnSpecial
		}
		if err := x.entry(e); err != nil {
			return err
		}
	}
	return nil
}

// ---------- TAR ----------

type countReader struct {
	r io.Reader
	n *int64
}

func (c countReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	*c.n += int64(n)
	return n, err
}

func (x *extractor) tar(af *os.File, format Format, size int64) error {
	var consumed int64
	var r io.Reader = countReader{af, &consumed}
	switch format {
	case TarGz:
		gz, err := gzip.NewReader(r)
		if err != nil {
			return &FormatError{Format: "gzip", Err: err}
		}
		defer gz.Close()
		r = gz
	case TarBz2:
		r = bzip2.NewReader(r)
	}
	x.total = size
	// The whole uncompressed stream goes through the guard: skipped entries
	// are decompressed by tar.Reader too (to skip them), so the limits and
	// cancellation must apply here, not only to the bytes written.
	tr := tar.NewReader(&streamGuard{r: r, x: x})
	for {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			if errors.Is(err, ErrLimit) || x.ctx.Err() != nil {
				return err
			}
			return &FormatError{Format: "TAR", Err: err}
		}
		e := entry{name: h.Name, mode: fs.FileMode(h.Mode).Perm(), mtime: h.ModTime, size: h.Size, link: h.Linkname,
			open: func() (io.ReadCloser, error) { return io.NopCloser(tr), nil }}
		switch h.Typeflag {
		case tar.TypeReg:
			e.kind = kFile
		case tar.TypeDir:
			e.kind = kDir
		case tar.TypeSymlink:
			e.kind = kSymlink
		case tar.TypeLink:
			e.kind = kHardlink
		case tar.TypeChar, tar.TypeBlock, tar.TypeFifo:
			e.kind, e.otherWhy = kOther, WarnSpecial
		default:
			e.kind, e.otherWhy, e.typeflag = kOther, WarnUnsupportedType, fmt.Sprintf("%q", h.Typeflag)
		}
		// progress measured on the compressed file (the uncompressed total is unknown)
		x.done = consumed
		if err := x.entry(e); err != nil {
			return err
		}
		x.done = consumed
	}
}

// streamGuard counts the uncompressed TAR bytes (including skipped entries,
// which tar.Reader discards) and aborts on a bomb or cancellation.
type streamGuard struct {
	r io.Reader
	x *extractor
	n int64
}

// tarOverhead: per-entry allowance for TAR headers and padding.
const tarOverhead = 4 << 10

func (g *streamGuard) Read(p []byte) (int, error) {
	if err := g.x.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := g.r.Read(p)
	g.n += int64(n)
	lim := g.x.lim
	if g.n > lim.MaxTotal+int64(lim.MaxEntries)*tarOverhead {
		return n, &LimitError{Kind: LimitSize, Max: lim.MaxTotal}
	}
	if g.n > lim.RatioMinBytes && g.n/g.x.archSize > lim.MaxRatio {
		return n, &LimitError{Kind: LimitRatio, Max: lim.MaxRatio}
	}
	return n, err
}

// ---------- common ----------

func (x *extractor) entry(e entry) error {
	x.entries++
	if x.entries > x.lim.MaxEntries {
		return &LimitError{Kind: LimitEntries, Max: int64(x.lim.MaxEntries)}
	}
	if e.csize > 0 && e.size > x.lim.RatioMinBytes && e.size/e.csize > x.lim.MaxRatio {
		return &LimitError{Kind: LimitEntryRatio, Max: e.size / e.csize, Name: e.name}
	}
	rel, err := SafeRel(e.name)
	if err != nil {
		x.res.warnErr(e.name, err)
		return nil
	}
	if rel == "" {
		return nil
	}
	x.report(rel)
	if e.kind == kOther {
		x.res.warn(rel, e.otherWhy, e.typeflag)
		return nil
	}
	parts := strings.Split(rel, "/")

	// parent folders: never traverses links or non-folder items
	real := make([]string, 0, len(parts))
	for i := 0; i < len(parts)-1; i++ {
		var name string
		if i == 0 {
			name, err = x.topDir(parts[0], 0o755)
		} else {
			name, err = x.subDir(path.Join(append(real, parts[i])...), 0o755)
		}
		if err != nil {
			x.res.warnErr(rel, err)
			return nil
		}
		real = append(real, name)
	}
	last := parts[len(parts)-1]
	top := len(parts) == 1

	switch e.kind {
	case kDir:
		var err error
		var name string
		if top {
			name, err = x.topDir(last, dirPerm(e.mode))
		} else {
			name, err = x.subDir(path.Join(append(real, last)...), dirPerm(e.mode))
		}
		if err != nil {
			x.res.warnErr(rel, err)
			return nil
		}
		x.dirs = append(x.dirs, dirMeta{rel: path.Join(append(real, name)...), mode: e.mode, mtime: e.mtime})
		return nil

	case kSymlink:
		return x.symlink(rel, real, last, top, e)

	case kHardlink:
		lrel, err := SafeRel(e.link)
		src, ok := x.files[lrel]
		if err != nil || lrel == "" || !ok {
			x.res.warn(rel, WarnHardlinkOutside, e.link)
			return nil
		}
		e.open = func() (io.ReadCloser, error) { return x.root.Open(filepath.FromSlash(src)) }
		fallthrough

	default: // regular file
		f, name, err := x.create(real, last, top, func(p string) (*os.File, error) {
			return x.root.OpenFile(filepath.FromSlash(p), os.O_WRONLY|os.O_CREATE|os.O_EXCL, sanitizePerm(e.mode))
		})
		if err != nil {
			if errors.Is(err, os.ErrExist) {
				x.res.warn(rel, WarnExists, "")
			} else {
				x.res.warnErr(rel, unwrapPath(err))
			}
			return nil
		}
		dst := path.Join(append(real, name)...)
		werr := x.copy(f, e, rel)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			if errors.Is(werr, ErrLimit) || x.ctx.Err() != nil {
				_ = x.root.Remove(filepath.FromSlash(dst))
				return werr
			}
			x.res.warnErr(rel, unwrapPath(werr))
			return nil
		}
		// modification time (permissions were set by OpenFile, with the umask)
		if !e.mtime.IsZero() {
			_ = lchtimesAt(x.root, x.dir, dst, e.mtime)
		}
		x.files[rel] = dst
		x.res.Files++
		return nil
	}
}

// copy writes the content, counting bytes against the limits.
func (x *extractor) copy(w io.Writer, e entry, rel string) error {
	rc, err := e.open()
	if err != nil {
		return err
	}
	defer rc.Close()
	buf := make([]byte, 64<<10)
	for {
		if err := x.ctx.Err(); err != nil {
			return err
		}
		n, rerr := rc.Read(buf)
		if n > 0 {
			x.written += int64(n)
			if x.written > x.lim.MaxTotal {
				return &LimitError{Kind: LimitSize, Max: x.lim.MaxTotal}
			}
			if x.written > x.lim.RatioMinBytes && x.written/x.archSize > x.lim.MaxRatio {
				return &LimitError{Kind: LimitRatio, Max: x.lim.MaxRatio}
			}
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			if x.isZip {
				x.done += int64(n)
			}
			x.report(rel)
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

// create creates the final item with mk (atomic: fails with ErrExist if it
// exists). At the top level, an existing name we did not create becomes
// "name (2)"; a repeated name of ours (duplicate entry) fails with ErrExist.
func (x *extractor) create(real []string, last string, top bool, mk func(p string) (*os.File, error)) (*os.File, string, error) {
	if !top {
		f, err := mk(path.Join(append(real, last)...))
		return f, last, err
	}
	if _, ok := x.topMap[last]; ok {
		return nil, "", os.ErrExist
	}
	var f *os.File
	name, err := createUnique(last, false, func(c string) error {
		var e error
		f, e = mk(c)
		return e
	})
	if err != nil {
		return nil, "", err
	}
	x.topMap[last] = name
	x.created = append(x.created, name)
	return f, name, nil
}

// topDir returns (creating it if needed) the top-level folder.
func (x *extractor) topDir(orig string, perm fs.FileMode) (string, error) {
	if name, ok := x.topMap[orig]; ok {
		fi, err := x.root.Lstat(name)
		if err != nil {
			return "", err
		}
		if !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
			return "", &NotDirError{Name: orig}
		}
		return name, nil
	}
	name, err := createUnique(orig, true, func(c string) error { return x.root.Mkdir(c, perm) })
	if err != nil {
		return "", err
	}
	x.topMap[orig] = name
	x.created = append(x.created, name)
	return name, nil
}

// subDir ensures folder p (relative, below one of our folders); if it already
// exists it must be a real folder (not a link).
func (x *extractor) subDir(p string, perm fs.FileMode) (string, error) {
	fp := filepath.FromSlash(p)
	err := x.root.Mkdir(fp, perm)
	if err == nil || errors.Is(err, os.ErrExist) {
		fi, lerr := x.root.Lstat(fp)
		if lerr != nil {
			return "", lerr
		}
		if fi.Mode()&fs.ModeSymlink != 0 || !fi.IsDir() {
			return "", &NotDirError{Name: path.Base(p)}
		}
		return path.Base(p), nil
	}
	return "", unwrapPath(err)
}

func (x *extractor) symlink(rel string, real []string, last string, top bool, e entry) error {
	t := e.link
	if t == "" || strings.ContainsRune(t, 0) || strings.Contains(t, `\`) || path.IsAbs(t) ||
		(len(t) >= 2 && t[1] == ':') {
		x.res.warn(rel, WarnSymlinkOutside, t)
		return nil
	}
	// resolved from the link's folder, it must stay inside the extraction
	resolved := path.Clean(path.Join(path.Dir(rel), t))
	if resolved != "." && !filepath.IsLocal(filepath.FromSlash(resolved)) || !linkTargetOK(t) {
		x.res.warn(rel, WarnSymlinkOutside, t)
		return nil
	}
	mk := func(p string) (*os.File, error) {
		return nil, symlinkAt(x.root, x.dir, p, t) // fails if it exists; never outside root
	}
	if _, _, err := x.create(real, last, top, mk); err != nil {
		if errors.Is(err, os.ErrExist) {
			x.res.warn(rel, WarnExists, "")
		} else {
			x.res.warnErr(rel, unwrapPath(err))
		}
	}
	return nil
}

// linkTargetOK: ".." may only appear at the start of the target ("../../a/b").
// The check above is lexical; a ".." after a component that is itself a link
// (e.g. "a -> .", "b -> a/../../x") would be resolved by the kernel from the
// link's target and escape the folder. With ".." only at the start, every
// prefix walked is a real folder created by the extraction.
func linkTargetOK(t string) bool {
	seenName := false
	for _, c := range strings.Split(t, "/") {
		switch c {
		case "", ".":
		case "..":
			if seenName {
				return false
			}
		default:
			seenName = true
		}
	}
	return true
}

// finishDirs applies the folder times (deepest first; writing inside a folder
// changes its time).
func (x *extractor) finishDirs() {
	for i := len(x.dirs) - 1; i >= 0; i-- {
		d := x.dirs[i]
		fp := filepath.FromSlash(d.rel)
		fi, err := x.root.Lstat(fp)
		if err != nil || !fi.IsDir() || fi.Mode()&fs.ModeSymlink != 0 {
			continue
		}
		if !d.mtime.IsZero() {
			_ = lchtimesAt(x.root, x.dir, d.rel, d.mtime)
		}
	}
}

func human(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%d GiB", n>>30)
	case n >= 1<<20:
		return fmt.Sprintf("%d MiB", n>>20)
	case n >= 1<<10:
		return fmt.Sprintf("%d KiB", n>>10)
	}
	return fmt.Sprintf("%d bytes", n)
}
