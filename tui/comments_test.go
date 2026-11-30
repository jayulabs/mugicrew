package tui

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/session"
)

// commentModel is a Graph-tab Model on one bead with n comments, which the graph holds as the bead's
// comments (and which a later send of other beads drops: seed again after it).
func commentModel(t *testing.T, n int) Model {
	t.Helper()
	stubCommonDir(t, t.TempDir())
	m := sized(t, 100, 40)
	m, _ = send(t, m, loadedMsg{beads: commentBeads(n), live: map[string]bool{}, sessions: map[string]session.Info{}})
	seedComments(t, "b", n, "hello there")
	m, _ = send(t, m, runeKey("4"))
	return selectBead(t, m, "b")
}

// seedComments gives bead id n comments of text in t's graph.
func seedComments(t *testing.T, id string, n int, text string) {
	t.Helper()
	for range n {
		if err := graph(t).AddComment(id, text); err != nil {
			t.Fatal(err)
		}
	}
}

func commentBeads(n int) []bd.Bead {
	return []bd.Bead{
		{ID: "ini", Kind: contract.KindInitiative, Container: true, Status: "open", Title: "Ship", Created: epoch},
		{ID: "b", Kind: contract.KindBuild, Status: "open", Title: "A build", Parent: "ini", CommentCount: n, Created: epoch},
	}
}

func TestCommentsFetchedOncePerOpenDrawer(t *testing.T) {
	m := commentModel(t, 1)
	if got := ansi.Strip(m.View()); strings.Contains(got, "hello there") {
		t.Fatalf("closed drawer shows comments:\n%s", got)
	}
	m = press(t, m, runeKey("d")) // open the drawer: fetch, and a tick must not repeat it
	if got := ansi.Strip(m.View()); !strings.Contains(got, "hello there") || !strings.Contains(got, bdtest.Actor+" · —") || !strings.Contains(got, "COMMENTS (1)") {
		t.Errorf("comments not shown:\n%s", got)
	}
	seedComments(t, "b", 1, "second thought") // the count the snapshot holds is still 1: the cached fetch stands
	m, _ = send(t, m, tickMsg{})
	if got := ansi.Strip(m.View()); strings.Contains(got, "second thought") {
		t.Errorf("repeat updates refetched:\n%s", got)
	}
	// a bumped count misses the (id, count) key
	m, cmd := send(t, m, loadedMsg{beads: commentBeads(2), live: map[string]bool{}, sessions: map[string]session.Info{}})
	seedComments(t, "b", 2, "second thought")
	m = settle(t, m, cmd)
	if got := ansi.Strip(m.View()); !strings.Contains(got, "second thought") || !strings.Contains(got, "COMMENTS (2)") {
		t.Errorf("bumped count not refetched:\n%s", got)
	}
}

func TestCommentsNotFetchedForClosedDrawerOrZeroCount(t *testing.T) {
	m := commentModel(t, 0)
	seedComments(t, "b", 1, "unseen") // a comment the count does not announce
	m = press(t, m, runeKey("d"))
	if got := ansi.Strip(m.View()); strings.Contains(got, "unseen") {
		t.Errorf("count 0 fetched:\n%s", got)
	}
}

func TestF5RetriesCommentsError(t *testing.T) {
	m := commentModel(t, 1)
	graph(t).FailOn("Comments", "b", errors.New("bd down\nhint: retry"))
	m = press(t, m, runeKey("d"))
	if got := ansi.Strip(m.View()); !strings.Contains(got, "couldn't load comments: bd down hint: retry") {
		t.Fatalf("error line missing:\n%s", got)
	}
	graph(t).Heal("Comments", "b")
	m, _ = send(t, m, tickMsg{})
	if got := ansi.Strip(m.View()); strings.Contains(got, "hello there") {
		t.Fatalf("error entry refetched without f5:\n%s", got)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyF5})
	if got := ansi.Strip(m.View()); !strings.Contains(got, "hello there") {
		t.Errorf("f5 did not retry:\n%s", got)
	}
}

func TestIdeateDetailShowsSharedBody(t *testing.T) {
	bs := []bd.Bead{
		{ID: "ini", Kind: contract.KindInitiative, Container: true, Status: "open", Title: "Ship", Notes: "init note", CommentCount: 1, Created: epoch},
		{ID: "s", Kind: contract.KindSignal, Status: "closed", Title: "A signal", Parent: "ini", Notes: "sig note", Labels: []string{"x"}, Created: epoch},
	}
	cm := map[commentKey]commentEntry{{"s", 1}: {cs: []bd.Comment{{Author: "Franky", Text: "c1", Created: time.Now()}}}}
	tab := ideaTab{ideaData: ideaData{beads: bs, gate: graphData{beads: bs, w: 100, comments: cm}, w: 100, h: 30}}
	got := ansi.Strip(tab.beadText(&bs[1]))
	for _, want := range []string{"parent      Ship\nlabels      x\n\n", "closed ", "── NOTES ", "sig note"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if got := ansi.Strip(tab.beadText(&bs[0])); !strings.Contains(got, "init note") {
		t.Errorf("Initiative body missing:\n%s", got)
	}
}

func TestIdeateDrawerFetchesComments(t *testing.T) {
	stubCommonDir(t, t.TempDir())
	bs := []bd.Bead{
		{ID: "ini", Kind: contract.KindInitiative, Container: true, Status: "open", Title: "Ship", Priority: 1, CommentCount: 1, Created: epoch},
		{ID: "s", Kind: contract.KindSignal, Status: "open", Title: "A signal", Priority: 1, Parent: "ini", CommentCount: 1, Created: epoch},
	}
	m := sized(t, 100, 40)
	m, _ = send(t, m, loadedMsg{beads: bs, live: map[string]bool{}, sessions: map[string]session.Info{}})
	seedComments(t, "ini", 1, "initiative remark")
	seedComments(t, "s", 1, "signal remark")
	m, _ = send(t, m, runeKey("1"))
	seen := map[string]bool{}
	for i := 0; i < 6 && !(seen["initiative remark"] && seen["signal remark"]); i++ {
		m = press(t, m, runeKey("j"))
		m = press(t, m, runeKey("d"))
		got := ansi.Strip(m.View())
		for _, w := range []string{"initiative remark", "signal remark"} {
			if strings.Contains(got, w) {
				seen[w] = true
			}
		}
		m = press(t, m, runeKey("esc"))
	}
	if !seen["initiative remark"] || !seen["signal remark"] {
		t.Fatalf("Ideate drawer must show comments for the Initiative header and the Signal: %v", seen)
	}
}

func TestFocusDrawerShowsSectionsAndFetchesComments(t *testing.T) {
	stubCommonDir(t, t.TempDir())
	bs := focusFixture()
	for i := range bs {
		if bs[i].ID == "ini" {
			bs[i].CommentCount = 1
			bs[i].Notes = "some notes"
			bs[i].Description = "" // the fixture body would scroll the sections off the drawer
		}
	}
	m, _ := focusModel(t, 160, 42, bs, nil, map[string]bool{})
	seedComments(t, "ini", 1, "focus note")
	f := press(t, ideaFocus(t, m), runeKey("d"))
	got := ansi.Strip(f.View())
	for _, w := range []string{"── NOTES", "── COMMENTS (1)", "focus note"} {
		if !strings.Contains(got, w) {
			t.Errorf("Focus drawer lacks %q:\n%s", w, got)
		}
	}
}
