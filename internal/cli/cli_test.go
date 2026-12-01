package cli

import (
	"errors"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		args []string
		want Options
		err  bool
	}{
		{nil, Options{}, false},
		{[]string{"/tmp"}, Options{Dir: "/tmp"}, false},
		{[]string{"-h"}, Options{Help: true}, false},
		{[]string{"--version"}, Options{Version: true}, false},
		{[]string{"-v"}, Options{Version: true}, false},
		{[]string{"--config"}, Options{Config: true}, false},
		{[]string{"--update"}, Options{Update: true}, false},
		{[]string{"--help", "/x"}, Options{Help: true, Dir: "/x"}, false},
		{[]string{"--", "-dashed-folder"}, Options{Dir: "-dashed-folder"}, false},
		{[]string{"--", "--config"}, Options{Dir: "--config"}, false},
		{[]string{"--cd-file", "x"}, Options{}, true}, // removed option
		{[]string{"--init", "bash"}, Options{}, true}, // removed option
		{[]string{"a", "b"}, Options{}, true},
	}
	for _, c := range cases {
		got, err := Parse(c.args)
		if c.err {
			if !errors.Is(err, ErrUsage) {
				t.Errorf("%v: expected a usage error, got %v", c.args, err)
			}
			continue
		}
		if err != nil || got != c.want {
			t.Errorf("%v: %+v, %v", c.args, got, err)
		}
	}
}

func TestUsageErrorMessage(t *testing.T) {
	_, err := Parse([]string{"--bogus"})
	if err == nil || err.Error() != "unknown option: --bogus" {
		t.Errorf("message = %v", err)
	}
}

func TestUsageDocumentsOptionsAndConfigPath(t *testing.T) {
	u := Usage("/home/u/.config/navi/config.json")
	for _, want := range []string{"--config", "--update", "--version", "--help", "/home/u/.config/navi/config.json"} {
		if !strings.Contains(u, want) {
			t.Errorf("usage is missing %q:\n%s", want, u)
		}
	}
}
