package app

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	zone "github.com/lrstanley/bubblezone"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	os.Exit(m.Run())
}

// Dir follows navigation.
func TestDirFollowsNavigation(t *testing.T) {
	d := t.TempDir()
	sub := filepath.Join(d, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	var m tea.Model = New(sub)
	if m.(Model).Dir() != sub {
		t.Fatalf("initial Dir = %q", m.(Model).Dir())
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = m.Update(tea.KeyMsg{Type: tea.KeyBackspace})
	if got := m.(Model).Dir(); got != d {
		t.Errorf("Dir after going up = %q, want %q", got, d)
	}
	// in the list, letters jump to items (type-ahead); quitting is Ctrl+Q
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlQ})
	if cmd == nil {
		t.Fatal("Ctrl+Q did not quit")
	}
	if _, ok := cmd().(tea.QuitMsg); !ok {
		t.Error("Ctrl+Q did not produce a QuitMsg")
	}
}

func TestResolveStart(t *testing.T) {
	cwd, home, last := t.TempDir(), t.TempDir(), t.TempDir()
	arg := t.TempDir()
	env := Env{
		Getwd:       func() (string, error) { return cwd, nil },
		UserHomeDir: func() (string, error) { return home, nil },
		LastDir:     func() string { return last },
	}
	cases := []struct {
		arg, mode, want string
	}{
		{"", "current", cwd},
		{"", "home", home},
		{"", "last", last},
		{arg, "home", arg}, // an explicit folder always wins
		{arg, "last", arg},
		{filepath.Join(arg, "missing"), "home", cwd}, // invalid argument → current folder
	}
	for _, c := range cases {
		if got := ResolveStart(c.arg, c.mode, env); got != c.want {
			t.Errorf("ResolveStart(%q, %q) = %q, want %q", c.arg, c.mode, got, c.want)
		}
	}
	// no last folder recorded → current folder
	env.LastDir = func() string { return "" }
	if got := ResolveStart("", "last", env); got != cwd {
		t.Errorf("last without state = %q, want %q", got, cwd)
	}
	// current folder unavailable → home
	env.Getwd = func() (string, error) { return "", errors.New("gone") }
	if got := ResolveStart("", "current", env); got != home {
		t.Errorf("without cwd = %q, want %q", got, home)
	}
}
