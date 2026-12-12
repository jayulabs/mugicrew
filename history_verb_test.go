package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/history"
)

func TestRunHistoryUsage(t *testing.T) {
	for _, argv := range [][]string{nil, {"nope"}, {"bound", "x"}} {
		var w, e bytes.Buffer
		if got := runHistory(argv, &w, &e); got != 1 || !strings.Contains(e.String(), historyUsage) {
			t.Errorf("runHistory(%v) = %d, %q", argv, got, e.String())
		}
	}
}

func TestRunHistoryReportsEachOutcome(t *testing.T) {
	gittest.InScratchRepo(t) // the verb resolves the repo root and common dir; the nix sandbox has no checkout
	orig := historyBound
	t.Cleanup(func() { historyBound = orig })
	for _, tc := range []struct {
		name   string
		out    history.Outcome
		err    error
		code   int
		stdout string
		stderr string
	}{
		{"bounded", history.Bounded, nil, 0, "Bounded", ""},
		{"held", history.Held, nil, 0, "skipped", ""},
		{"refused", history.Refused, &history.Refusal{Reason: "no backup remote"}, 1, "", "no backup remote"},
		{"failed", history.Failed, errAsText("history: push: boom"), 1, "", "boom"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			historyBound = func(string, string, string, string) (history.Outcome, error) { return tc.out, tc.err }
			var w, e bytes.Buffer
			if got := runHistory([]string{"bound"}, &w, &e); got != tc.code || !strings.Contains(w.String(), tc.stdout) || !strings.Contains(e.String(), tc.stderr) {
				t.Errorf("code %d stdout %q stderr %q", got, w.String(), e.String())
			}
		})
	}
}

type errAsText string

func (e errAsText) Error() string { return string(e) }

func undoRig(t *testing.T, cs []git.MainlineCommit, beads ...bd.Bead) *bdtest.Fake {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "")
	t.Setenv("MUGICREW_PANE", "")
	f := bdtest.New(t, beads...)
	origM, origB, origS, origF := undoMainline, undoBeads, undoShow, undoFile
	t.Cleanup(func() { undoMainline, undoBeads, undoShow, undoFile = origM, origB, origS, origF })
	undoMainline = func() ([]git.MainlineCommit, error) { return cs, nil }
	return f
}

func TestHistoryUndoFilesRollback(t *testing.T) {
	cp := bd.Bead{ID: "cp-a", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "Alpha"}
	cs := []git.MainlineCommit{{SHA: "1", Kind: "checkpoint", Lands: "cp-a"}}
	for _, tc := range []struct {
		name  string
		argv  []string
		title string
	}{
		{"default title", []string{"undo", "cp-a", "--evidence", "it broke"}, "Roll back Alpha"},
		{"flags first", []string{"undo", "--evidence", "it broke", "--title", "Mine", "cp-a"}, "Mine"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := undoRig(t, cs, cp)
			var w, e bytes.Buffer
			if got := runHistory(tc.argv, &w, &e); got != 0 {
				t.Fatalf("exit %d: %s", got, e.String())
			}
			rbs := f.CreatedByRun()
			if len(rbs) != 1 || rbs[0].Kind != contract.KindRollback || rbs[0].Title != tc.title || !slices.Contains(rbs[0].Related, "cp-a") {
				t.Fatalf("filed %+v", rbs)
			}
			if want := "filed Rollback " + rbs[0].ID + " of cp-a\n"; w.String() != want {
				t.Errorf("stdout %q, want %q", w.String(), want)
			}
		})
	}
}

func TestHistoryUndoCopiesContextAndRepoStamp(t *testing.T) {
	cp := bd.Bead{ID: "cp-a", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "Alpha", Labels: []string{"context:web", "repo:/r/web"}}
	f := undoRig(t, []git.MainlineCommit{{SHA: "1", Kind: "checkpoint", Lands: "cp-a"}}, cp)
	var w, e bytes.Buffer
	if got := runHistory([]string{"undo", "cp-a", "--evidence", "x"}, &w, &e); got != 0 {
		t.Fatalf("exit %d: %s", got, e.String())
	}
	rb := f.CreatedByRun()[0]
	if bd.ContextOf(rb) != "web" || bd.RepoStampOf(rb) != bd.RepoStampOf(cp) {
		t.Errorf("stamp: context %q repo %q, want web / %q", bd.ContextOf(rb), bd.RepoStampOf(rb), bd.RepoStampOf(cp))
	}
}

