//go:build unix

package archive

import (
	"context"
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func mkfifo(p string) error { return syscall.Mkfifo(p, 0o644) }

func TestExtractRejectsFIFOWithoutBlocking(t *testing.T) {
	dir := t.TempDir()
	fifo := filepath.Join(dir, "pipe.zip")
	if err := mkfifo(fifo); err != nil {
		t.Skipf("mkfifo unavailable: %v", err)
	}
	dest := filepath.Join(dir, "out")

	errCh := make(chan error, 1)
	go func() {
		_, err := Extract(context.Background(), fifo, dest, false, DefaultLimits, nil)
		errCh <- err
	}()

	select {
	case err := <-errCh:
		if !errors.Is(err, ErrNotRegular) {
			t.Fatalf("Extract(FIFO) = %v, want ErrNotRegular", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Extract blocked on a FIFO")
	}
}
