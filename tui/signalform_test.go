package tui

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

func ctrlS() tea.KeyMsg  { return tea.KeyMsg{Type: tea.KeyCtrlS} }
func tabKey() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyTab} }

func editForm(t *testing.T) Model {
	t.Helper()
	return press(t, selectBead(t, formModel(t), "long"), runeKey("e"))
}

func view(m Model) string { return ansi.Strip(m.View()) }

func TestFormEnterAdvancesThenNewlines(t *testing.T) {
	m := pressN(t, formModel(t), "s")
	m = press(t, typeText(t, m, "T"), enter())
	if m.modals[0].sf.field != fieldPrio {
		t.Fatalf("enter on title: field %d", m.modals[0].sf.field)
	}
	m = press(t, m, enter())
	if m.modals[0].sf.field != fieldDesc {
		t.Fatalf("enter on priority: field %d", m.modals[0].sf.field)
	}
	m = press(t, typeText(t, m, "a"), enter())
	m = typeText(t, m, "b")
	if got := m.modals[0].sf.desc.Value(); got != "a\nb" {
		t.Errorf("description %q", got)
	}
}

func TestFormPriorityClampsAndIsNeverTyped(t *testing.T) {
	m := press(t, pressN(t, formModel(t), "s"), tabKey())
	for range 6 {
		m = press(t, m, runeKey("+"))
	}
	if p := m.modals[0].sf.prio; p != 0 {
		t.Errorf("clamp at P0: %d", p)
	}
	for range 6 {
		m = press(t, m, runeKey("-"))
	}
	m = press(t, m, runeKey("3"))
	if p := m.modals[0].sf.prio; p != 4 {
		t.Errorf("clamp at P4 / digit ignored: %d", p)
	}
}

// +/= step the priority field up and -/_ down, each clamped.
func TestFormPriorityAcceptsShiftedAndUnshiftedKeys(t *testing.T) {
	for _, c := range []struct {
		k    string
		want int
	}{{"+", 1}, {"=", 1}, {"-", 3}, {"_", 3}} {
		m := press(t, pressN(t, formModel(t), "s"), tabKey())
		m = press(t, m, runeKey(c.k))
		if p := m.modals[0].sf.prio; p != c.want {
			t.Errorf("%q: prio %d, want %d", c.k, p, c.want)
		}
	}
}

func TestFormEmptyTitleRefused(t *testing.T) {
	m := press(t, pressN(t, formModel(t), "s"), ctrlS())
	if len(m.modals) != 1 || !strings.Contains(view(m), "title required") || len(filedOf(t, contract.KindSignal)) != 0 {
		t.Errorf("modals %d:\n%s", len(m.modals), view(m))
	}
}

func TestFormCreateBornAtItsPriority(t *testing.T) {
	m := typeText(t, pressN(t, formModel(t), "s"), "Fix it")
	m = press(t, press(t, m, tabKey()), ctrlS()) // ctrl+s from the priority field
	got := filedOf(t, contract.KindSignal)
	if len(got) != 1 || got[0].Title != "Fix it" || got[0].Description != "" || got[0].Priority != defaultPrio || len(m.modals) != 0 || !strings.Contains(m.status, "filed Signal "+got[0].ID) {
		t.Fatalf("P2: filed %+v modals %d status %q", got, len(m.modals), m.status)
	}
	m = typeText(t, pressN(t, m, "s"), "Hi")
	m = press(t, press(t, m, tabKey()), runeKey("+"))
	m = press(t, m, ctrlS())
	got = filedOf(t, contract.KindSignal)
	if len(got) != 2 || got[1].Title != "Hi" || got[1].Priority != 1 {
		t.Errorf("filed %+v, want the second Signal born at P1", got)
	}
	if strings.Contains(m.status, "priority was not set") {
		t.Errorf("status %q", m.status)
	}
}

