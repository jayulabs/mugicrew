package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/tui"
)

type sessionWorld struct {
	tty      bool
	res      launch.Result
	ran      int
	gotID    string
	gotIn    launch.Inputs
	attached []string
}

func (w *sessionWorld) seams() sessionLaunchIO {
	return sessionLaunchIO{
		IsTerminal: func() bool { return w.tty },
		Run: func(id string, in launch.Inputs) launch.Result {
			w.ran++
			w.gotID, w.gotIn = id, in
			return w.res
		},
		Attach: func(id string) error { w.attached = append(w.attached, id); return nil },
		Socket: func() (string, error) { return "/g/mugicrew/tmux.sock", nil },
	}
}

func (w *sessionWorld) run(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runSessionLaunch(w.seams(), args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestSessionLaunchOutcomes(t *testing.T) {
	for _, c := range []struct {
		name   string
		res    launch.Result
		detach bool
		want   string
		attach bool
	}{
		{"alive", launch.Result{Action: launch.Reattach}, false, "reattached", true},
		{"alive detach", launch.Result{Action: launch.Reattach}, true, "already running", false},
		{"exited", launch.Result{Action: launch.Resume, Outcome: launch.Outcome{Resume: true}}, false, "resumed", true},
		{"exited detach", launch.Result{Action: launch.Resume, Outcome: launch.Outcome{Resume: true}}, true, "resumed", false},
		{"fresh", launch.Result{Action: launch.Start}, false, "launched", true},
		{"fresh detach", launch.Result{Action: launch.Start}, true, "launched", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &sessionWorld{tty: !c.detach, res: c.res}
			args := []string{"mc-1"}
			if c.detach {
				args = append(args, "--detach")
			}
			code, out, errs := w.run(args...)
			if code != 0 || errs != "" || !strings.Contains(out, "mc-1: "+c.want+" ") {
				t.Fatalf("code %d out %q err %q", code, out, errs)
			}
			if got := len(w.attached) == 1; got != c.attach {
				t.Fatalf("attached %v, want %v", w.attached, c.attach)
			}
		})
	}
}

func TestSessionLaunchPublishOnly(t *testing.T) {
	res := launch.Result{Action: launch.Resume, Outcome: launch.Outcome{Resume: true, Published: true}}
	for _, detach := range []bool{false, true} {
		w := &sessionWorld{tty: !detach, res: res}
		args := []string{"mc-1"}
		if detach {
			args = append(args, "--detach")
		}
		code, out, errs := w.run(args...)
		if code != 0 || errs != "" || out != "mc-1: published; no session was started\n" || len(w.attached) != 0 {
			t.Fatalf("detach %v: code %d out %q err %q attached %v", detach, code, out, errs, w.attached)
		}
	}
	w := &sessionWorld{res: res}
	code, out, _ := w.run("--json", "--detach", "mc-1")
	var m map[string]string
	if err := json.Unmarshal([]byte(out), &m); err != nil || code != 0 {
		t.Fatal(code, err, out)
	}
	if len(m) != 2 || m["bead"] != "mc-1" || m["result"] != "published" {
		t.Fatalf("got %v", m)
	}
}

func TestSessionLaunchJSON(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Action: launch.Reattach}}
	code, out, _ := w.run("--json", "--detach", "mc-1")
	if code != 0 {
		t.Fatal(code)
	}
	var m map[string]string
	if err := json.Unmarshal([]byte(out), &m); err != nil {
		t.Fatal(err, out)
	}
	want := map[string]string{"bead": "mc-1", "result": "already running", "session": "mc-1", "socket": "/g/mugicrew/tmux.sock"}
	if len(m) != 4 || m["bead"] != want["bead"] || m["result"] != want["result"] || m["session"] != want["session"] || m["socket"] != want["socket"] {
		t.Fatalf("got %v", m)
	}
}

