package tui

import (
	"fmt"
	"sync"
	"sync/atomic"

	"github.com/charmbracelet/lipgloss"
)

// memoBound is how many entries a render memo holds before it is cleared whole.
const memoBound = 256

// themeGen counts applyTheme calls, so a memo never returns bytes drawn in another theme.
var themeGen atomic.Uint64

// styleKey names everything besides a draw's arguments that changes its bytes.
func styleKey() string {
	return fmt.Sprintf("%d/%d/%v", themeGen.Load(), int(lipgloss.ColorProfile()), lipgloss.HasDarkBackground())
}

// renderMemo is a bounded map behind a mutex, cleared whole at memoBound entries.
type renderMemo[V any] struct {
	mu sync.Mutex
	m  map[string]V
}

func (c *renderMemo[V]) get(k string) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[k]
	return v, ok
}

func (c *renderMemo[V]) put(k string, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) >= memoBound {
		c.m = make(map[string]V)
	}
	c.m[k] = v
}

// memoize returns the value held under k, or builds, stores and returns it. fix, if
// non-nil, runs on every returned value, so a caller can copy what it hands out.
func (c *renderMemo[V]) memoize(k string, build func() V, fix func(V) V) V {
	v, ok := c.get(k)
	if !ok {
		v = build()
		c.put(k, v)
	}
	if fix != nil {
		v = fix(v)
	}
	return v
}

func (c *renderMemo[V]) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

var (
	tabMemo renderMemo[tabStrip]
	barMemo renderMemo[string]
)
