package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/mdrender"
)

// longBody is a synthetic ~35 KB Markdown body, the shape the drawer prototype measured.
func longBody() string {
	var b strings.Builder
	for i := 0; b.Len() < 35_000; i++ {
		b.WriteString("## Section\n\nA paragraph with **bold**, `code` and enough words to wrap inside the drawer at a narrow width, so the wrapped text has many lines.\n\n- a bullet\n  - nested\n\n")
	}
	return b.String()
}

// uncachedVP is drawerVP as it was before the memo.
func uncachedVP(open bool, w, h int, text string, off int) viewport.Model {
	vp := viewport.New(drawerContentW(w), max(h-drawerH(open, h)-2, 1))
	vp.SetContent(lipgloss.NewStyle().Width(vp.Width).Render(text))
	vp.SetYOffset(off)
	return vp
}

func TestCachedDrawerRendersLikeUncached(t *testing.T) {
	body := longBody()
	for _, w := range []int{40, 100, 40, 100} { // the repeats hit the memo
		raw := strings.Trim(mdrender.Render(body, drawerContentW(w)), "\n")
		if got := mdBody(body, w); got != raw {
			t.Fatalf("w=%d: cached markdown differs from uncached", w)
		}
		if got, want := drawerVP(true, w, 30, raw, 5).View(), uncachedVP(true, w, 30, raw, 5).View(); got != want {
			t.Fatalf("w=%d: cached drawer view differs from uncached", w)
		}
	}
}

func TestDrawerMemoMissesOnChangedBody(t *testing.T) {
	a, b := "# one\n\nalpha", "# one\n\nbeta"
	if mdBody(a, 60) == mdBody(b, 60) {
		t.Error("a changed body rendered the cached text")
	}
	if drawerVP(true, 60, 30, mdBody(a, 60), 0).View() == drawerVP(true, 60, 30, mdBody(b, 60), 0).View() {
		t.Error("a changed body showed the cached drawer")
	}
	if mdBody(a, 60) == mdBody(strings.Repeat("word ", 40)+a, 20) {
		t.Error("sanity")
	}
	long := strings.Repeat("word ", 60)
	if mdBody(long, 30) == mdBody(long, 90) {
		t.Error("a changed width rendered the cached text")
	}
}

func TestWheelEventScrollsDrawerOneLine(t *testing.T) {
	forceANSI256(t)
	s := listSurfaces()[0]
	m := press(t, s.model(t, 40), runeKey("d"))
	g := graphOf(m)
	for i := range g.beads {
		if g.beads[i].ID == g.sel {
			g.beads[i].Description = longBody()
		}
	}
	m.tabs[m.tab] = g
	for i := 1; i <= 3; i++ {
		m = wheel(t, m, 30, false)
		if got := graphOf(m).off; got != i {
			t.Fatalf("after %d wheel events the drawer is at %d, want %d", i, got, i)
		}
	}
	if m = wheel(t, m, 30, true); graphOf(m).off != 2 {
		t.Errorf("wheel up: offset %d, want 2", graphOf(m).off)
	}
}

// drawerWheelFixture is a Graph drawer open on a bead with DESCRIPTION, NOTES, DESIGN and
// ACCEPTANCE bodies and n comments, every body long and distinct (the memo keys on text).
func drawerWheelFixture(t *testing.T, n int) Model {
	t.Helper()
	forceANSI256(t)
	s := listSurfaces()[0]
	m := press(t, s.model(t, 40), runeKey("d"))
	g := graphOf(m)
	var cs []bd.Comment
	for i := range n {
		cs = append(cs, bd.Comment{Author: "franky", Text: fmt.Sprintf("comment %d\n\n%s", i, longBody())})
	}
	for i := range g.beads {
		if b := &g.beads[i]; b.ID == g.sel {
			b.Description = "description\n\n" + longBody()
			b.Notes = "notes\n\n" + longBody()
			b.Design = "design\n\n" + longBody()
			b.AcceptanceCriteria = "acceptance\n\n" + longBody()
			b.CommentCount = n
			m.comments = map[commentKey]commentEntry{{b.ID, n}: {cs: cs}}
		}
	}
	m.tabs[m.tab] = g
	return m.WithMouse(true)
}

// resetMemos empties both drawer memos and zeroes their miss counters.
func resetMemos() { resetDrawerMemos(true) }

// resetDrawerMemos zeroes both drawer memos' miss counters, and empties them when clear.
func resetDrawerMemos(clear bool) {
	for _, c := range []*memo{&mdMemo, &wrapMemo} {
		c.mu.Lock()
		if clear {
			c.es = nil
		}
		c.misses = 0
		c.mu.Unlock()
	}
}

func memoMisses(c *memo) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.misses
}

// TestDrawerWheelMissesNoMemoWhenWarm counts memo misses, not time: the first wheel event
// after clearing both memos builds each body and the wrapped text once, and the next 50 events
// build nothing, so a memo missing on every frame (or removed) fails here. One case is a
// commented bead (five bodies); the other sits at the comment ceiling memoCap supports.
func TestDrawerWheelMissesNoMemoWhenWarm(t *testing.T) {
	const ceiling = 60
	if memoCommentCeiling != ceiling {
		t.Fatalf("memoCap %d holds %d comments beside the 4 sections, test names the ceiling %d", memoCap, memoCommentCeiling, ceiling)
	}
	for _, tc := range []struct {
		name     string
		comments int
	}{{"one comment", 1}, {"at the comment ceiling", ceiling}} {
		t.Run(tc.name, func(t *testing.T) {
			m := drawerWheelFixture(t, tc.comments)
			resetMemos()
			event := func() {
				m, _ = send(t, m, tea.MouseMsg{X: 5, Y: 30, Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress})
				_ = m.View()
			}
			event()
			bodies := 4 + tc.comments
			if got := memoMisses(&mdMemo); got != bodies {
				t.Errorf("first event: mdMemo missed %d times, want once per body (%d)", got, bodies)
			}
			if got := memoMisses(&wrapMemo); got != 1 {
				t.Errorf("first event: wrapMemo missed %d times, want 1", got)
			}
			resetDrawerMemos(false)
			for range 50 {
				event()
			}
			if got := memoMisses(&mdMemo); got != 0 {
				t.Errorf("50 warm events: mdMemo missed %d times, want 0", got)
			}
			if got := memoMisses(&wrapMemo); got != 0 {
				t.Errorf("50 warm events: wrapMemo missed %d times, want 0", got)
			}
		})
	}
}

func BenchmarkDrawerWheel(b *testing.B) {
	body, w := longBody(), 120
	b.ReportAllocs()
	for i := 0; b.Loop(); i++ {
		vp := drawerVP(true, w, 40, mdBody(body, w), i%100)
		_ = wheelDrawer(vp, 1)
	}
}
