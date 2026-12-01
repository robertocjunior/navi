package explorer

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/robertocjunior/navi/internal/config"
	"github.com/robertocjunior/navi/internal/i18n"
)

// Entry is an item shown in the contents pane.
type Entry struct {
	Name   string // raw name (NOT sanitized; sanitize when displaying)
	IsDir  bool   // directory (or symlink pointing to a directory)
	Parent bool   // special ".." entry
	Link   bool   // is a symlink
	Broken bool   // broken symlink (missing/unreachable target)

	// metadata loaded lazily, only for the visible rows
	infoLoaded bool
	Size       int64
	ModTime    time.Time
	Mode       os.FileMode
	Target     string // symlink target (raw; sanitize when displaying)
}

// ReadEntries reads dir and returns the entries already filtered and sorted
// (without ".."). Symlinks are resolved with os.Stat: if they point to a
// directory they become navigable; if the target is missing they are marked
// Broken. No file is opened. On a partial read it returns what it got together
// with the error.
func ReadEntries(dir string, showHidden bool) ([]Entry, error) {
	des, err := os.ReadDir(dir)
	if err != nil && len(des) == 0 {
		return nil, err
	}
	out := make([]Entry, 0, len(des))
	for _, de := range des {
		name := de.Name()
		if !showHidden && isHidden(name) {
			continue
		}
		e := Entry{Name: name}
		if de.Type()&os.ModeSymlink != 0 {
			e.Link = true
			if fi, serr := os.Stat(filepath.Join(dir, name)); serr != nil {
				e.Broken = true
			} else {
				e.IsDir = fi.IsDir()
			}
		} else {
			e.IsDir = de.IsDir()
		}
		out = append(out, e)
	}
	SortEntries(out)
	return out, err
}

func isHidden(name string) bool { return strings.HasPrefix(name, ".") }

// loadInfo fills size and date (follows symlinks; on failure uses the link itself).
func (e *Entry) loadInfo(dir string) {
	if e.infoLoaded || e.Parent {
		return
	}
	e.infoLoaded = true
	p := filepath.Join(dir, e.Name)
	if e.Link {
		e.Target, _ = os.Readlink(p)
	}
	fi, err := os.Stat(p)
	if err != nil {
		fi, err = os.Lstat(p)
	}
	if err != nil {
		return
	}
	e.Size, e.ModTime, e.Mode = fi.Size(), fi.ModTime(), fi.Mode()
}

// SortEntries sorts: ".." first, then folders, then files; within each group by
// case-insensitive name (ties broken by the exact name, to stay stable).
func SortEntries(es []Entry) {
	sort.SliceStable(es, func(i, j int) bool {
		a, b := es[i], es[j]
		if a.Parent != b.Parent {
			return a.Parent
		}
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		la, lb := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if la != lb {
			return la < lb
		}
		return a.Name < b.Name
	})
}

// BuildList builds the list shown for dir: ".." (except at the root) + entries.
func BuildList(dir string, entries []Entry) []Entry {
	if isRoot(dir) {
		return entries
	}
	out := make([]Entry, 0, len(entries)+1)
	out = append(out, Entry{Name: "..", IsDir: true, Parent: true})
	return append(out, entries...)
}

func isRoot(dir string) bool {
	d := filepath.Clean(dir)
	return filepath.Dir(d) == d
}

// ClampScroll returns the offset that keeps cursor visible in a window of
// height rows with n items. Never negative.
func ClampScroll(cursor, offset, height, n int) int {
	if height < 1 {
		height = 1
	}
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+height {
		offset = cursor - height + 1
	}
	if maxOff := n - height; offset > maxOff {
		offset = maxOff
	}
	if offset < 0 {
		offset = 0
	}
	return offset
}

// ClampCursor limits cursor to [0, n-1] (0 when empty).
func ClampCursor(cursor, n int) int {
	if cursor >= n {
		cursor = n - 1
	}
	if cursor < 0 {
		cursor = 0
	}
	return cursor
}

// IndexOf returns the index of the entry named name in es, or -1.
func IndexOf(es []Entry, name string) int {
	for i, e := range es {
		if !e.Parent && e.Name == name {
			return i
		}
	}
	return -1
}

// Crumb is a breadcrumb segment.
type Crumb struct {
	Label string
	Path  string
}

// Crumbs splits an absolute path into navigable segments, starting at the root.
func Crumbs(dir string) []Crumb {
	dir = filepath.Clean(dir)
	var rev []Crumb
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			rev = append(rev, Crumb{Label: dir, Path: dir})
			break
		}
		rev = append(rev, Crumb{Label: filepath.Base(dir), Path: dir})
		dir = parent
	}
	out := make([]Crumb, len(rev))
	for i := range rev {
		out[i] = rev[len(rev)-1-i]
	}
	return out
}

// HumanSize formats bytes following the size_units setting: "binary" uses
// B/KB/MB/GB/TB with base 1024; "decimal" uses B/kB/MB/GB/TB with base 1000.
// The decimal separator comes from the language (core.decimal_sep).
func HumanSize(n int64) string {
	base := sizeBase()
	units := []string{"KB", "MB", "GB", "TB", "PB"}
	if base == 1000 {
		units[0] = "kB"
	}
	if float64(n) < base {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n) / base
	i := 0
	for f >= base && i < len(units)-1 {
		f /= base
		i++
	}
	if f < 10 {
		s := fmt.Sprintf("%.1f", f)
		if sep := i18n.T("core.decimal_sep"); sep != "." && sep != "core.decimal_sep" {
			s = strings.Replace(s, ".", sep, 1)
		}
		return s + " " + units[i]
	}
	return fmt.Sprintf("%.0f %s", f, units[i])
}

// isoDateLayout is the layout of the "iso" date_format setting.
const isoDateLayout = "2006-01-02 15:04"

// listDateLayout is the Go time layout of the list date column and the footer:
// the language's layout (core.date_layout) or ISO, per the date_format setting.
func listDateLayout() string {
	if config.Get().DateFormat == "iso" {
		return isoDateLayout
	}
	if l := i18n.T("core.date_layout"); l != "core.date_layout" && l != "" {
		return l
	}
	return isoDateLayout
}

// fmtListDate formats t for the list date column and the footer.
func fmtListDate(t time.Time) string { return t.Format(listDateLayout()) }

// dateCol is the width of the date column: the widest date the layout can
// produce plus one column of spacing (17 for "02/01/2006 15:04").
func dateCol() int {
	layout := listDateLayout()
	w := 0
	for mo := time.January; mo <= time.December; mo++ {
		w = max(w, lipgloss.Width(time.Date(2026, mo, 28, 23, 59, 0, 0, time.UTC).Format(layout)))
	}
	return w + 1
}
