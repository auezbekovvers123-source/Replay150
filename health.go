package main

import "time"

// glance keeps a capture alive while something else has the focus for a moment,
// such as a notification or an overlay. Starting over costs the game a hitch and
// leaves a hole in the replay.
type glance struct{ ticks int }

const glanceTicks = 3 // Seconds.

func (g *glance) back() { g.ticks = 0 }

// away counts one second without focus. True means carry on.
func (g *glance) away(recording, visible bool) bool {
	if !recording || !visible {
		g.ticks = glanceTicks // Coming back is the only way to start again.
		return false
	}
	g.ticks++
	return g.ticks <= glanceTicks
}

const healthMinimum = 25 * time.Second
const healthMaximum = 100 * time.Second // Shorter than the default replay, so a fault cannot fill it.

// Each check decodes one second of video beside the game. Back off while
// footage is healthy and return to the short interval after any warning.
func healthDelay(clean int) time.Duration {
	delay := healthMinimum
	for i := 0; i < clean && delay < healthMaximum; i++ {
		delay *= 2
	}
	if delay > healthMaximum {
		delay = healthMaximum
	}
	return delay
}

// A frozen or black picture encodes to much less data. Comparing segment sizes
// costs nothing, so it can request a check without waiting for the long delay.
func (r *ring) sizeDropped() bool {
	const recent = 4
	r.Lock()
	defer r.Unlock()
	n := len(r.chunks)
	if n < 3*recent {
		return false
	}
	last := 0
	for _, c := range r.chunks[n-recent:] {
		last += len(c)
	}
	return last*3*(n-recent) < (r.size-last)*recent
}
