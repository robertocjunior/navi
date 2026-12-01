package config

import (
	"io"
	"os"
	"path/filepath"
	"strings"
)

// StateDir returns navi's state directory ($XDG_STATE_HOME/navi or
// ~/.local/state/navi).
func StateDir() string {
	if x := os.Getenv("XDG_STATE_HOME"); filepath.IsAbs(x) {
		return filepath.Join(x, "navi")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".local", "state", "navi")
}

// LastDirPath returns the file that remembers the last folder visited.
func LastDirPath() string {
	d := StateDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "last_dir")
}

// UpdateCheckPath returns the file that caches the last background update check.
func UpdateCheckPath() string {
	d := StateDir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "update_check.json")
}

// maxLastDir bounds how much of the last_dir file is read.
const maxLastDir = 64 << 10

// ReadLastDir returns the folder stored in path, or "" when the file is
// missing, unreadable, or does not name an existing absolute directory.
func ReadLastDir(path string) string {
	if path == "" {
		return ""
	}
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxLastDir+1))
	if err != nil || len(b) > maxLastDir {
		return ""
	}
	dir := strings.TrimRight(string(b), "\r\n")
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\x00\n") {
		return ""
	}
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return ""
	}
	return filepath.Clean(dir)
}

// WriteLastDir stores dir in path (file 0600, directory 0700).
func WriteLastDir(path, dir string) error {
	if path == "" || !filepath.IsAbs(dir) {
		return os.ErrInvalid
	}
	return writeAtomic(path, []byte(dir+"\n"))
}
