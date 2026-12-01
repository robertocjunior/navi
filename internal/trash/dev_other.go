//go:build !unix

package trash

func devOf(string) (uint64, bool) { return 0, false }
func ownedBy(string, int) bool    { return true }
