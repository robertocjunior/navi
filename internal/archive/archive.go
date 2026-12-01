// Package archive compresses items into ZIP files and extracts ZIP/TAR
// (gzip, bzip2) archives using only the standard library.
//
// Extraction treats the archive as hostile: it blocks paths that leave the
// destination folder (zip-slip, absolute paths, drive letters, "\" turning
// into ".."), never writes through symbolic links, never overwrites anything
// (O_EXCL), does not create devices/FIFOs, strips setuid/setgid/sticky and
// aborts compression bombs.
//
// The package never produces UI text: skipped items are reported as typed
// Warning values and failures as sentinel or typed errors, so the caller can
// translate them. Error() strings are English and meant for logs.
package archive

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Progress is called periodically with the bytes processed, the estimated
// total and the current item (relative path inside the archive).
type Progress func(done, total int64, current string)

// Result summarizes the operation.
type Result struct {
	Created  []string  // created paths (top level), absolute
	Files    int       // files written/added
	Warnings []Warning // skipped items and why
}

// WarnCode tells why an item was skipped.
type WarnCode int

const (
	WarnError           WarnCode = iota // Err holds the cause
	WarnDuplicate                       // two sources with the same top-level name
	WarnSpecial                         // FIFO, socket or device
	WarnChanged                         // the item changed while it was being compressed
	WarnBadSymlink                      // unreadable or oversized symbolic link
	WarnUnsupportedType                 // unknown TAR entry type (Detail: type flag)
	WarnHardlinkOutside                 // hard link to an entry outside the archive (Detail: target)
	WarnSymlinkOutside                  // symbolic link pointing outside the folder (Detail: target)
	WarnExists                          // the destination already exists
)

// Warning is a skipped item. Name is the path inside the archive (extraction)
// or relative to the compressed item's parent (compression).
type Warning struct {
	Name   string
	Code   WarnCode
	Detail string
	Err    error // WarnError only
}

// String describes w in English (for logs and tests).
func (w Warning) String() string {
	var why string
	switch w.Code {
	case WarnDuplicate:
		why = "duplicate name"
	case WarnSpecial:
		why = "special file (FIFO/socket/device)"
	case WarnChanged:
		why = "the item changed during compression"
	case WarnBadSymlink:
		why = "invalid symbolic link"
	case WarnUnsupportedType:
		why = "unsupported entry type (" + w.Detail + ")"
	case WarnHardlinkOutside:
		why = fmt.Sprintf("hard link to %q outside the archive", w.Detail)
	case WarnSymlinkOutside:
		why = fmt.Sprintf("symbolic link to %q points outside the folder", w.Detail)
	case WarnExists:
		why = "already exists"
	default:
		why = fmt.Sprint(w.Err)
	}
	return w.Name + ": " + why
}

func (r *Result) warn(name string, code WarnCode, detail string) {
	r.Warnings = append(r.Warnings, Warning{Name: name, Code: code, Detail: detail})
}

func (r *Result) warnErr(name string, err error) {
	r.Warnings = append(r.Warnings, Warning{Name: name, Code: WarnError, Err: err})
}

// Limits protects against compression bombs.
type Limits struct {
	MaxTotal      int64 // total uncompressed size
	MaxEntries    int   // number of entries
	MaxRatio      int64 // tolerated uncompressed/compressed ratio…
	RatioMinBytes int64 // …from this uncompressed volume on
}

// DefaultLimits: 20 GiB, 200 thousand entries, 1000:1 ratio above 256 MiB.
var DefaultLimits = Limits{
	MaxTotal:      20 << 30,
	MaxEntries:    200_000,
	MaxRatio:      1000,
	RatioMinBytes: 256 << 20,
}

// ErrLimit means the archive exceeded a safety limit (likely a bomb). The
// returned error is a *LimitError that matches ErrLimit with errors.Is.
var ErrLimit = errors.New("suspicious archive (possible compression bomb)")

// LimitKind tells which limit was exceeded.
type LimitKind int

const (
	LimitEntries    LimitKind = iota // more than Max entries
	LimitSize                        // uncompressed content larger than Max bytes
	LimitRatio                       // overall compression ratio above Max:1
	LimitEntryRatio                  // entry Name compresses Max:1
)

