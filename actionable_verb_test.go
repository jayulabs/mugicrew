package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/tui"
)

func stubActionable(t *testing.T, rep tui.Report, err error) {
	t.Helper()
	o := actionableRead
	t.Cleanup(func() { actionableRead = o })
	actionableRead = func() (tui.Report, error) { return rep, err }
}

func emptyReport() tui.Report {
	return tui.Report{Actor: "me", Ideate: []tui.IdeaRow{}, Defog: []tui.Row{}, Execute: []tui.ExecRow{}, MergeRequests: []tui.MRRow{}}
}

func TestActionableJSONHasEveryKeyAndNoNullArrays(t *testing.T) {
	stubActionable(t, emptyReport(), nil)
	var buf bytes.Buffer
	if err := runActionable([]string{"--json"}, &buf); err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(buf.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"actor", "land_strategy", "land_error", "ideate", "defog", "execute", "merge_requests"} {
		if _, ok := got[k]; !ok {
			t.Errorf("--json lacks %q: %s", k, buf.String())
		}
	}
	for _, k := range []string{"ideate", "defog", "execute", "merge_requests"} {
		if a, ok := got[k].([]any); !ok || len(a) != 0 {
			t.Errorf("%s = %v, want []", k, got[k])
		}
	}
}

func TestActionableTextHasHeaderAndThreeSections(t *testing.T) {
	rep := emptyReport()
	sess, rel := "mc-x", "member"
	rep.Execute = []tui.ExecRow{{Row: tui.Row{ID: "x", Title: "do it", Kind: "approval", Band: "waiting", State: "your turn", Session: &sess,
		Container: &tui.Ref{ID: "cp", Title: "the cp", Kind: "checkpoint"}}, Relation: &rel}}
	stubActionable(t, rep, nil)
	var buf bytes.Buffer
	if err := runActionable(nil, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.HasPrefix(out, "actor: me\n") {
		t.Errorf("no header line: %q", out)
	}
	i, j, k := strings.Index(out, "Ideate"), strings.Index(out, "Defog"), strings.Index(out, "Execute")
	if i < 0 || j < i || k < j {
		t.Errorf("sections out of order: %q", out)
	}
	for _, want := range []string{"waiting", "your turn", "x  do it", "mc-x", "cp", "member"} {
		if !strings.Contains(out, want) {
			t.Errorf("text lacks %q: %q", want, out)
		}
	}
	if strings.Contains(out, "Merge Requests") {
		t.Errorf("a Merge Requests section before its Build: %q", out)
	}
}

func TestActionableRefusesATabFilterAndPrintsNothingOnAFailedRead(t *testing.T) {
	stubActionable(t, emptyReport(), nil)
	var buf bytes.Buffer
	if err := runActionable([]string{"execute"}, &buf); err == nil || !strings.HasPrefix(err.Error(), "usage:") {
		t.Errorf("a tab filter = %v, want a usage error", err)
	}
	stubActionable(t, tui.Report{}, errors.New("tmux boom"))
	if err := runActionable([]string{"--json"}, &buf); err == nil || !strings.Contains(err.Error(), "tmux boom") {
		t.Errorf("a failed read = %v, want its error", err)
	}
	if buf.Len() != 0 {
		t.Errorf("stdout = %q, want nothing", buf.String())
	}
}

func TestActionableTextMergeRequestsSectionOnlyWhereTheTabsShowOne(t *testing.T) {
	run := func(rep tui.Report) string {
		stubActionable(t, rep, nil)
		var buf bytes.Buffer
		if err := runActionable(nil, &buf); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	for _, name := range []string{"local", "push"} {
		rep := emptyReport()
		rep.LandStrategy = &name
		if out := run(rep); strings.Contains(out, "Merge Requests") {
			t.Errorf("%s prints a Merge Requests section:\n%s", name, out)
		}
	}
	msg := "bad land strategy"
	rep := emptyReport()
	rep.LandError = &msg
	if out := run(rep); !strings.Contains(out, "Merge Requests") || !strings.Contains(out, msg) {
		t.Errorf("unusable strategy prints no error line:\n%s", out)
	}
	gl, mr, st, due, failing := "gitlab", "!12", "closing out", 2, 1
	rep = emptyReport()
	rep.LandStrategy = &gl
	rep.MergeRequests = []tui.MRRow{{ID: "w", Title: "watch", Kind: "mr-watch", MR: &mr, Status: &st, Due: &due, Failing: &failing,
		Container: &tui.Ref{ID: "cp", Title: "the cp", Kind: "checkpoint"}}}
	if out := run(rep); !strings.Contains(out, "Merge Requests (1)") || !strings.Contains(out, "!12") || !strings.Contains(out, "closing out · 2 due · 1 failing") {
		t.Errorf("gitlab rows missing:\n%s", out)
	}
}

func TestActionableTextListsIdeateRowsInOrder(t *testing.T) {
	rep := emptyReport()
	d := true
	rep.Ideate = []tui.IdeaRow{
		{Row: tui.Row{ID: "i1", Title: "init", Kind: "initiative", Band: "waiting", State: "your turn"}, Drained: &d},
		{Row: tui.Row{ID: "s1", Title: "sig", Kind: "signal", Band: "ready", State: "ready", Container: &tui.Ref{ID: "i2", Title: "other", Kind: "initiative"}}},
	}
	stubActionable(t, rep, nil)
	var buf bytes.Buffer
	if err := runActionable(nil, &buf); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if a, b := strings.Index(out, "i1  init"), strings.Index(out, "s1  sig"); a < 0 || b < a {
		t.Errorf("ideate rows out of band order: %q", out)
	}
	if !strings.Contains(out, "Ideate (2)") {
		t.Errorf("no count: %q", out)
	}
}