func TestSessionLaunchRefusals(t *testing.T) {
	blocker := bd.Bead{ID: "mc-2", Title: "the blocker"}
	for _, c := range []struct {
		name string
		res  launch.Result
		want string
	}{
		{"closed", launch.Result{Refusal: launch.RefuseClosed}, "is closed"},
		{"draft", launch.Result{Refusal: launch.RefuseDraft}, "Draft"},
		{"closing", launch.Result{Refusal: launch.RefuseClosing}, "closing"},
		{"stranded", launch.Result{Refusal: launch.RefuseStranded}, "stranded"},
		{"elsewhere", launch.Result{Refusal: launch.RefuseClaimedElsewhere, Holder: "bob"}, "claimed by bob"},
		{"afk", launch.Result{Refusal: launch.RefuseNotHITL}, "AFK bead with no session"},
		{"container", launch.Result{Refusal: launch.RefuseNotHITL, Outcome: launch.Outcome{Bead: bd.Bead{Kind: contract.KindChart, Container: true}}}, "container other than an Initiative head"},
		{"approval", launch.Result{Refusal: launch.RefuseNotHITL, Outcome: launch.Outcome{Bead: bd.Bead{Kind: contract.KindApproval}}}, "resolves AFK"},
		{"hold", launch.Result{Hold: &launch.Hold{Blocked: true, Blockers: []bd.Bead{blocker}}, Outcome: launch.Outcome{Refused: true}}, "blocked by mc-2 (the blocker)"},
		{"pause", launch.Result{Hold: &launch.Hold{PausedAncestor: "mc-9"}, Outcome: launch.Outcome{Refused: true}}, "pause from mc-9"},
		{"orphan", launch.Result{Outcome: launch.Outcome{Refused: true, Err: errors.New("busy"), Busy: &launch.Busy{Holder: launch.HolderOrphan, Path: "/wt/x", Branch: "b"}}}, "/wt/x"},
		{"live holder", launch.Result{Outcome: launch.Outcome{Err: errors.New("busy"), Busy: &launch.Busy{Holder: launch.HolderAFK, Bead: "mc-5", Path: "/wt/x", Branch: "b"}}}, "mc-5's AFK effort"},
		{"other holder", launch.Result{Outcome: launch.Outcome{Err: errors.New("busy"), Busy: &launch.Busy{Path: "/wt/x", Branch: "b"}}}, "another worktree /wt/x"},
		{"lock", launch.Result{Outcome: launch.Outcome{Refused: true, Err: fmt.Errorf("%w: /g/launch-mc-1.lock still held after 1m0s", launchlock.ErrBusy)}}, "a launch of this bead is still in progress: /g/launch-mc-1.lock still held after 1m0s"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := &sessionWorld{res: c.res}
			code, out, errs := w.run("mc-1", "--detach")
			if code != 1 || out != "" || !strings.Contains(errs, c.want) || len(w.attached) != 0 {
				t.Fatalf("code %d out %q err %q", code, out, errs)
			}
		})
	}
}

func TestSessionLaunchFlags(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Action: launch.Start}}
	if code, _, e := w.run("--allow-blocked", "--detach", "mc-1"); code != 0 || !w.gotIn.AllowHold || w.gotIn.DropOrphan {
		t.Fatalf("%d %q %+v", code, e, w.gotIn)
	}
	w = &sessionWorld{res: launch.Result{Action: launch.Start}}
	if code, _, e := w.run("mc-1", "--drop-orphan", "--detach"); code != 0 || w.gotIn.AllowHold || !w.gotIn.DropOrphan || w.gotID != "mc-1" {
		t.Fatalf("%d %q %+v", code, e, w.gotIn)
	}
}

func TestSessionLaunchNoTerminal(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Action: launch.Start}}
	code, _, errs := w.run("mc-1")
	if code != 1 || w.ran != 0 || !strings.Contains(errs, "--detach") {
		t.Fatalf("code %d ran %d err %q", code, w.ran, errs)
	}
}

func TestSessionLaunchUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"--detach"}, {"a", "b"}, {"--nope", "a"}} {
		w := &sessionWorld{tty: true}
		if code, _, errs := w.run(args...); code != 1 || w.ran != 0 || !strings.Contains(errs, "usage:") {
			t.Fatalf("%v: %d %q", args, code, errs)
		}
	}
}

func TestSessionLaunchRefusedInCrewSession(t *testing.T) {
	t.Setenv(eventlog.EffortEnv, "mc-x")
	w := &sessionWorld{tty: true}
	saved := sessionSeams
	t.Cleanup(func() { sessionSeams = saved })
	sessionSeams = w.seams()
	var out, errb bytes.Buffer
	if code := runSession([]string{"launch"}, &out, &errb); code != 1 || w.ran != 0 || !strings.Contains(errb.String(), "crewmate") {
		t.Fatalf("%d %q", code, errb.String())
	}
}

func TestSessionLaunchTwiceDetached(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Action: launch.Reattach}}
	for i := 0; i < 2; i++ {
		if code, out, _ := w.run("mc-1", "--detach"); code != 0 || !strings.Contains(out, "already running") {
			t.Fatalf("%d %q", code, out)
		}
	}
}

func TestSessionLaunchTakeoverFlag(t *testing.T) {
	w := &sessionWorld{}
	if code, _, _ := w.run("mc-1", "--detach", "--takeover"); code != 0 || !w.gotIn.Takeover {
		t.Fatalf("code %d in %+v", code, w.gotIn)
	}
	w = &sessionWorld{}
	w.run("mc-1", "--detach")
	if w.gotIn.Takeover {
		t.Fatal("takeover without the flag")
	}
}

func TestSessionLaunchUnaskedTakeoverNamesTheFlag(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Outcome: launch.Outcome{
		Refused: true, Takeover: &launch.TakeoverRefusal{Bead: "mc-1", Holder: "alice@desk", Reading: "no session on desk"},
		Err: errors.New("mc-1 is claimed by alice@desk (no session on desk) — press enter again to take over"),
	}}}
	code, _, errs := w.run("mc-1", "--detach")
	if code != 1 || strings.Contains(errs, "press enter") || !strings.Contains(errs, "--takeover") ||
		!strings.Contains(errs, "claimed by alice@desk") || !strings.HasSuffix(strings.TrimSpace(errs), "not launched") {
		t.Fatalf("code %d err %q", code, errs)
	}
}

func TestSessionLaunchDropOrphanAloneRefusesABlockedBead(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Hold: &launch.Hold{Blocked: true}, Outcome: launch.Outcome{Refused: true}}}
	code, out, errs := w.run("mc-1", "--drop-orphan", "--detach")
	if code != 1 || out != "" || !w.gotIn.DropOrphan || w.gotIn.AllowHold || !strings.Contains(errs, "--allow-blocked") {
		t.Fatalf("%d %q %q %+v", code, out, errs, w.gotIn)
	}
}