func TestFormCreateFailureKeepsForm(t *testing.T) {
	m := typeText(t, pressN(t, formModel(t), "s"), "T")
	graph(t).FailOn("Create", "*", errTest)
	m = press(t, m, ctrlS())
	if len(m.modals) != 1 || !strings.Contains(view(m), "boom") || m.modals[0].sf.title.text != "T" {
		t.Errorf("failed write lost the form:\n%s", view(m))
	}
}

func TestFormEditWritesOnlyChangedFields(t *testing.T) {
	t.Run("unchanged writes nothing", func(t *testing.T) {
		m := editForm(t)
		before := graph(t).Bead("long") // the first send mirrored the fixture
		m = press(t, m, ctrlS())
		if len(m.modals) != 0 || !reflect.DeepEqual(graph(t).Bead("long"), before) {
			t.Errorf("unchanged save: modals %d, bead %+v", len(m.modals), graph(t).Bead("long"))
		}
	})
	t.Run("title", func(t *testing.T) {
		m := press(t, typeText(t, editForm(t), "!"), ctrlS())
		b := graph(t).Bead("long")
		if b.Title != "Long description!" || b.Priority != 2 || len(m.modals) != 0 {
			t.Errorf("bead %q P%d, modals %d", b.Title, b.Priority, len(m.modals))
		}
	})
	t.Run("priority", func(t *testing.T) {
		m := press(t, editForm(t), tabKey())
		press(t, press(t, m, runeKey("-")), ctrlS())
		if b := graph(t).Bead("long"); b.Priority != 3 || b.Title != "Long description" {
			t.Errorf("bead %q P%d", b.Title, b.Priority)
		}
	})
	t.Run("all three in one write", func(t *testing.T) {
		m := typeText(t, editForm(t), "!")
		m = press(t, press(t, m, tabKey()), runeKey("+"))
		m = press(t, m, tabKey())
		m = typeText(t, m, "new body")
		press(t, m, ctrlS())
		if b := graph(t).Bead("long"); b.Title != "Long description!" || b.Priority != 1 || !strings.Contains(b.Description, "new body") {
			t.Errorf("bead %q P%d desc %q", b.Title, b.Priority, b.Description)
		}
	})
}

func TestFormEditClash(t *testing.T) {
	t.Run("a clash on an edited field refuses and writes nothing", func(t *testing.T) {
		m := editForm(t)
		graph(t).Mutate("long", func(b *bd.Bead) { b.Title = "Changed elsewhere" })
		m = press(t, typeText(t, m, "!"), ctrlS())
		if b := graph(t).Bead("long"); b.Title != "Changed elsewhere" || len(m.modals) != 1 || !strings.Contains(m.status, "title") || !strings.Contains(view(m), "title changed elsewhere") {
			t.Fatalf("clash saved: title %q modals %d status %q", b.Title, len(m.modals), m.status)
		}
	})
	t.Run("a clash on a field the human did not change still saves", func(t *testing.T) {
		m := editForm(t)
		graph(t).Mutate("long", func(b *bd.Bead) { b.Title = "Changed elsewhere" })
		press(t, press(t, press(t, m, tabKey()), runeKey("-")), ctrlS())
		if b := graph(t).Bead("long"); b.Priority != 3 || b.Title != "Changed elsewhere" {
			t.Errorf("bead %q P%d", b.Title, b.Priority)
		}
	})
}