func TestHistoryUndoRefusalsFileNothing(t *testing.T) {
	beads := []bd.Bead{
		{ID: "cp-a", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "Alpha"},
		{ID: "cp-p", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "P"},
		{ID: "cp-r", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "R"},
		{ID: "cp-f", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "F"},
		{ID: "rb", Kind: contract.KindRollback, Status: "open", Related: []string{"cp-p"}},
		{ID: "rbf", Kind: contract.KindRollback, Status: "closed", CloseReason: bd.FixForwardCloseReason("cp-new"), Related: []string{"cp-f"}},
	}
	cs := []git.MainlineCommit{
		{SHA: "9", Reverts: "cp-r"},
		{SHA: "8", Kind: "checkpoint", Lands: "cp-r"},
		{SHA: "7", Kind: "checkpoint", Lands: "cp-p"},
		{SHA: "6", Kind: "checkpoint", Lands: "cp-f"},
		{SHA: "5", Kind: "chart", Lands: "ch"},
		{SHA: "4", Kind: "spec", Lands: "sp"},
	}
	for _, tc := range []struct{ id, want string }{
		{"cp-a", "nothing to roll back"},
		{"ch", "a Chart land can't be rolled back"},
		{"sp", "a Spec anchor can't be rolled back"},
		{"cp-p", "rollback pending"},
		{"cp-r", "already rolled back"},
		{"cp-f", "already fixed forward"},
	} {
		t.Run(tc.id, func(t *testing.T) {
			f := undoRig(t, cs, beads...)
			var w, e bytes.Buffer
			if got := runHistory([]string{"undo", tc.id, "--evidence", "x"}, &w, &e); got != 1 || !strings.Contains(e.String(), tc.want) || w.Len() != 0 {
				t.Errorf("exit %d stdout %q stderr %q, want %q", got, w.String(), e.String(), tc.want)
			}
			if n := len(f.CreatedByRun()); n != 0 {
				t.Errorf("a refusal filed %d beads", n)
			}
		})
	}
	// a revert commit is no land: its bead id is not found as a land either, so the shared
	// table's revert case is pinned by TestRollbackRefusalTable in history.
}

func TestHistoryUndoNeedsEvidenceAndAnId(t *testing.T) {
	cp := bd.Bead{ID: "cp-a", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "Alpha"}
	cs := []git.MainlineCommit{{SHA: "1", Kind: "checkpoint", Lands: "cp-a"}}
	for _, argv := range [][]string{
		{"undo", "cp-a"},
		{"undo", "cp-a", "--evidence", "  "},
		{"undo", "--evidence", "x"},
		{"undo", "cp-a", "cp-b", "--evidence", "x"},
		{"undo", "cp-a", "--evidence", "x", "--nope"},
	} {
		f := undoRig(t, cs, cp)
		var w, e bytes.Buffer
		if got := runHistory(argv, &w, &e); got != 1 || e.Len() == 0 || w.Len() != 0 || len(f.CreatedByRun()) != 0 {
			t.Errorf("%v: exit %d stdout %q stderr %q filed %d", argv, got, w.String(), e.String(), len(f.CreatedByRun()))
		}
	}
}

func TestHistoryUndoRefusesACrewmate(t *testing.T) {
	cp := bd.Bead{ID: "cp-a", Kind: contract.KindCheckpoint, Container: true, Status: "closed", Title: "Alpha"}
	f := undoRig(t, []git.MainlineCommit{{SHA: "1", Kind: "checkpoint", Lands: "cp-a"}}, cp)
	t.Setenv(eventlog.EffortEnv, "eff-1")
	var w, e bytes.Buffer
	// no arguments at all: refused before they are read
	if got := runHistory([]string{"undo"}, &w, &e); got != 1 || !strings.Contains(e.String(), "a crewmate cannot file Rollbacks") || len(f.CreatedByRun()) != 0 {
		t.Errorf("exit %d stderr %q", got, e.String())
	}
}
