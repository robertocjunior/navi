package opener

// StartDetached starts l detached from the TUI: stdin/stdout/stderr bound to
// /dev/null (nil in exec.Cmd), a new session (no controlling terminal, so it
// does not get navi's Ctrl+C) and without waiting for it to finish. Wait runs
// in a goroutine only to reap the process (avoids zombies); the exit code is
// ignored — explorer.exe, for instance, returns 1 even when it opens the
// window.
func StartDetached(l Launch) error {
	if l.Inline {
		return ErrInline
	}
	if err := checkPath(l.Path); err != nil {
		return err
	}
	c := l.Command()
	detach(c)
	if err := c.Start(); err != nil {
		return err
	}
	go func() { _ = c.Wait() }()
	return nil
}
