package tui

import (
	"reflect"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

var memoLabels = []string{"1 Graph", "2 Sessions", "3 Chart", "4 Settings", "5 Extra"}

func memoBinds() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")),
		key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "done")),
	}
}

func TestTabLayoutMemoMatchesFreshAcrossThemeAndProfile(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev); applyTheme(darkPalette) })
	check := func(when string) {
		t.Helper()
		got := tabLayout(memoLabels, 1, -1, 2, 60)
		if want := tabLayoutRaw(memoLabels, 1, -1, 2, 60); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: memo differs from fresh layout", when)
		}
	}
	applyTheme(darkPalette)
	check("dark")
	check("dark again")
	applyTheme(lightPalette)
	check("after theme switch")
	lipgloss.SetColorProfile(termenv.ANSI)
	check("after profile switch")
}

func TestTabLayoutMemoSpansAreCloned(t *testing.T) {
	a := tabLayout(memoLabels, 0, -1, -1, 80)
	want := append([]tabSpan(nil), a.spans...)
	a.spans[0].x1 = 999
	b := tabLayout(memoLabels, 0, -1, -1, 80)
	if !reflect.DeepEqual(b.spans, want) {
		t.Fatalf("edited spans leaked into the memo: %v", b.spans)
	}
}

func TestSectionedBarMemoMatchesFreshAfterApplyTheme(t *testing.T) {
	prev := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.ANSI256)
	t.Cleanup(func() { lipgloss.SetColorProfile(prev); applyTheme(darkPalette) })
	applyTheme(darkPalette)
	_ = sectionedBar(memoBinds(), 60, false)
	applyTheme(lightPalette)
	if got, want := sectionedBar(memoBinds(), 60, false), sectionedBarRaw(memoBinds(), 60, false); got != want {
		t.Fatalf("memo %q != fresh %q", got, want)
	}
}

func TestRenderMemosStayBounded(t *testing.T) {
	for i := 0; i < memoBound*2+3; i++ {
		tabLayout(memoLabels, 0, -1, -1, 30+i)
		sectionedBar(memoBinds(), 20+i, false)
		if n := tabMemo.size(); n > memoBound {
			t.Fatalf("tabMemo holds %d entries", n)
		}
		if n := barMemo.size(); n > memoBound {
			t.Fatalf("barMemo holds %d entries", n)
		}
	}
}
