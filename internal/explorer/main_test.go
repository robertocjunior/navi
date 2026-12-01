package explorer

import (
	"os"
	"testing"

	zone "github.com/lrstanley/bubblezone"
)

func TestMain(m *testing.M) {
	zone.NewGlobal()
	setWinClipboard = func(string) {} // tests never touch the real clipboard
	os.Exit(m.Run())
}
