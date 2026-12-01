package opener

import (
	"errors"
	"testing"
)

// SEC: the "code" of another Windows user (or of C:\Users\Public, writable
// by everyone) is never picked.
func TestSecCodeFromAnotherProfile(t *testing.T) {
	pub := "/mnt/c/Users/Public/AppData/Local/Programs/Microsoft VS Code/bin/code"
	a := "/mnt/c/Users/aaron/AppData/Local/Programs/Microsoft VS Code/bin/code"
	b := "/mnt/c/Users/Maria/AppData/Local/Programs/Microsoft VS Code/bin/code"
	pf := "/mnt/c/Program Files/Microsoft VS Code/bin/code"
	cases := []struct {
		ms   []string
		user string
		want string
	}{
		{[]string{pub}, "x", ""},
		{[]string{a, b}, "maria", b},
		{[]string{a, b}, "other", ""},
		{[]string{pub, b}, "", b},
		{[]string{pf}, "", pf},
	}
	for _, c := range cases {
		if got := pickWinCode(c.ms, c.user); got != c.want {
			t.Errorf("%v user=%q: %q, want %q", c.ms, c.user, got, c.want)
		}
	}
	e := fakeEnv(true, map[string]string{"USER": "other"})
	e.Glob = func(g string) ([]string, error) {
		if g == vscodeWinGlobs[0] {
			return []string{a, b}, nil
		}
		return nil, nil
	}
	if s := DetectWith(e); s.Code != "" {
		t.Errorf("picked code from another profile: %q", s.Code)
	}
}

// SEC: "%VAR%" is expanded by Windows Terminal; it never reaches wt.exe.
func TestSecPercentInWT(t *testing.T) {
	s := DetectWith(fakeEnv(true, map[string]string{"WSL_DISTRO_NAME": "Ubuntu"}, "wt.exe"))
	if _, err := s.Terminal("/home/%USERPROFILE%"); !errors.Is(err, ErrUnsafeWin) {
		t.Errorf("%%VAR%% in wt: %v", err)
	}
}
