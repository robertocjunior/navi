// Package trash implements the Trash following the freedesktop.org standard
// (Trash spec 1.0): ~/.local/share/Trash/{files,info} and, for items on another
// volume (e.g. /mnt/c on WSL), the trash at the top of that volume
// ($topdir/.Trash/$uid or $topdir/.Trash-$uid), so that moving is an instant
// rename. Items can be restored. Symlinks are never followed: the link itself
// goes to the trash.
package trash

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/robertocjunior/navi/internal/fileops"
)

// renameNoReplace: injection point (tests simulate another volume with EXDEV).
var renameNoReplace = fileops.RenameNoReplace

// Item is an item in the trash.
type Item struct {
	Dir  string // trash root (contains files/ and info/)
	Name string // name inside files/
	Orig string // original path (absolute)
}

// FilePath is where the item is stored.
func (it Item) FilePath() string { return filepath.Join(it.Dir, "files", it.Name) }

// InfoPath is the item's .trashinfo file.
func (it Item) InfoPath() string { return filepath.Join(it.Dir, "info", it.Name+".trashinfo") }

// Can is a configurable trash (tests use temporary folders).
type Can struct {
	// Home is the user's trash ($XDG_DATA_HOME/Trash). "" disables it.
	Home string
	// TopDir returns the top of path's volume. nil = detect by device.
	TopDir func(path string) (string, error)
	UID    int
	Now    func() time.Time
}

// Default returns the current user's trash.
func Default() *Can {
	home := ""
	if x := os.Getenv("XDG_DATA_HOME"); x != "" && filepath.IsAbs(x) {
		home = filepath.Join(x, "Trash")
	} else if h, err := os.UserHomeDir(); err == nil {
		home = filepath.Join(h, ".local", "share", "Trash")
	}
	return &Can{Home: home, UID: os.Getuid()}
}

func (c *Can) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// Sentinel errors (the UI translates them; see explorer.opsErrText).
var (
	// ErrNoTrash: there is no usable trash for the item.
	ErrNoTrash = errors.New("no Trash is available for this location")
	// ErrIsTrash: the item is (or contains) the trash itself.
	ErrIsTrash = errors.New("the item is (or contains) the Trash itself")
	// ErrNotInTrash: the item to restore is no longer in the trash.
	ErrNotInTrash = errors.New("the item is no longer in the Trash")
)

// plan picks the trash for path: dir is its root, top the top of the volume
// (volume trashes only) and fast reports that moving will be a rename.
func (c *Can) plan(path string) (dir, top string, fast bool, err error) {
	pdev, okp := devOf(filepath.Dir(path))
	if c.Home != "" {
		if hdev, okh := devOf(existingAncestor(c.Home)); !okp || !okh || hdev == pdev {
			return c.Home, "", okp && okh, nil
		}
	}
	if okp {
		if top, err := c.topDir(path); err == nil {
			if d, err := c.volumeTrash(top); err == nil {
				if ddev, ok := devOf(d); ok && ddev == pdev {
					return d, top, true, nil
				}
			}
		}
	}
	if c.Home != "" {
		return c.Home, "", false, nil // another volume: copy and remove
	}
	return "", "", false, ErrNoTrash
}

// Fast reports whether moving path to the trash is instant (a rename).
func (c *Can) Fast(path string) bool {
	abs, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	_, _, fast, err := c.plan(abs)
	return err == nil && fast
}

// Put moves path to the trash.
func (c *Can) Put(path string) (Item, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Item{}, err
	}
	abs = filepath.Clean(abs)
	if _, err := os.Lstat(abs); err != nil {
		return Item{}, err
	}
	dir, top, _, err := c.plan(abs)
	if err != nil {
		return Item{}, err
	}
	if isWithin(dir, abs) || isWithin(abs, dir) {
		return Item{}, ErrIsTrash
	}
	if dir == c.Home {
		if err := ensureDirs(dir, true, c.UID); err != nil {
			return Item{}, err
		}
	}
	rel := abs
	if top != "" { // volume trash: path relative to the top
		if r, err := filepath.Rel(top, abs); err == nil {
			rel = r
		}
	}
	it, err := c.reserve(dir, abs, rel)
	if err != nil {
		return Item{}, err
	}
	err = renameNoReplace(abs, it.FilePath())
	if err == nil {
		return it, nil
	}
	if !errors.Is(err, syscall.EXDEV) {
		os.Remove(it.InfoPath())
		return Item{}, unwrap(err)
	}
	// another volume: copy to the trash and only then remove the source
	if err := fileops.CopyTree(context.Background(), abs, it.FilePath()); err != nil {
		os.RemoveAll(it.FilePath())
		os.Remove(it.InfoPath())
		return Item{}, err
	}
	if err := os.RemoveAll(abs); err != nil {
		return Item{}, fmt.Errorf("copied to the Trash, but the source could not be removed: %w", unwrap(err))
	}
	return it, nil
}

