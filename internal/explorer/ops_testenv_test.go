package explorer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/robertocjunior/navi/internal/trash"
)

// Tests NEVER use the real Trash: each item goes to the "volume" trash at the
// top of the test's temporary folder (e.g. /tmp/TestX123/.Trash-1000), which
// t.TempDir() itself removes at the end.
func init() { opsTrash = testTrash() }

func testTrash() *trash.Can {
	tmp := filepath.Clean(os.TempDir())
	return &trash.Can{
		UID: os.Getuid(),
		TopDir: func(p string) (string, error) {
			rel, err := filepath.Rel(tmp, p)
			if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				return "", errors.New("outside the temporary folder")
			}
			return filepath.Join(tmp, strings.SplitN(rel, string(filepath.Separator), 2)[0]), nil
		},
	}
}