// The form's re-read is inside the land lock (ADR 0438 §2), as jinbe's editShared's is: a
// line a land-locked writer added to the body before the form's write is not dropped.
func TestFormEditWritesUnderTheLandLockAndRereadsInsideIt(t *testing.T) {
	t.Run("a title edit keeps the line a land-locked writer added", func(t *testing.T) {
		m := editForm(t)
		graph(t).Mutate("long", func(b *bd.Bead) { b.Description += "\nRate limited: 5" }) // lands after the form opened
		m = press(t, typeText(t, m, "!"), ctrlS())
		if b := graph(t).Bead("long"); b.Title != "Long description!" || !strings.Contains(b.Description, "Rate limited: 5") || len(m.modals) != 0 {
			t.Errorf("title %q, the interleaved line kept %v, modals %d", b.Title, strings.Contains(b.Description, "Rate limited: 5"), len(m.modals))
		}
	})
	t.Run("a description edit over a body that gained a line is refused", func(t *testing.T) {
		m := editForm(t)
		graph(t).Mutate("long", func(b *bd.Bead) { b.Description += "\nRate limited: 6" })
		m = press(t, press(t, press(t, m, tabKey()), tabKey()), runeKey("x"))
		m = press(t, m, ctrlS())
		if b := graph(t).Bead("long"); !strings.Contains(b.Description, "Rate limited: 6") || strings.HasPrefix(b.Description, "x") || len(m.modals) != 1 || !strings.Contains(view(m), "description changed elsewhere") {
			t.Errorf("modals %d, line kept %v:\n%s", len(m.modals), strings.Contains(b.Description, "Rate limited: 6"), view(m))
		}
	})
}

// A land that holds the lock while the form waits: the form reads after the land's write, so
// the read is inside the lock.
func TestFormEditReadsAfterALandHoldingTheLockReleases(t *testing.T) {
	defer git.SetLandLockTimeout(5 * time.Second)()
	m := typeText(t, editForm(t), "!")
	held, release, held2 := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held2 <- bd.WithLandLock(func(bd.Serializer) error { close(held); <-release; return nil })
	}()
	<-held
	m, cmd := send(t, m, ctrlS())
	done := make(chan Model, 1)
	go func() { done <- settle(t, m, cmd) }()
	time.Sleep(150 * time.Millisecond) // the form is waiting on the lock
	graph(t).Mutate("long", func(b *bd.Bead) { b.Title = "Landed meanwhile" })
	close(release)
	if err := <-held2; err != nil {
		t.Fatal(err)
	}
	m = <-done
	if b := graph(t).Bead("long"); b.Title != "Landed meanwhile" || !strings.Contains(view(m), "title changed elsewhere") {
		t.Errorf("title %q, want the land's, and the form refusing:\n%s", b.Title, view(m))
	}
}

// Pressing edit during a land waits for the lock's timeout, then shows the error in the form
// and writes nothing.
func TestFormEditWaitsForTheLandLockThenShowsTheTimeoutInTheForm(t *testing.T) {
	defer git.SetLandLockTimeout(200 * time.Millisecond)()
	m := typeText(t, editForm(t), "!")
	before := graph(t).Bead("long")
	held, release, held2 := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		held2 <- bd.WithLandLock(func(bd.Serializer) error { close(held); <-release; return nil })
	}()
	<-held
	m = press(t, m, ctrlS())
	close(release)
	<-held2
	if len(m.modals) != 1 || !strings.Contains(view(m), "land lock") || !reflect.DeepEqual(graph(t).Bead("long"), before) {
		t.Errorf("modals %d, bead %+v:\n%s", len(m.modals), graph(t).Bead("long"), view(m))
	}
}

// A failed write changes none of the three fields, and the retry is not refused.
func TestFormEditFailureLeavesNothingAndTheRetrySaves(t *testing.T) {
	m := typeText(t, editForm(t), "!")
	m = press(t, press(t, m, tabKey()), runeKey("-")) // title and priority both edited
	graph(t).FailOn("SetFields", "long", errTest)
	m = press(t, m, ctrlS())
	if b := graph(t).Bead("long"); b.Title != "Long description" || b.Priority != 2 || len(m.modals) != 1 || !strings.Contains(view(m), "boom") {
		t.Fatalf("bead %q P%d modals %d:\n%s", b.Title, b.Priority, len(m.modals), view(m))
	}
	graph(t).Heal("SetFields", "long")
	m = press(t, m, ctrlS())
	if b := graph(t).Bead("long"); b.Title != "Long description!" || b.Priority != 3 || len(m.modals) != 0 {
		t.Errorf("retry: bead %q P%d modals %d status %q", b.Title, b.Priority, len(m.modals), m.status)
	}
}

