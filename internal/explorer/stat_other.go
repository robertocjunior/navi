//go:build !linux

package explorer

import (
	"os"
	"time"
)

func fileTimes(string, os.FileInfo) (time.Time, time.Time) { return time.Time{}, time.Time{} }
func owner(os.FileInfo) string                             { return "" }
