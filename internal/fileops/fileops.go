// Package fileops copies and moves files/folders without ever overwriting
// anything by accident: by default, name conflicts become "name - Copy.ext",
// "name - Copy (2).ext"... (translated); replacing only happens with an
// explicit policy.
package fileops

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/robertocjunior/navi/internal/i18n"
)

// renameNoReplace is RenameNoReplace; tests replace it to simulate a move
// between partitions (EXDEV).
var renameNoReplace = RenameNoReplace

// Mode is the operation: copy or move (cut + paste).
type Mode int

const (
	Copy Mode = iota
	Move
)

// Progress is called periodically during the operation.
type Progress func(doneBytes, totalBytes int64, current string)

// Result summarizes the operation.
type Result struct {
	Created []string // paths created (or merged) in the destination, top level
	Changes []Change // what was actually created/moved (for undo)
	Errors  []error
	Skipped int // skipped items (e.g. move to the same folder, skipped conflict)
}

// ErrIntoItself reports an attempt to copy/move a folder into itself.
var ErrIntoItself = errors.New("a folder can't be placed inside itself")

// UniqueName returns a free path in dir for name, Windows style ("name - Copy",
// "name - Copy (2)", in the current language). If name does not exist in dir
// yet, it returns dir/name.
func UniqueName(dir, name string) string {
	p := filepath.Join(dir, name)
	if !exists(p) {
		return p
	}
	base, ext := splitExt(name)
	for i := 1; ; i++ {
		suffix := i18n.T("ops.copy_suffix")
		if i > 1 {
			suffix = i18n.T("ops.copy_suffix_n", "n", i)
		}
		p = filepath.Join(dir, base+suffix+ext)
		if !exists(p) {
			return p
		}
	}
}