// LimitError describes the exceeded limit.
type LimitError struct {
	Kind LimitKind
	Max  int64
	Name string // LimitEntryRatio only
}

func (e *LimitError) Error() string {
	var d string
	switch e.Kind {
	case LimitEntries:
		d = fmt.Sprintf("more than %d entries", e.Max)
	case LimitSize:
		d = "uncompressed content larger than " + human(e.Max)
	case LimitRatio:
		d = fmt.Sprintf("compression ratio above %d:1", e.Max)
	default:
		d = fmt.Sprintf("%s compresses %d:1", e.Name, e.Max)
	}
	return ErrLimit.Error() + ": " + d
}

func (e *LimitError) Is(target error) bool { return target == ErrLimit }

// Errors returned by Extract and SafeRel (match with errors.Is).
var (
	ErrUnsupported = errors.New("unsupported format")
	ErrNotRegular  = errors.New("not a regular file")
	ErrNulName     = errors.New("name contains a null character")
	ErrAbsolute    = errors.New("absolute path")
	ErrDriveLetter = errors.New("drive letter")
	ErrDotDot      = errors.New(`path contains ".."`)
	ErrOutside     = errors.New("path outside the folder")
)

// FormatError: the archive is damaged or not in the format its name says.
type FormatError struct {
	Format string // "ZIP", "gzip", "TAR"
	Err    error
}

func (e *FormatError) Error() string { return "invalid " + e.Format + ": " + e.Err.Error() }
func (e *FormatError) Unwrap() error { return e.Err }

// NotDirError: a parent of an entry exists but is not a real folder.
type NotDirError struct{ Name string }

func (e *NotDirError) Error() string { return e.Name + " is not a folder (link or file)" }

// NoFreeNameError: no free "name (n)" was found.
type NoFreeNameError struct{ Name string }

func (e *NoFreeNameError) Error() string { return e.Name + ": no free name" }

// Format is the archive type.
type Format int

const (
	None Format = iota
	Zip
	Tar
	TarGz
	TarBz2
)

var suffixes = []struct {
	ext string
	f   Format
}{
	{".tar.gz", TarGz}, {".tgz", TarGz},
	{".tar.bz2", TarBz2}, {".tbz2", TarBz2}, {".tbz", TarBz2},
	{".tar", Tar}, {".zip", Zip},
}

// Detect identifies the format by name (without reading the content).
func Detect(name string) Format {
	l := strings.ToLower(name)
	for _, s := range suffixes {
		if strings.HasSuffix(l, s.ext) && len(l) > len(s.ext) {
			return s.f
		}
	}
	return None
}

// StemName strips the archive extension: "photos.tar.gz" → "photos".
func StemName(name string) string {
	l := strings.ToLower(name)
	for _, s := range suffixes {
		if strings.HasSuffix(l, s.ext) && len(l) > len(s.ext) {
			return name[:len(name)-len(s.ext)]
		}
	}
	return name
}

// splitExt splits off the extension; hidden files like ".bashrc" have none.
func splitExt(name string) (string, string) {
	ext := filepath.Ext(name)
	if ext == name || ext == "" {
		return name, ""
	}
	return strings.TrimSuffix(name, ext), ext
}

// numbered returns the n-th name candidate: n=1 → name; n>1 → "base (n).ext"
// (folders: "name (n)").
func numbered(name string, n int, isDir bool) string {
	if n <= 1 {
		return name
	}
	if isDir {
		return fmt.Sprintf("%s (%d)", name, n)
	}
	base, ext := splitExt(name)
	return fmt.Sprintf("%s (%d)%s", base, n, ext)
}

// maxTries bounds the search for a free name.
const maxTries = 10000

// createUnique tries create(candidate) with "name", "name (2)"… until it no
// longer fails with os.ErrExist. The creation itself must be atomic (O_EXCL,
// mkdir, symlink).
func createUnique(name string, isDir bool, create func(string) error) (string, error) {
	for n := 1; n <= maxTries; n++ {
		c := numbered(name, n, isDir)
		err := create(c)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, os.ErrExist) {
			return "", err
		}
	}
	return "", &NoFreeNameError{Name: name}
}
