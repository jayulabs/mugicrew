package main

import (
	"bytes"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/graphsync"
)

func TestRunSyncTakesNoArguments(t *testing.T) {
	var out, errw bytes.Buffer
	if code := runSync([]string{"--now"}, &out, &errw); code != 1 || !strings.Contains(errw.String(), syncUsage) {
		t.Errorf("code %d, stderr %q", code, errw.String())
	}
}

func TestRunSyncExitCodesTellHoldsApart(t *testing.T) {
	orig := syncCycle
	defer func() { syncCycle = orig }()
	for class, want := range map[string]int{"conflict": 2, "skew": 3, "repair": 1, "transient": 1} {
		syncCycle = func(string, string) (graphsync.Outcome, graphsync.Result, error) {
			return graphsync.Failed, graphsync.Result{}, &graphsync.Error{Class: class, Err: errors.New("x")}
		}
		var out, errw bytes.Buffer
		if code := runSync(nil, &out, &errw); code != want || !strings.Contains(errw.String(), class) {
			t.Errorf("%s: exit %d want %d (%q)", class, code, want, errw.String())
		}
	}
}

func TestRunSyncOnARefusedGraphExits1WithReasonAndFix(t *testing.T) {
	orig := syncCycle
	defer func() { syncCycle = orig }()
	syncCycle = func(string, string) (graphsync.Outcome, graphsync.Result, error) {
		return graphsync.Refused, graphsync.Result{}, fmt.Errorf("%w (no location record); run `mugicrew remotes own` to own them from here", graphsync.ErrRefused)
	}
	var out, errw bytes.Buffer
	code := runSync(nil, &out, &errw)
	if code != 1 || out.Len() != 0 || strings.Count(errw.String(), "\n") != 1 ||
		!strings.Contains(errw.String(), "no location record") || !strings.Contains(errw.String(), "mugicrew remotes own") {
		t.Errorf("exit %d out %q err %q", code, out.String(), errw.String())
	}
}

func TestParseResolveFlags(t *testing.T) {
	for _, c := range []struct {
		argv []string
		list bool
		ok   bool
		want graphsync.Picks
	}{
		{[]string{"--conflicts"}, true, true, graphsync.Picks{}},
		{[]string{"--ours", "a", "b,c", "--theirs", "d"}, false, true, graphsync.Picks{Ours: []string{"a", "b", "c"}, Theirs: []string{"d"}}},
		{[]string{"--all-ours"}, false, true, graphsync.Picks{AllOurs: true}},
		{[]string{"--all-ours", "--all-theirs"}, false, false, graphsync.Picks{}},
		{[]string{"--all-theirs", "--ours", "a"}, false, false, graphsync.Picks{}},
		{[]string{"--conflicts", "--ours", "a"}, false, false, graphsync.Picks{}},
		{[]string{"a"}, false, false, graphsync.Picks{}},
		{[]string{"--bogus"}, false, false, graphsync.Picks{}},
	} {
		list, p, ok := parseResolve(c.argv)
		if ok != c.ok || (ok && (list != c.list || !reflect.DeepEqual(p, c.want))) {
			t.Errorf("%v: list %v ok %v picks %+v", c.argv, list, ok, p)
		}
	}
}

func TestRunSyncConflictsPrintsTheListing(t *testing.T) {
	orig := syncList
	defer func() { syncList = orig }()
	syncList = func(string) (*graphsync.Listing, error) {
		return &graphsync.Listing{Edits: []graphsync.Edit{{Bead: "rt-1"}}}, nil
	}
	var out, errw bytes.Buffer
	if code := runSync([]string{"--conflicts"}, &out, &errw); code != 0 || !strings.Contains(out.String(), "rt-1") {
		t.Errorf("%d %q %q", code, out.String(), errw.String())
	}
}

func TestRunSyncResolveExitCodes(t *testing.T) {
	orig := syncResolve
	defer func() { syncResolve = orig }()
	for name, c := range map[string]struct {
		out  graphsync.Outcome
		err  error
		want int
	}{
		"synced":    {graphsync.Synced, nil, 0},
		"refused":   {graphsync.Failed, &graphsync.ResolveRefused{Msg: "sync: nope"}, 2},
		"repair":    {graphsync.Failed, &graphsync.Error{Class: "repair", Err: errors.New("x")}, 1},
		"skew":      {graphsync.Failed, &graphsync.Error{Class: "skew", Err: errors.New("x")}, 3},
		"transient": {graphsync.Failed, errors.New("x"), 1},
		"held":      {graphsync.Held, nil, 1},
	} {
		syncResolve = func(string, string, graphsync.Picks) (graphsync.Outcome, graphsync.Result, error) {
			return c.out, graphsync.Result{}, c.err
		}
		var out, errw bytes.Buffer
		if code := runSync([]string{"--all-theirs"}, &out, &errw); code != c.want {
			t.Errorf("%s: exit %d want %d (%q %q)", name, code, c.want, out.String(), errw.String())
		}
	}
}

func TestRunSyncRenameExitCodesAndReport(t *testing.T) {
	orig := syncRename
	defer func() { syncRename = orig }()
	ren := &graphsync.Renamed{Old: "rt-1.1", New: "rt-1.3", Beads: [][2]string{{"rt-1.1", "rt-1.3"}}, Held: []string{"rt-9"}}
	for name, c := range map[string]struct {
		out  graphsync.Outcome
		err  error
		want int
		say  string
	}{
		"synced":   {graphsync.Synced, nil, 0, "renamed rt-1.1 to rt-1.3"},
		"refused":  {graphsync.Failed, &graphsync.ResolveRefused{Msg: "sync: not minted twice"}, 1, "not minted twice"},
		"conflict": {graphsync.Failed, &graphsync.Error{Class: "conflict", Err: errors.New("x")}, 2, "rename is kept"},
		"skew":     {graphsync.Failed, &graphsync.Error{Class: "skew", Err: errors.New("x")}, 3, "skew"},
		"stopped":  {graphsync.Failed, errors.New("bd exploded"), 1, "rt-1.1 again"},
	} {
		syncRename = func(_, _, id string) (graphsync.Outcome, graphsync.Result, *graphsync.Renamed, error) {
			if id != "rt-1.1" {
				t.Errorf("id %q", id)
			}
			return c.out, graphsync.Result{}, ren, c.err
		}
		var out, errw bytes.Buffer
		code := runSync([]string{"--rename", "rt-1.1"}, &out, &errw)
		if code != c.want || !strings.Contains(out.String()+errw.String(), c.say) {
			t.Errorf("%s: exit %d want %d (%q %q)", name, code, c.want, out.String(), errw.String())
		}
	}
	var out, errw bytes.Buffer
	for _, argv := range [][]string{{"--rename"}, {"--rename", "-x"}, {"--rename", "a", "b"}} {
		if code := runSync(argv, &out, &errw); code != 1 {
			t.Errorf("%v: %d", argv, code)
		}
	}
}
