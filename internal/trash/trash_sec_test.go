//go:build unix

package trash

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// SEC: a volume trash owned by someone else is not used and nothing is created
// inside it (the owner check comes before creating files/ and info/).
func TestSecVolumeTrashOwnedByAnotherUser(t *testing.T) {
	top := t.TempDir()
	other := os.Getuid() + 4242 // the folder below belongs to us, not to "other"
	d := filepath.Join(top, ".Trash-"+strconv.Itoa(other))
	if err := os.Mkdir(d, 0o700); err != nil {
		t.Fatal(err)
	}
	c := &Can{UID: other}
	if _, err := c.volumeTrash(top); err == nil {
		t.Fatal("trash owned by another user accepted")
	}
	if ents, _ := os.ReadDir(d); len(ents) != 0 {
		t.Errorf("created inside another user's trash: %v", ents)
	}
	// .Trash-uid as a link to somewhere else: rejected
	top2 := t.TempDir()
	target := t.TempDir()
	os.Symlink(target, filepath.Join(top2, ".Trash-"+strconv.Itoa(os.Getuid())))
	if _, err := (&Can{UID: os.Getuid()}).volumeTrash(top2); err == nil {
		t.Error("volume trash via a link accepted")
	}
	if ents, _ := os.ReadDir(target); len(ents) != 0 {
		t.Errorf("created in the link target: %v", ents)
	}
}