// reserve creates the .trashinfo with a free name (O_EXCL), reserving the name.
func (c *Can) reserve(dir, abs, rel string) (Item, error) {
	base := filepath.Base(abs)
	stem, ext := base, ""
	if e := filepath.Ext(base); e != "" && e != base {
		stem, ext = strings.TrimSuffix(base, e), e
	}
	content := "[Trash Info]\nPath=" + escapePath(rel) + "\nDeletionDate=" + c.now().Format("2006-01-02T15:04:05") + "\n"
	for i := 1; i < 10000; i++ {
		name := base
		if i > 1 {
			name = stem + "." + strconv.Itoa(i) + ext
		}
		it := Item{Dir: dir, Name: name, Orig: abs}
		if _, err := os.Lstat(it.FilePath()); err == nil {
			continue // orphaned leftover
		}
		f, err := os.OpenFile(it.InfoPath(), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return Item{}, unwrap(err)
		}
		_, werr := f.WriteString(content)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		if werr != nil {
			os.Remove(it.InfoPath())
			return Item{}, unwrap(werr)
		}
		return it, nil
	}
	return Item{}, errors.New("could not find a free name in the Trash")
}

// Restore moves the item back to its original path, never overwriting anything.
func (c *Can) Restore(it Item) error {
	if _, err := os.Lstat(it.FilePath()); err != nil {
		return ErrNotInTrash
	}
	if _, err := os.Lstat(it.Orig); err == nil {
		return fmt.Errorf("an item already exists at %s: %w", it.Orig, os.ErrExist)
	}
	if err := fileops.MoveTo(context.Background(), it.FilePath(), it.Orig); err != nil {
		return unwrap(err)
	}
	os.Remove(it.InfoPath())
	return nil
}

// topDir returns the top of path's volume (mount point).
func (c *Can) topDir(path string) (string, error) {
	if c.TopDir != nil {
		return c.TopDir(path)
	}
	d := filepath.Dir(path)
	dev, ok := devOf(d)
	if !ok {
		return "", ErrNoTrash
	}
	for {
		p := filepath.Dir(d)
		if p == d {
			return d, nil
		}
		if pd, ok := devOf(p); !ok || pd != dev {
			return d, nil
		}
		d = p
	}
}

// volumeTrash finds (or creates) the volume trash as per the spec:
// $topdir/.Trash/$uid if .Trash is a folder with the sticky bit (not a link);
// otherwise $topdir/.Trash-$uid, created with mode 0700.
func (c *Can) volumeTrash(top string) (string, error) {
	uid := strconv.Itoa(c.UID)
	if fi, err := os.Lstat(filepath.Join(top, ".Trash")); err == nil &&
		fi.IsDir() && fi.Mode()&os.ModeSymlink == 0 && fi.Mode()&os.ModeSticky != 0 {
		d := filepath.Join(top, ".Trash", uid)
		if err := ensureDirs(d, false, c.UID); err == nil {
			return d, nil
		}
	}
	d := filepath.Join(top, ".Trash-"+uid)
	if err := ensureDirs(d, false, c.UID); err != nil {
		return "", err
	}
	return d, nil
}

// ensureDirs creates dir/{files,info} (0700) and checks, BEFORE entering each
// one, that they are real folders (not links) owned by user uid: a volume
// trash pre-created by another user (e.g. /mnt/x/.Trash-1000 with another
// owner) is never used and never receives anything.
func ensureDirs(dir string, parents bool, uid int) error {
	if parents {
		if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
			return unwrap(err)
		}
	}
	for _, p := range []string{dir, filepath.Join(dir, "files"), filepath.Join(dir, "info")} {
		if err := os.Mkdir(p, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
			return unwrap(err)
		}
		fi, err := os.Lstat(p)
		if err != nil {
			return unwrap(err)
		}
		if !fi.IsDir() { // includes symlinks
			return errors.New(p + ": not a folder")
		}
		if !ownedBy(p, uid) {
			return errors.New(p + ": not owned by the user")
		}
	}
	return nil
}

func existingAncestor(p string) string {
	for {
		if _, err := os.Lstat(p); err == nil {
			return p
		}
		q := filepath.Dir(p)
		if q == p {
			return p
		}
		p = q
	}
}

func isWithin(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))))
}

// escapePath encodes the path as in file:// URLs ("/" is kept).
func escapePath(p string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		ch := p[i]
		switch {
		case ch >= 'a' && ch <= 'z', ch >= 'A' && ch <= 'Z', ch >= '0' && ch <= '9',
			ch == '-', ch == '.', ch == '_', ch == '~', ch == '/':
			b.WriteByte(ch)
		default:
			b.WriteByte('%')
			b.WriteByte(hex[ch>>4])
			b.WriteByte(hex[ch&15])
		}
	}
	return b.String()
}

func unwrap(err error) error {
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