func TestFormClosedBeadRefusesSave(t *testing.T) {
	m := typeText(t, editForm(t), "!")
	bs := slices.Clone(m.beads)
	for i := range bs {
		if bs[i].ID == "long" {
			bs[i].Status = "closed"
		}
	}
	m, _ = send(t, m, loadedMsg{beads: bs})
	before := graph(t).Bead("long") // as the mirror made it: closed
	m = press(t, m, ctrlS())
	if !reflect.DeepEqual(graph(t).Bead("long"), before) {
		t.Errorf("a closed bead was written: %+v", graph(t).Bead("long"))
	}
	if len(m.modals) != 1 || !strings.Contains(view(m), "was closed") {
		t.Errorf("no warning:\n%s", view(m))
	}
	if m = press(t, press(t, m, esc()), runeKey("y")); len(m.modals) != 0 { // esc is the way out
		t.Fatal("esc did not leave")
	}
}

func TestFormEscCleanClosesDirtyAsks(t *testing.T) {
	m := press(t, editForm(t), esc())
	if len(m.modals) != 0 {
		t.Fatal("clean form stayed")
	}
	m = press(t, typeText(t, editForm(t), "!"), esc())
	if len(m.modals) != 2 || !strings.Contains(view(m), "Discard changes?") {
		t.Fatalf("no discard dialog: %d", len(m.modals))
	}
	if n := pressN(t, m, "s"); len(n.modals) != 1 || n.modals[0].kind != form {
		t.Error("n did not return to the form")
	}
	if n := press(t, m, esc()); len(n.modals) != 1 {
		t.Error("esc did not return to the form")
	}
	for _, k := range []tea.KeyMsg{runeKey("y"), enter()} {
		if n := press(t, m, k); len(n.modals) != 0 {
			t.Errorf("%s did not discard", k)
		}
	}
	// a new form is clean only while empty at P2
	m = press(t, press(t, pressN(t, formModel(t), "s"), tabKey()), runeKey("+"))
	if m = press(t, m, esc()); len(m.modals) != 2 {
		t.Error("changed priority closed at once")
	}
}

func TestFormCapturesKeys(t *testing.T) {
	m := pressN(t, formModel(t), "s")
	for _, k := range []tea.KeyMsg{runeKey("1"), runeKey("5"), runeKey("q"), tabKey(), runeKey("o"), runeKey("h"), runeKey("l")} {
		next, cmd := send(t, m, k)
		if next.tab != m.tab || cmd != nil || len(next.modals) != 1 {
			t.Errorf("%s reached the shell", k)
		}
	}
	if got := typeText(t, m, "q15").modals[0].sf.title.text; got != "q15" {
		t.Errorf("title %q", got)
	}
}

func TestFormFitsSmallTerminals(t *testing.T) {
	for _, sz := range [][2]int{{40, 12}, {80, 24}, {200, 60}} {
		m := sized(t, sz[0], sz[1]).push(editSignalForm(bd.Bead{ID: "b", Title: strings.Repeat("t", 100), Description: strings.Repeat("line\n", 30)}))
		ls := lines(m.View())
		if len(ls) != sz[1] {
			t.Errorf("%v: %d lines", sz, len(ls))
		}
		for _, l := range ls {
			if lipgloss.Width(l) > sz[0] {
				t.Errorf("%v: %q too wide", sz, l)
			}
		}
		if !strings.Contains(view(m), "ctrl+s") {
			t.Errorf("%v: hints cut:\n%s", sz, view(m))
		}
	}
}