func TestSessionLaunchSocketFailureAfterLaunchStillSucceeds(t *testing.T) {
	w := &sessionWorld{res: launch.Result{Action: launch.Start}}
	x := w.seams()
	x.Socket = func() (string, error) { return "", errors.New("no server") }
	var out, errb bytes.Buffer
	if code := runSessionLaunch(x, []string{"mc-1", "--detach"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "launched") {
		t.Fatalf("%d %q %q", code, out.String(), errb.String())
	}
}

func stubSessionList(t *testing.T, rows []tui.SessionRow, err error) {
	t.Helper()
	o := sessionListRead
	t.Cleanup(func() { sessionListRead = o })
	sessionListRead = func() ([]tui.SessionRow, error) { return rows, err }
}

func listRows() []tui.SessionRow {
	t0 := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	return []tui.SessionRow{
		{Bead: bd.Bead{ID: "mc-a", Title: "Ask one", Kind: "build"}, Session: "mc_a_tmux", State: "needs approval", Waiting: true, Start: t0, Pane: "%714"},
		{Bead: bd.Bead{ID: "mc-b", Title: "Work one", Kind: "chart"}, State: "working", Start: t0.Add(time.Hour)},
	}
}

func runSessionArgs(args ...string) (int, string, string) {
	var out, errb bytes.Buffer
	code := runSession(args, &out, &errb)
	return code, out.String(), errb.String()
}

func TestSessionListText(t *testing.T) {
	stubSessionList(t, listRows(), nil)
	code, out, errs := runSessionArgs("list")
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 0 || errs != "" || len(lines) != 2 ||
		!strings.HasPrefix(lines[0], "mc-a · build · needs approval · ") || !strings.HasSuffix(lines[0], " · Ask one") ||
		!strings.HasPrefix(lines[1], "mc-b · chart · working · ") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}

func TestSessionListJSON(t *testing.T) {
	stubSessionList(t, listRows(), nil)
	code, out, _ := runSessionArgs("list", "--json")
	var got []map[string]any
	if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || len(got) != 2 {
		t.Fatalf("%d %q %v", code, out, err)
	}
	a := got[0]
	if a["bead"] != "mc-a" || a["title"] != "Ask one" || a["kind"] != "build" || a["session"] != "mc_a_tmux" ||
		a["state"] != "needs approval" || a["waiting"] != true || a["started"] != "2026-12-12T09:00:00Z" || got[1]["waiting"] != false ||
		a["pane"] != "%714" {
		t.Errorf("row %v", a)
	}
	if p, ok := got[1]["pane"]; !ok || p != "" {
		t.Errorf("row without a session: pane = %v (present %v), want \"\"", p, ok)
	}
}

func TestSessionListEmpty(t *testing.T) {
	stubSessionList(t, nil, nil)
	if code, out, errs := runSessionArgs("list"); code != 0 || out != "" || errs != "" {
		t.Errorf("text: %d %q %q", code, out, errs)
	}
	if code, out, _ := runSessionArgs("list", "--json"); code != 0 || strings.TrimSpace(out) != "[]" {
		t.Errorf("json: %d %q", code, out)
	}
}

func TestSessionListReadFailure(t *testing.T) {
	stubSessionList(t, listRows(), errors.New("tmux broke"))
	for _, args := range [][]string{{"list"}, {"list", "--json"}} {
		code, out, errs := runSessionArgs(args...)
		if code == 0 || out != "" || strings.Count(strings.TrimSpace(errs), "\n") != 0 || !strings.Contains(errs, "tmux broke") {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

func TestSessionListOpenToCrewmatesLaunchRefused(t *testing.T) {
	t.Setenv(eventlog.EffortEnv, "mc-x")
	stubSessionList(t, listRows(), nil)
	if code, _, _ := runSessionArgs("list"); code != 0 {
		t.Errorf("list refused for a crewmate: %d", code)
	}
	if code, _, errs := runSessionArgs("launch", "mc-a", "--detach"); code != 1 || !strings.Contains(errs, "crewmate") {
		t.Errorf("launch: %d %q", code, errs)
	}
}

func TestSessionUsageNamesSubcommands(t *testing.T) {
	for _, args := range [][]string{{}, {"nope"}} {
		code, _, errs := runSessionArgs(args...)
		if code != 1 || !strings.Contains(errs, "usage:") || !strings.Contains(errs, "launch") || !strings.Contains(errs, "list") || !strings.Contains(errs, "drop") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
}

func stubSessionDrop(t *testing.T, r launch.DropResult, err error) *[]string {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "") // a test run from inside a crew session is no crewmate's drop
	var calls []string
	o := sessionDropRun
	t.Cleanup(func() { sessionDropRun = o })
	sessionDropRun = func(id string) (launch.DropResult, error) { calls = append(calls, id); return r, err }
	return &calls
}

func TestSessionDropText(t *testing.T) {
	calls := stubSessionDrop(t, launch.DropResult{Dropped: true, Session: "mc-a"}, nil)
	code, out, errs := runSessionArgs("drop", "mc-a")
	if code != 0 || out != "mc-a: dropped mc-a's session\n" || errs != "" || len(*calls) != 1 || (*calls)[0] != "mc-a" {
		t.Fatalf("%d %q %q %v", code, out, errs, *calls)
	}
}

func TestSessionDropJSONIDEitherSide(t *testing.T) {
	for _, args := range [][]string{{"drop", "mc-a", "--json"}, {"drop", "--json", "mc-a"}} {
		stubSessionDrop(t, launch.DropResult{Dropped: true, Session: "mc-a"}, nil)
		code, out, errs := runSessionArgs(args...)
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || errs != "" ||
			got["bead"] != "mc-a" || got["result"] != "dropped" || got["session"] != "mc-a" {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

func TestSessionDropRefusals(t *testing.T) {
	for _, c := range []struct {
		r    launch.DropResult
		want string
	}{
		{launch.DropResult{Refusal: launch.DropNoSession}, "mc-a has no session — not dropped"},
		{launch.DropResult{Refusal: launch.DropClosing}, "mc-a's session is closing — not dropped"},
		{launch.DropResult{Refusal: launch.DropBeadMissing}, "mc-a not found — not dropped"},
		{launch.DropResult{Refusal: launch.DropLockBusy, LockFile: "/x/mc-a.lock"}, "mc-a's launch lock is held (/x/mc-a.lock) — not dropped"},
	} {
		stubSessionDrop(t, c.r, nil)
		code, out, errs := runSessionArgs("drop", "mc-a")
		if code != 1 || out != "" || strings.TrimSpace(errs) != c.want {
			t.Errorf("%q: %d %q %q", c.want, code, out, errs)
		}
	}
}

func TestSessionDropFollowUpError(t *testing.T) {
	stubSessionDrop(t, launch.DropResult{Dropped: true, Session: "mc-a", Step: "unclaim", StepErr: errors.New("bd down")}, nil)
	code, out, errs := runSessionArgs("drop", "mc-a")
	if code != 1 || out != "mc-a: dropped mc-a's session\n" || !strings.Contains(errs, "unclaim") || !strings.Contains(errs, "bd down") {
		t.Fatalf("%d %q %q", code, out, errs)
	}
}

func TestSessionDropFailures(t *testing.T) {
	stubSessionDrop(t, launch.DropResult{}, errors.New("read broke"))
	if code, out, errs := runSessionArgs("drop", "mc-a"); code != 1 || out != "" || !strings.Contains(errs, "read broke") {
		t.Errorf("read: %d %q %q", code, out, errs)
	}
	stubSessionDrop(t, launch.DropResult{DropErr: errors.New("kill failed")}, nil)
	if code, out, errs := runSessionArgs("drop", "mc-a"); code != 1 || out != "" || !strings.Contains(errs, "kill failed") || !strings.Contains(errs, "not dropped") {
		t.Errorf("kill: %d %q %q", code, out, errs)
	}
}

func TestSessionDropUsageAndCrewmate(t *testing.T) {
	calls := stubSessionDrop(t, launch.DropResult{Dropped: true}, nil)
	for _, args := range [][]string{{"drop"}, {"drop", "a", "b"}} {
		if code, _, errs := runSessionArgs(args...); code != 1 || !strings.Contains(errs, "usage:") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	t.Setenv(eventlog.EffortEnv, "mc-x")
	if code, _, errs := runSessionArgs("drop"); code != 1 || !strings.Contains(errs, "crewmate") || len(*calls) != 0 {
		t.Errorf("crewmate: %d %q", code, errs)
	}
	stubSessionList(t, nil, nil)
	if code, _, _ := runSessionArgs("list"); code != 0 {
		t.Errorf("list refused: %d", code)
	}
}

func stubSessionFinish(t *testing.T, r launch.FinishResult, err error) *[]string {
	t.Helper()
	t.Setenv(eventlog.EffortEnv, "")
	var calls []string
	o, od := sessionFinishRun, sessionDropRun
	t.Cleanup(func() { sessionFinishRun, sessionDropRun = o, od })
	sessionFinishRun = func(id string) (launch.FinishResult, error) { calls = append(calls, id); return r, err }
	sessionDropRun = func(id string) (launch.DropResult, error) { t.Error("finish dropped"); return launch.DropResult{}, nil }
	return &calls
}

func TestSessionFinishTextAndJSON(t *testing.T) {
	calls := stubSessionFinish(t, launch.FinishResult{Finished: true, Session: "mc-a"}, nil)
	code, out, errs := runSessionArgs("finish", "mc-a")
	if code != 0 || out != "mc-a: finishing mc-a's session\n" || errs != "" || len(*calls) != 1 {
		t.Fatalf("%d %q %q %v", code, out, errs, *calls)
	}
	for _, args := range [][]string{{"finish", "mc-a", "--json"}, {"finish", "--json", "mc-a"}} {
		code, out, errs := runSessionArgs(args...)
		var got map[string]any
		if err := json.Unmarshal([]byte(out), &got); err != nil || code != 0 || errs != "" ||
			got["bead"] != "mc-a" || got["result"] != "finishing" || got["session"] != "mc-a" {
			t.Errorf("%v: %d %q %q", args, code, out, errs)
		}
	}
}

func TestSessionFinishRefusals(t *testing.T) {
	for _, c := range []struct {
		r        launch.FinishResult
		want     string
		wantDrop bool
	}{
		{launch.FinishResult{Refusal: launch.FinishNoSession}, "mc-a has no session — not finished", true},
		{launch.FinishResult{Refusal: launch.FinishUnarmed}, "mc-a's session is not armed for Auto-exit — not finished", true},
		{launch.FinishResult{Refusal: launch.FinishDisarmed}, "not finished", true},
		{launch.FinishResult{Refusal: launch.FinishBeadMissing}, "mc-a not found — not finished", false},
		{launch.FinishResult{Refusal: launch.FinishLockBusy, LockFile: "/x/mc-a.lock"}, "mc-a's launch lock is held (/x/mc-a.lock) — not finished", false},
	} {
		stubSessionFinish(t, c.r, nil)
		code, out, errs := runSessionArgs("finish", "mc-a")
		if code != 1 || out != "" || !strings.Contains(errs, c.want) || strings.Contains(errs, "session drop mc-a") != c.wantDrop {
			t.Errorf("%q: %d %q %q", c.want, code, out, errs)
		}
	}
	stubSessionFinish(t, launch.FinishResult{}, errors.New("read broke"))
	if code, out, errs := runSessionArgs("finish", "mc-a"); code != 1 || out != "" || !strings.Contains(errs, "read broke") {
		t.Errorf("read: %d %q %q", code, out, errs)
	}
}

func TestSessionFinishUsageAndCrewmate(t *testing.T) {
	calls := stubSessionFinish(t, launch.FinishResult{Finished: true}, nil)
	for _, args := range [][]string{{"finish"}, {"finish", "a", "b"}, {"finish", "--bogus", "a"}} {
		if code, _, errs := runSessionArgs(args...); code != 1 || !strings.Contains(errs, "usage:") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	t.Setenv(eventlog.EffortEnv, "mc-x")
	if code, _, errs := runSessionArgs("finish"); code != 1 || !strings.Contains(errs, "crewmate") || len(*calls) != 0 {
		t.Errorf("crewmate: %d %q", code, errs)
	}
}
