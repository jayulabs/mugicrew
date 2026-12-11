package tui

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
)

var instrSink uint64

// instrLoop is a fixed integer loop, a few instructions per iteration.
func instrLoop(n int) {
	x := uint64(n)
	for i := 0; i < n; i++ {
		x = x*6364136223846793005 + 1442695040888963407
	}
	atomic.AddUint64(&instrSink, x)
}

// TestInstrCountersSmoke opens the real counters around a fixed loop. It skips
// with the error when the host refuses them: other hosts, sandboxes and a paranoid
// kernel are not failures.
func TestInstrCountersSmoke(t *testing.T) {
	c, err := openInstrCounters()
	if err != nil {
		t.Skipf("counters unavailable: %v", err)
	}
	defer c.Close()
	const n = 5_000_000
	instrLoop(n)
	base, err := c.Read()
	if err != nil {
		t.Skipf("counters unreadable: %v", err)
	}
	if base.Core+base.Atom < n {
		t.Errorf("sum %d for a %d-iteration loop, want at least %d", base.Core+base.Atom, n, n)
	}
	// A thread cloned after the open is counted too (inherit).
	// Several goroutines stay locked at once, so the runtime must clone fresh
	// threads for them rather than reuse one that existed at the open.
	const workers = 4
	var started, done sync.WaitGroup
	started.Add(workers)
	done.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer done.Done()
			runtime.LockOSThread() // never unlocked: the thread exits with the goroutine
			started.Done()
			started.Wait() // all locked together
			instrLoop(n)
		}()
	}
	done.Wait()
	after, err := c.Read()
	if err != nil {
		t.Fatal(err)
	}
	if got := (after.Core + after.Atom) - (base.Core + base.Atom); got < n*4 {
		t.Errorf("later thread added %d instructions, want at least %d", got, n*4)
	}
}