func TestFormTabDescriptionIsCleanAndNeverRewritten(t *testing.T) {
	b := bd.Bead{ID: "sig", Title: "A signal", Priority: 2, Status: "open", Description: "go\nfunc f() {\n\treturn\n}\n"}
	base := formModel(t)
	graph(t).Seed(b)
	open := func() Model { return base.push(editSignalForm(b)) }
	if m := press(t, open(), esc()); len(m.modals) != 0 {
		t.Fatalf("untouched form asked to discard: %d modals", len(m.modals))
	}
	m := press(t, typeText(t, open(), "!"), ctrlS())
	if got := graph(t).Bead("sig"); got.Title != "A signal!" || got.Description != b.Description || len(m.modals) != 0 {
		t.Errorf("bead %q desc %q, want the description as it was", got.Title, got.Description)
	}
}

func ctrlO() tea.KeyMsg { return tea.KeyMsg{Type: tea.KeyCtrlO} }

func TestFormCtrlOOpensEditorInEveryField(t *testing.T) {
	for _, m := range []Model{pressN(t, formModel(t), "s"), editForm(t)} {
		for range 3 {
			if _, cmd := send(t, m, ctrlO()); cmd == nil {
				t.Errorf("field %d: no command", m.modals[0].sf.field)
			}
			m = press(t, m, tabKey())
		}
	}
	if !strings.Contains(view(pressN(t, formModel(t), "s")), "ctrl+o $EDITOR") {
		t.Error("hint line lacks ctrl+o $EDITOR")
	}
}

func TestFormEditorDone(t *testing.T) {
	m := editForm(t)
	before := graph(t).Bead("long")
	f := m.modals[0].sf
	done := func(m Model, text string, err error) Model {
		m, _ = send(t, m, editorDoneMsg{id: f.id, noun: f.noun, text: text, err: err})
		return m
	}
	orig := f.desc.Value()
	if got := done(m, orig+"\n", nil); got.modals[0].sf.dirty() {
		t.Error("no-change round trip is dirty")
	}
	got := done(m, "rewritten\n", nil)
	if sf := got.modals[0].sf; sf.desc.Value() != "rewritten\n" || !sf.dirty() || !reflect.DeepEqual(graph(t).Bead("long"), before) {
		t.Errorf("desc %q dirty %v bead %+v", sf.desc.Value(), sf.dirty(), graph(t).Bead("long"))
	}
	if n := press(t, got, esc()); len(n.modals) != 2 || !strings.Contains(view(n), "Discard changes?") {
		t.Error("esc did not ask")
	}
	if e := done(done(m, "x", nil), "", nil).modals[0].sf; e.desc.Value() != "" || !e.dirty() {
		t.Errorf("empty result: %q", e.desc.Value())
	}
	bad := done(m, "ignored", errors.New("exit status 1"))
	if bad.modals[0].sf.desc.Value() != orig || !strings.Contains(view(bad), "exit status 1") {
		t.Errorf("error case: %q", bad.modals[0].sf.desc.Value())
	}
	// dropped when the form is gone or another one is up
	gone := done(press(t, m, esc()), "late", nil)
	if len(gone.modals) != 0 || !strings.Contains(gone.status, "editor") {
		t.Errorf("late message: modals %d status %q", len(gone.modals), gone.status)
	}
	other := pressN(t, formModel(t), "s")
	if o, _ := send(t, other, editorDoneMsg{id: f.id, noun: f.noun, text: "late"}); o.modals[0].sf.desc.Value() != "" {
		t.Error("message reached a different form")
	}
}

func TestEditorCmd(t *testing.T) {
	cases := []struct{ visual, editor, want string }{
		{"v", "e", "v"}, {"", "e", "e"}, {"", "", "vi"}, {"code --wait", "e", "code --wait"},
	}
	for _, c := range cases {
		t.Setenv("VISUAL", c.visual)
		t.Setenv("EDITOR", c.editor)
		want := []string{"sh", "-c", c.want + ` "$1"`, "sh", "/tmp/x.md"}
		if got := editorCmd("/tmp/x.md").Args; !slices.Equal(got, want) {
			t.Errorf("VISUAL=%q EDITOR=%q: %q", c.visual, c.editor, got)
		}
	}
}
