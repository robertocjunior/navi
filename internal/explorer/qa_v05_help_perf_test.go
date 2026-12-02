package explorer

import (
	"testing"
	"time"
)

// BUG QA-1: with the help open, every View() costs ~19 ms (the two-column
// layout search in helpBox is recomputed on every frame). The app enables
// all-motion mouse tracking, so a moving pointer queues hundreds of events and
// the Close click is processed seconds late ("Close does nothing").
// Expected: a help frame costs about the same as a base frame (< 5 ms).
func TestQAV05HelpFrameIsCheap(t *testing.T) {
	m := sized(New(mkTree(t)), 120, 35)
	m.helpOpen = true
	best := time.Hour
	for i := 0; i < 20; i++ {
		t0 := time.Now()
		m.View()
		if d := time.Since(t0); d < best {
			best = d
		}
	}
	if best > 5*time.Millisecond {
		t.Errorf("help View takes %v per frame, want < 5ms", best)
	}
}
