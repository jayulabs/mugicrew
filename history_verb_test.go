package main

import (
	"bytes"
	"strings"
	"testing"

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
