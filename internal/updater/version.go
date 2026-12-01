// Package updater implements interactive self-updating for navi.
package updater

import (
	"strconv"
	"strings"
)

// ParseSemver parses a version string such as "v0.3.0" or "0.3.0-rc.1+build".
func ParseSemver(s string) (major, minor, patch int, pre string, ok bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "v")
	s = strings.TrimPrefix(s, "V")
	if s == "" {
		return 0, 0, 0, "", false
	}
	if i := strings.IndexByte(s, '+'); i >= 0 {
		s = s[:i]
	}
	if i := strings.IndexByte(s, '-'); i >= 0 {
		pre = s[i+1:]
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) != 3 {
		return 0, 0, 0, "", false
	}
	var err error
	if major, err = strconv.Atoi(parts[0]); err != nil || major < 0 {
		return 0, 0, 0, "", false
	}
	if minor, err = strconv.Atoi(parts[1]); err != nil || minor < 0 {
		return 0, 0, 0, "", false
	}
	if patch, err = strconv.Atoi(parts[2]); err != nil || patch < 0 {
		return 0, 0, 0, "", false
	}
	return major, minor, patch, pre, true
}

// IsNewer reports whether latest is a newer release than current.
// Non-semver current versions (e.g. "dev" or empty) always treat a valid latest
// release as newer.
func IsNewer(current, latest string) bool {
	lmaj, lmin, lpat, lpre, lok := ParseSemver(latest)
	if !lok {
		return false
	}
	cmaj, cmin, cpat, cpre, cok := ParseSemver(current)
	if !cok {
		return true
	}
	if lmaj != cmaj {
		return lmaj > cmaj
	}
	if lmin != cmin {
		return lmin > cmin
	}
	if lpat != cpat {
		return lpat > cpat
	}
	if cpre != "" && lpre == "" {
		return true
	}
	if cpre == "" && lpre != "" {
		return false
	}
	return lpre > cpre
}

// ExtractCodename extracts a trailing "(Codename)" from a release title such
// as "navi v0.3.0 (Link)".
func ExtractCodename(releaseName string) string {
	s := strings.TrimSpace(releaseName)
	if !strings.HasSuffix(s, ")") {
		return ""
	}
	open := strings.LastIndexByte(s, '(')
	if open < 0 {
		return ""
	}
	return strings.TrimSpace(s[open+1 : len(s)-1])
}

// FormatVersion formats a version string with an optional codename.
func FormatVersion(ver, codename string) string {
	ver = strings.TrimSpace(ver)
	codename = strings.TrimSpace(codename)
	if ver == "" {
		ver = "dev"
	}
	if codename == "" {
		return ver
	}
	return ver + " (" + codename + ")"
}