// splitExt splits off the extension; hidden files such as ".bashrc" have none.
func splitExt(name string) (string, string) {
	ext := filepath.Ext(name)
	if ext == name || ext == "" {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

func exists(p string) bool {
	_, err := os.Lstat(p)
	return err == nil
}

// isWithin reports whether p equals dir or is inside it.
func isWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// Policy says what to do when the destination already has an item with the same name.
type Policy int

const (
	// KeepBoth renames the pasted item ("name - Copy"). It is the default.
	KeepBoth Policy = iota
	// Replace replaces files (the old one goes to Options.Discard) and merges
	// folders with folders, applying the same choice to their contents.
	Replace
	// Skip skips the conflicting files and merges folders with folders.
	Skip
)

// Options tunes Run. The zero value means "keep both".
type Options struct {
	Policy Policy
	// Discard moves an existing item that will be replaced out of the way (e.g.
	// to the Trash). Without Discard, Replace behaves like KeepBoth.
	Discard func(existing string) error
}

// Change is an item actually created in the destination. Src is the source
// when the item was moved ("" for a copy). In merges, the items are the inner
// ones.
type Change struct {
	Src, Dst string
}

// Run copies/moves each path of srcs into destDir, keeping both on conflict.
func Run(ctx context.Context, mode Mode, srcs []string, destDir string, prog Progress) Result {
	return RunOpts(ctx, mode, srcs, destDir, prog, Options{})
}

// RunOpts is Run with a conflict policy. Pasting into the source folder itself
// always keeps both ("name - Copy"), as in Windows. Nothing is overwritten
// without going through opts.Discard; a file and a folder with the same name
// always keep both.
func RunOpts(ctx context.Context, mode Mode, srcs []string, destDir string, prog Progress, opts Options) Result {
	var res Result
	destDir = filepath.Clean(destDir)
	total := int64(0)
	for _, s := range srcs {
		total += treeSize(s)
	}
	c := &copier{ctx: ctx, total: total, prog: prog, mode: mode, opts: opts, res: &res}
	if opts.Policy == Replace && opts.Discard == nil {
		c.opts.Policy = KeepBoth
	}
	placed := map[string]bool{} // names created by this operation (not "conflicts")

	for _, src := range srcs {
		if ctx.Err() != nil {
			res.Errors = append(res.Errors, ctx.Err())
			break
		}
		src = filepath.Clean(src)
		name := filepath.Base(src)
		if mode == Move && filepath.Dir(src) == destDir {
			res.Skipped++ // already here
			continue
		}
		sfi, err := os.Lstat(src)
		if err != nil {
			res.Errors = append(res.Errors, fmt.Errorf("%s: %w", name, unwrapPath(err)))
			continue
		}
		if sfi.IsDir() && isWithin(destDir, src) {
			res.Errors = append(res.Errors, fmt.Errorf("%s: %w", name, ErrIntoItself))
			continue
		}
		target := filepath.Join(destDir, name)
		if c.opts.Policy != KeepBoth && target != src && !placed[target] {
			if dfi, err := os.Lstat(target); err == nil {
				switch {
				case sfi.IsDir() && dfi.IsDir():
					if err := c.merge(src, target); err != nil {
						res.Errors = append(res.Errors, fmt.Errorf("%s: %w", name, err))
					}
					res.Created = append(res.Created, target)
					placed[target] = true
					continue
				case !sfi.IsDir() && !dfi.IsDir():
					if c.opts.Policy == Skip {
						res.Skipped++
						continue
					}
					if err := c.opts.Discard(target); err != nil {
						res.Errors = append(res.Errors, fmt.Errorf("%s: the existing item could not be replaced: %w", name, unwrapPath(err)))
						continue
					}
					if c.place(src, target, name) {
						res.Created = append(res.Created, target)
						placed[target] = true
					}
					continue
				}
				// file vs folder: never replace, keep both
			}
		}
		dst := UniqueName(destDir, name)
		if c.place(src, dst, name) {
			res.Created = append(res.Created, dst)
			placed[dst] = true
		}
	}
	return res
}

// place copies/moves src to dst (which must be free). Returns true if the item
// was created in the destination.
func (c *copier) place(src, dst, label string) bool {
	res := c.res
	if c.mode == Move {
		err := renameNoReplace(src, dst)
		if err == nil {
			c.done += treeSize(dst)
			c.report(label)
			res.Changes = append(res.Changes, Change{Src: src, Dst: dst})
			return true
		}
		if !errors.Is(err, syscall.EXDEV) {
			res.Errors = append(res.Errors, fmt.Errorf("%s: %w", label, unwrapPath(err)))
			return false
		}
		// different partitions: copy and only then delete the source
		if err := c.copyAny(src, dst); err != nil {
			res.Errors = append(res.Errors, fmt.Errorf("%s: %w", label, err))
			return false
		}
		res.Changes = append(res.Changes, Change{Src: src, Dst: dst})
		if err := os.RemoveAll(src); err != nil {
			res.Errors = append(res.Errors, fmt.Errorf("%s: copied, but the source could not be removed: %w", label, unwrapPath(err)))
		}
		return true
	}
	if err := c.copyAny(src, dst); err != nil {
		res.Errors = append(res.Errors, fmt.Errorf("%s: %w", label, err))
		return false
	}
	res.Changes = append(res.Changes, Change{Dst: dst})
	return true
}

// merge merges folder src into the existing folder dst, item by item, with the
// same policy. When moving, the source folder is removed if it ends up empty.
func (c *copier) merge(src, dst string) error {
	des, err := os.ReadDir(src)
	if err != nil {
		return unwrapPath(err)
	}
	for _, de := range des {
		if err := c.ctx.Err(); err != nil {
			return err
		}
		s, d := filepath.Join(src, de.Name()), filepath.Join(dst, de.Name())
		label := filepath.Base(src) + "/" + de.Name()
		sfi, err := os.Lstat(s)
		if err != nil {
			c.res.Errors = append(c.res.Errors, fmt.Errorf("%s: %w", label, unwrapPath(err)))
			continue
		}
		dfi, err := os.Lstat(d)
		switch {
		case err != nil:
			c.place(s, d, label)
		case sfi.IsDir() && dfi.IsDir():
			if err := c.merge(s, d); err != nil {
				c.res.Errors = append(c.res.Errors, fmt.Errorf("%s: %w", label, err))
			}
		case !sfi.IsDir() && !dfi.IsDir():
			if c.opts.Policy == Skip {
				c.res.Skipped++
				continue
			}
			if err := c.opts.Discard(d); err != nil {
				c.res.Errors = append(c.res.Errors, fmt.Errorf("%s: the existing item could not be replaced: %w", label, unwrapPath(err)))
				continue
			}
			c.place(s, d, label)
		default: // file vs folder: keep both
			c.place(s, UniqueName(dst, de.Name()), label)
		}
	}
	if c.mode == Move {
		_ = os.Remove(src) // only removed if it ended up empty
	}
	return nil
}

// CopyTree copies src to dst (which must not exist), without following symlinks.
func CopyTree(ctx context.Context, src, dst string) error {
	c := &copier{ctx: ctx}
	return c.copyAny(src, dst)
}

// MoveTo moves src to exactly dst, without overwriting: a rename when possible,
// otherwise copy + removal of the source. Creates dst's parent folder if missing.
func MoveTo(ctx context.Context, src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return unwrapPath(err)
	}
	err := renameNoReplace(src, dst)
	if err == nil || !errors.Is(err, syscall.EXDEV) {
		return unwrapPath(err)
	}
	if err := CopyTree(ctx, src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	if err := os.RemoveAll(src); err != nil {
		return fmt.Errorf("copied, but the source could not be removed: %w", unwrapPath(err))
	}
	return nil
}

func unwrapPath(err error) error {
	var pe *os.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return le.Err
	}
	return err
}

// treeSize sums the size of regular files (does not follow symlinks).
func treeSize(p string) int64 {
	var n int64
	_ = filepath.WalkDir(p, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, e := d.Info(); e == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

type copier struct {
	ctx         context.Context
	done, total int64
	prog        Progress

	mode Mode
	opts Options
	res  *Result
}

func (c *copier) report(cur string) {
	if c.prog != nil {
		c.prog(c.done, c.total, cur)
	}
}

// copyAny copies src to dst (which must not exist). Symlinks are copied as
// symlinks (never followed); FIFOs/devices/sockets are refused. Everything in
// the destination is created through an os.Root opened on dst's parent, so a
// folder swapped for a symlink mid-copy cannot redirect writes elsewhere.
func (c *copier) copyAny(src, dst string) error {
	root, err := os.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return unwrapPath(err)
	}
	defer root.Close()
	return c.copyAt(root, filepath.Base(dst), src)
}

// copyAt copies src to name inside root (name must not exist).
func (c *copier) copyAt(root *os.Root, name, src string) error {
	if err := c.ctx.Err(); err != nil {
		return err
	}
	fi, err := os.Lstat(src)
	if err != nil {
		return unwrapPath(err)
	}
	switch {
	case fi.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(src)
		if err != nil {
			return unwrapPath(err)
		}
		return unwrapPath(root.Symlink(target, name))
	case fi.IsDir():
		return c.copyDirAt(root, name, src, fi)
	case fi.Mode().IsRegular():
		return c.copyFileAt(root, name, src, fi)
	default:
		return fmt.Errorf("unsupported special file type (%s)", fi.Mode().Type())
	}
}

func (c *copier) copyDirAt(root *os.Root, name, src string, fi os.FileInfo) error {
	if err := root.Mkdir(name, fi.Mode().Perm()|0o700); err != nil {
		return unwrapPath(err)
	}
	// descend through a descriptor: if name is swapped for a link to outside
	// the destination, OpenRoot refuses it; later swaps do not affect sub
	sub, err := root.OpenRoot(name)
	if err != nil {
		return unwrapPath(err)
	}
	defer sub.Close()
	des, err := os.ReadDir(src)
	if err != nil {
		return unwrapPath(err)
	}
	var errs []error
	for _, de := range des {
		if err := c.copyAt(sub, de.Name(), filepath.Join(src, de.Name())); err != nil {
			if c.ctx.Err() != nil {
				return c.ctx.Err()
			}
			errs = append(errs, fmt.Errorf("%s: %w", de.Name(), err))
		}
	}
	// permissions through the descriptor of the folder that was filled
	if d, err := sub.Open("."); err == nil {
		_ = d.Chmod(fi.Mode().Perm())
		_ = d.Close()
	}
	_ = sub.Chtimes(".", fi.ModTime(), fi.ModTime())
	return errors.Join(errs...)
}

// copyFile copies the regular file src to dst (which must not exist).
func (c *copier) copyFile(src, dst string, fi os.FileInfo) error {
	root, err := os.OpenRoot(filepath.Dir(dst))
	if err != nil {
		return unwrapPath(err)
	}
	defer root.Close()
	return c.copyFileAt(root, filepath.Base(dst), src, fi)
}

func (c *copier) copyFileAt(root *os.Root, name, src string, fi os.FileInfo) error {
	// without following links: an item swapped for a link after Lstat (e.g. to
	// ~/.ssh/id_rsa) does not get the target's content copied
	in, err := openNoFollow(src)
	if err != nil {
		return unwrapPath(err)
	}
	defer in.Close()
	if ifi, err := in.Stat(); err != nil || !ifi.Mode().IsRegular() || !os.SameFile(ifi, fi) {
		return errors.New("the item changed during the operation")
	}
	// O_EXCL: fail instead of overwriting if something appears at the destination
	out, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, fi.Mode().Perm()|0o200)
	if err != nil {
		return unwrapPath(err)
	}
	discard := func() {
		out.Close()
		_ = root.Remove(name)
	}
	buf := make([]byte, 1<<20)
	label := filepath.Base(src)
	for {
		if err := c.ctx.Err(); err != nil {
			discard()
			return err
		}
		n, rerr := in.Read(buf)
		if n > 0 {
			if _, werr := out.Write(buf[:n]); werr != nil {
				discard()
				return unwrapPath(werr)
			}
			c.done += int64(n)
			c.report(label)
		}
		if rerr == io.EOF {
			break
		}
		if rerr != nil {
			discard()
			return unwrapPath(rerr)
		}
	}
	_ = out.Chmod(fi.Mode().Perm()) // through the descriptor: never affects the target of a swapped link
	if err := out.Close(); err != nil {
		_ = root.Remove(name)
		return unwrapPath(err)
	}
	_ = root.Chtimes(name, fi.ModTime(), fi.ModTime())
	return nil
}

// renameChecked: checks that the destination is free and renames (not atomic).
func renameChecked(oldpath, newpath string) error {
	if _, err := os.Lstat(newpath); err == nil {
		return &os.LinkError{Op: "rename", Old: oldpath, New: newpath, Err: os.ErrExist}
	}
	return os.Rename(oldpath, newpath)
}
