package archive

import (
	"archive/zip"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

// Compress creates in dir a ZIP named zipName (or "name (2).zip"… if it
// already exists; it never overwrites) holding the items srcs. Folders are
// added recursively with "/"-separated relative paths; modification time and
// permissions are preserved; symbolic links are stored as links (not
// followed); FIFOs, sockets and devices are skipped with a warning.
// On error or cancellation the partial ZIP is removed. Result.Created[0] is
// the ZIP.
func Compress(ctx context.Context, dir, zipName string, srcs []string, prog Progress) (Result, error) {
	var res Result
	var f *os.File
	name, err := createUnique(zipName, false, func(c string) error {
		var e error
		f, e = os.OpenFile(filepath.Join(dir, c), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		return e
	})
	if err != nil {
		return res, err
	}
	dest := filepath.Join(dir, name)
	err = compressTo(ctx, f, dest, srcs, prog, &res)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(dest)
		return res, err
	}
	res.Created = []string{dest}
	return res, nil
}

func compressTo(ctx context.Context, f *os.File, dest string, srcs []string, prog Progress, res *Result) error {
	destFi, _ := f.Stat()
	// total for the progress (size of the regular files)
	var total int64
	for _, s := range srcs {
		_ = filepath.WalkDir(s, func(_ string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return filepath.SkipAll
			}
			if err == nil && d.Type().IsRegular() {
				if fi, e := d.Info(); e == nil {
					total += fi.Size()
				}
			}
			return nil
		})
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	zw := zip.NewWriter(f)
	var done int64
	last := time.Time{}
	report := func(cur string, force bool) {
		if prog != nil && (force || time.Since(last) > 100*time.Millisecond) {
			last = time.Now()
			prog(done, total, cur)
		}
	}
	used := map[string]bool{}
	for _, src := range srcs {
		src = filepath.Clean(src)
		top := filepath.Base(src)
		if used[top] {
			res.warn(top, WarnDuplicate, "")
			continue
		}
		used[top] = true
		parent := filepath.Dir(src)
		err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			if cerr := ctx.Err(); cerr != nil {
				return cerr
			}
			rel, rerr := filepath.Rel(parent, p)
			if rerr != nil {
				return rerr
			}
			rel = filepath.ToSlash(rel)
			if err != nil {
				res.warnErr(rel, unwrapPath(err))
				if d != nil && d.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			fi, ierr := d.Info()
			if ierr != nil {
				res.warnErr(rel, unwrapPath(ierr))
				return nil
			}
			if destFi != nil && os.SameFile(fi, destFi) {
				return nil // the ZIP being created
			}
			report(rel, false)
			return addEntry(zw, p, rel, fi, &done, report, res)
		})
		if err != nil {
			_ = zw.Close()
			return err
		}
	}
	if err := zw.Close(); err != nil {
		return err
	}
	report("", true)
	return nil
}

func addEntry(zw *zip.Writer, p, rel string, fi os.FileInfo, done *int64, report func(string, bool), res *Result) error {
	mode := fi.Mode()
	switch {
	case mode.IsDir(), mode.IsRegular(), mode&os.ModeSymlink != 0:
	default:
		res.warn(rel, WarnSpecial, "")
		return nil
	}
	h, err := zip.FileInfoHeader(fi)
	if err != nil {
		return err
	}
	h.Name = rel
	h.NonUTF8 = !utf8.ValidString(rel)
	switch {
	case mode.IsDir():
		h.Name += "/"
		h.Method = zip.Store
		_, err = zw.CreateHeader(h)
		return err
	case mode&os.ModeSymlink != 0:
		target, err := os.Readlink(p)
		if err != nil {
			res.warnErr(rel, unwrapPath(err))
			return nil
		}
		h.Method = zip.Store
		w, err := zw.CreateHeader(h)
		if err != nil {
			return err
		}
		_, err = io.WriteString(w, target)
		return err
	}
	// without following links: an item swapped (e.g. for a link to ~/.ssh)
	// after it was listed does not go into the ZIP
	src, err := openNoFollow(p)
	if err != nil {
		res.warnErr(rel, unwrapPath(err))
		return nil
	}
	defer src.Close()
	if sfi, err := src.Stat(); err != nil || !sfi.Mode().IsRegular() || !os.SameFile(sfi, fi) {
		res.warn(rel, WarnChanged, "")
		return nil
	}
	h.Method = zip.Deflate
	w, err := zw.CreateHeader(h)
	if err != nil {
		return err
	}
	buf := make([]byte, 64<<10)
	for {
		n, rerr := src.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			*done += int64(n)
			report(rel, false)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			return errors.New(rel + ": " + unwrapPath(rerr).Error())
		}
	}
	res.Files++
	return nil
}

// unwrapPath strips the absolute path from *PathError messages.
func unwrapPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

// ZipNameFor suggests the ZIP name: one item → "<item>.zip" (files lose their
// extension, as on Windows: "report.pdf" → "report.zip"); several →
// "<current folder>.zip".
func ZipNameFor(dir string, srcs []string) string {
	if len(srcs) == 1 {
		name := filepath.Base(srcs[0])
		if fi, err := os.Lstat(srcs[0]); err == nil && !fi.IsDir() {
			if b, _ := splitExt(name); b != "" {
				name = b
			}
		}
		return name + ".zip"
	}
	b := filepath.Base(filepath.Clean(dir))
	if b == "" || b == "." || b == string(filepath.Separator) || strings.ContainsAny(b, `/\`) {
		b = "Archive"
	}
	return b + ".zip"
}
