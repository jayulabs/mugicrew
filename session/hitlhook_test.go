package session

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/eventlog/eventlogtest"
)

// The edge rules (ADR 0099 §4 as amended by ADR 0447 §1, Spec D1): the hook event and the current
// bit give the new bit; bad JSON and unknown events leave it as it is.
func TestWaitEdge(t *testing.T) {
	for _, tc := range []struct {
		event     string
		cur, want Waiting
	}{
		{`{"hook_event_name":"Stop"}`, NotWaiting, WaitTurn},
		{`{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`, NotWaiting, NotWaiting},
		{`{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`, WaitTurn, NotWaiting},
		{`{"hook_event_name":"Stop","session_crons":[{"id":"c1"}]}`, NotWaiting, NotWaiting},
		{`{"hook_event_name":"Stop","session_crons":[{"id":"c1"}]}`, WaitAsk, NotWaiting}, // a stale ask is cleared
		{`{"hook_event_name":"Stop","background_tasks":[],"session_crons":[]}`, NotWaiting, WaitTurn},
		{`{"hook_event_name":"StopFailure","background_tasks":[{"id":"b1"}]}`, NotWaiting, WaitTurn},
		{`{"hook_event_name":"StopFailure"}`, WaitAsk, WaitTurn},
		{`{"hook_event_name":"PermissionRequest"}`, NotWaiting, WaitAsk},
		{`{"hook_event_name":"PermissionRequest","agent_id":"sub-1"}`, WaitTurn, WaitAsk},
		{`{"hook_event_name":"Notification","notification_type":"elicitation_dialog"}`, NotWaiting, WaitAsk},
		{`{"hook_event_name":"Notification","notification_type":"elicitation_url_dialog"}`, NotWaiting, WaitAsk},
		{`{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, WaitTurn, WaitTurn},
		{`{"hook_event_name":"Notification","notification_type":"permission_prompt"}`, NotWaiting, NotWaiting},
		{`{"hook_event_name":"UserPromptSubmit"}`, WaitTurn, NotWaiting},
		{`{"hook_event_name":"UserPromptSubmit"}`, WaitAsk, NotWaiting},
		{`{"hook_event_name":"PostToolUse"}`, WaitAsk, NotWaiting},
		{`{"hook_event_name":"PostToolUseFailure"}`, WaitAsk, NotWaiting},
		{`{"hook_event_name":"PostToolUse"}`, WaitTurn, WaitTurn},
		{`{"hook_event_name":"PostToolUseFailure"}`, WaitTurn, WaitTurn},
		{`{"hook_event_name":"SubagentStop"}`, WaitTurn, WaitTurn},
		{`{"hook_event_name":"SubagentStop"}`, NotWaiting, NotWaiting},
		{`{"hook_event_name":"PreToolUse"}`, WaitAsk, WaitAsk},
		{`not json`, WaitTurn, WaitTurn},
	} {
		if got := waitEdge([]byte(tc.event), tc.cur, func() time.Duration { return 5 * time.Minute }); got != tc.want {
			t.Errorf("waitEdge(%s, %q) = %q, want %q", tc.event, tc.cur, got, tc.want)
		}
	}
}

// With background_grace at zero (off) a Stop with pending work sets turn again
// (ADR 0099 §4 restored), and the setting is read only on a Stop with pending work.
func TestWaitEdgeGraceOffAndRead(t *testing.T) {
	off := func() time.Duration { return 0 }
	for _, ev := range []string{
		`{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`,
		`{"hook_event_name":"Stop","session_crons":[{"id":"c1"}]}`,
	} {
		if got := waitEdge([]byte(ev), NotWaiting, off); got != WaitTurn {
			t.Errorf("waitEdge(%s, off) = %q, want turn", ev, got)
		}
	}
	never := func() time.Duration { t.Error("setting read"); return time.Minute }
	for _, ev := range []string{
		`{"hook_event_name":"Stop"}`, `{"hook_event_name":"StopFailure","background_tasks":[{"id":"b1"}]}`,
		`{"hook_event_name":"UserPromptSubmit"}`, `{"hook_event_name":"PermissionRequest"}`, `not json`,
	} {
		waitEdge([]byte(ev), WaitTurn, never)
	}
}

// The @grace edges (ADR 0447 §2): a Stop with pending work records now plus the
// setting, read only then; a zero setting, a clean Stop, a StopFailure and a
// reply unset; an ask, a tool run, anything else and bad JSON keep.
func TestGraceEdge(t *testing.T) {
	const keep, unset = -1, 0
	const g = 5 * time.Minute
	for _, tc := range []struct {
		name, event string
		setting     time.Duration
		want        time.Duration
		read        bool
	}{
		{"pending task", `{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`, g, g, true},
		{"pending cron", `{"hook_event_name":"Stop","session_crons":[{"id":"c1"}]}`, g, g, true},
		{"pending, period zero", `{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`, 0, unset, true},
		{"nothing pending", `{"hook_event_name":"Stop","background_tasks":[],"session_crons":[]}`, g, unset, false},
		{"bare Stop", `{"hook_event_name":"Stop"}`, g, unset, false},
		{"StopFailure", `{"hook_event_name":"StopFailure","background_tasks":[{"id":"b1"}]}`, g, unset, false},
		{"reply", `{"hook_event_name":"UserPromptSubmit"}`, g, unset, false},
		{"permission", `{"hook_event_name":"PermissionRequest"}`, g, keep, false},
		{"elicitation", `{"hook_event_name":"Notification","notification_type":"elicitation_dialog"}`, g, keep, false},
		{"elicitation url", `{"hook_event_name":"Notification","notification_type":"elicitation_url_dialog"}`, g, keep, false},
		{"tool run", `{"hook_event_name":"PostToolUse"}`, g, keep, false},
		{"tool run failure", `{"hook_event_name":"PostToolUseFailure"}`, g, keep, false},
		{"subagent stop", `{"hook_event_name":"SubagentStop"}`, g, keep, false},
		{"bad JSON", `not json`, g, keep, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := false
			got := time.Duration(keep)
			d, ok := graceEdge([]byte(tc.event), func() time.Duration { read = true; return tc.setting })
			if ok {
				got = d
			}
			if got != tc.want || read != tc.read {
				t.Errorf("graceEdge = %v (change %v, read %v), want %v (read %v)", d, ok, read, tc.want, tc.read)
			}
		})
	}
}

// The Auto-exit edges (Spec D2, ADR 0111): a Stop showing the closing
// phrase with no background work arms for the setting read from the event's cwd;
// every other hooked edge disarms; bad JSON and unhooked events keep.
func TestAutoExitEdge(t *testing.T) {
	const line = `"last_assistant_message":"done.\n━━━\n✅ **The work for this session is finished.** You may close this chat.\n━━━"`
	const (
		keep   = -1
		disarm = 0
	)
	for _, tc := range []struct {
		name, event string
		setting     time.Duration
		want        time.Duration
	}{
		{"closing-line Stop arms", `{"hook_event_name":"Stop","cwd":"/wt",` + line + `}`, 90 * time.Second, 90 * time.Second},
		{"empty arrays still arm", `{"hook_event_name":"Stop","cwd":"/wt","background_tasks":[],"session_crons":[],` + line + `}`, time.Minute, time.Minute},
		{"background task pending", `{"hook_event_name":"Stop","cwd":"/wt","background_tasks":[{"id":"b1"}],` + line + `}`, time.Minute, disarm},
		{"session cron pending", `{"hook_event_name":"Stop","cwd":"/wt","session_crons":[{"id":"c1"}],` + line + `}`, time.Minute, disarm},
		{"off never arms", `{"hook_event_name":"Stop","cwd":"/wt",` + line + `}`, 0, disarm},
		{"Stop without the line", `{"hook_event_name":"Stop","cwd":"/wt","last_assistant_message":"Want me to go on?"}`, time.Minute, disarm},
		{"StopFailure with the line", `{"hook_event_name":"StopFailure","cwd":"/wt",` + line + `}`, time.Minute, disarm},
		{"reply", `{"hook_event_name":"UserPromptSubmit"}`, time.Minute, disarm},
		{"permission", `{"hook_event_name":"PermissionRequest"}`, time.Minute, disarm},
		{"elicitation", `{"hook_event_name":"Notification","notification_type":"elicitation_dialog"}`, time.Minute, disarm},
		{"elicitation url", `{"hook_event_name":"Notification","notification_type":"elicitation_url_dialog"}`, time.Minute, disarm},
		{"tool run", `{"hook_event_name":"PostToolUse"}`, time.Minute, disarm},
		{"tool run failure", `{"hook_event_name":"PostToolUseFailure"}`, time.Minute, disarm},
		{"idle notification keeps", `{"hook_event_name":"Notification","notification_type":"idle_prompt"}`, time.Minute, keep},
		{"bad JSON keeps", `not json`, time.Minute, keep},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := time.Duration(keep)
			d, ok := autoExitEdge([]byte(tc.event), func() time.Duration { return tc.setting })
			if ok {
				got = d
			}
			if got != tc.want {
				t.Errorf("autoExitEdge = %v (change %v), want %v", d, ok, tc.want)
			}
		})
	}
}

// hitl-run exports the pane's address (socket, pane id) to the agent when it runs
// in a tmux pane, and nothing when TMUX or TMUX_PANE is absent (Spec D3).
func TestHitlRunExportsPane(t *testing.T) {
	origRun := runAgent
	defer func() { runAgent = origRun }()
	stubDrafts(t, nil, "g")
	for _, tc := range []struct {
		name, tmux, pane, want string
	}{
		{"in a pane", "/r/.git/mugicrew/tmux.sock,4242,0", "%7", "/r/.git/mugicrew/tmux.sock,%7"},
		{"no TMUX", "", "%7", ""},
		{"no TMUX_PANE", "/s,1,0", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			eventlogtest.Capture(t)
			for k, v := range map[string]string{"TMUX": tc.tmux, "TMUX_PANE": tc.pane, paneVar: "/stale,%1"} {
				t.Setenv(k, v)
				if v == "" {
					os.Unsetenv(k)
				}
			}
			got, seen := "", false
			runAgent = func([]string, <-chan struct{}) error {
				got, seen = os.LookupEnv(paneVar)
				return exec.Command("false").Run()
			}
			HitlRun([]string{"--bead=g", argvArg(t, "claude")}, meter(t))
			if got != tc.want || seen != (tc.want != "") {
				t.Errorf("agent %s = %q (set %v), want %q", paneVar, got, seen, tc.want)
			}
		})
	}
}

// hitl-hook against real tmux on a throwaway -f /dev/null server: each event sets
// or clears @waiting on the pane's session, and Sessions() reads it back.
func TestHitlHookRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	origSock := socket
	socket = func() (string, error) { return sock, nil }
	t.Cleanup(func() { socket = origSock; tmuxCmd(sock, "kill-server").Run() })
	pane, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-w", "-P", "-F", "#{pane_id}",
		";", "set-option", "-t", "=mc-w:", "@bead", "mc-w").CombinedOutput()
	if err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, pane)
	}
	t.Setenv(paneVar, sock+","+strings.TrimSpace(string(pane)))
	for _, step := range []struct {
		event string
		want  Waiting
	}{
		{"Stop", WaitTurn},
		{"PostToolUse", WaitTurn},
		{"UserPromptSubmit", NotWaiting},
		{"PermissionRequest", WaitAsk},
		{"PostToolUseFailure", NotWaiting},
	} {
		HitlHook(strings.NewReader(`{"hook_event_name":"`+step.event+`"}`), noAutoExit, noGrace)
		s, err := Sessions()
		if err != nil {
			t.Fatal(err)
		}
		if got := s["mc-w"].Waiting; got != step.want {
			t.Fatalf("after %s: waiting = %q, want %q", step.event, got, step.want)
		}
	}
}

// noAutoExit is an auto_exit setting that is never read.
func noAutoExit(string) time.Duration { panic("setting read") }

// noGrace is a background_grace setting that is never read.
func noGrace(string) time.Duration { panic("setting read") }

// hitl-hook against real tmux: a Stop with pending work leaves @waiting unset and
// records @grace from the setting read for the pane's socket; a reply unsets @grace;
// a StopFailure sets turn and unsets it; an ask keeps it.
func TestHitlHookGraceRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	origSock := socket
	socket = func() (string, error) { return sock, nil }
	t.Cleanup(func() { socket = origSock; tmuxCmd(sock, "kill-server").Run() })
	pane, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-g", "-P", "-F", "#{pane_id}",
		";", "set-option", "-t", "=mc-g:", "@bead", "mc-g").CombinedOutput()
	if err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, pane)
	}
	t.Setenv(paneVar, sock+","+strings.TrimSpace(string(pane)))
	opt := func(name string) string {
		out, err := tmuxCmd(sock, "show-options", "-v", "-t", "=mc-g:", name).Output()
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(out))
	}
	var readSock string
	grace := func(s string) time.Duration { readSock = s; return time.Hour }
	hook := func(ev string) { HitlHook(strings.NewReader(ev), noAutoExit, grace) }

	before := time.Now()
	hook(`{"hook_event_name":"Stop","background_tasks":[{"id":"b1"}]}`)
	if readSock != sock {
		t.Errorf("setting read for socket %q, want the pane's %q", readSock, sock)
	}
	s, err := Sessions()
	if err != nil {
		t.Fatal(err)
	}
	if got := s["mc-g"].Waiting; got != NotWaiting {
		t.Errorf("waiting after a Stop with pending work = %q, want unset", got)
	}
	n, _ := strconv.ParseInt(opt("@grace"), 10, 64)
	if dl := time.Unix(n, 0); dl.Before(before.Add(time.Hour).Truncate(time.Second)) || dl.After(time.Now().Add(time.Hour)) {
		t.Fatalf("@grace = %q, want about now+1h", opt("@grace"))
	}
	hook(`{"hook_event_name":"PermissionRequest"}`)
	hook(`{"hook_event_name":"PostToolUse"}`)
	if opt("@grace") == "" {
		t.Error("@grace dropped by an ask or a tool run, want kept")
	}
	hook(`{"hook_event_name":"UserPromptSubmit"}`)
	if got := opt("@grace"); got != "" {
		t.Errorf("@grace after a reply = %q, want unset", got)
	}
	hook(`{"hook_event_name":"Stop","session_crons":[{"id":"c1"}]}`)
	hook(`{"hook_event_name":"StopFailure","background_tasks":[{"id":"b1"}]}`)
	if got := opt("@grace"); got != "" {
		t.Errorf("@grace after a StopFailure = %q, want unset", got)
	}
	if s, _ := Sessions(); s["mc-g"].Waiting != WaitTurn {
		t.Errorf("waiting after a StopFailure = %q, want turn", s["mc-g"].Waiting)
	}
}

// hitl-hook against real tmux: a closing-line Stop writes a deadline of now plus
// the setting to @autofinish, a reply unsets it, and Sessions() reads both.
// The setting is stubbed (time.Hour): this proves the socket reaches it, not that the
// armed @autofinish equals a real Workspace value (main's autoExitAt tests cover that).
func TestHitlHookAutoExitRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	origSock := socket
	socket = func() (string, error) { return sock, nil }
	t.Cleanup(func() { socket = origSock; tmuxCmd(sock, "kill-server").Run() })
	pane, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-x", "-P", "-F", "#{pane_id}",
		";", "set-option", "-t", "=mc-x:", "@bead", "mc-x").CombinedOutput()
	if err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, pane)
	}
	t.Setenv(paneVar, sock+","+strings.TrimSpace(string(pane)))
	deadline := func() time.Time {
		s, err := Sessions()
		if err != nil {
			t.Fatal(err)
		}
		return s["mc-x"].AutoExit
	}
	before := time.Now()
	var readSock string
	HitlHook(strings.NewReader(`{"hook_event_name":"Stop","cwd":"/nonexistent","last_assistant_message":"**The work for this session is finished.**"}`),
		func(s string) time.Duration { readSock = s; return time.Hour }, noGrace)
	if readSock != sock {
		t.Errorf("setting read for socket %q, want the pane's %q", readSock, sock)
	}
	if got := deadline(); got.Before(before.Add(time.Hour).Truncate(time.Second)) || got.After(time.Now().Add(time.Hour)) {
		t.Fatalf("armed deadline = %v, want about now+1h", got)
	}
	HitlHook(strings.NewReader(`{"hook_event_name":"UserPromptSubmit"}`), noAutoExit, noGrace)
	if got := deadline(); !got.IsZero() {
		t.Errorf("deadline after a reply = %v, want disarmed", got)
	}
}

// Finish against real tmux (Spec FR 2, FR 8): an armed session's @autofinish moves
// to now and Finish reports armed; an unarmed one is left unset and reports not.
func TestFinishRealTmux(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux not on PATH")
	}
	sock := filepath.Join(t.TempDir(), "s.sock")
	origSock := socket
	socket = func() (string, error) { return sock, nil }
	t.Cleanup(func() { socket = origSock; tmuxCmd(sock, "kill-server").Run() })
	if out, err := tmuxCmd(sock, "-f", "/dev/null", "new-session", "-d", "-s", "mc-x",
		";", "new-session", "-d", "-s", "mc-y").CombinedOutput(); err != nil {
		t.Fatalf("tmux new-session: %v: %s", err, out)
	}
	opt := func(s string) string {
		out, _ := tmuxCmd(sock, "display-message", "-p", "-t", "="+s+":", "#{@autofinish}").Output()
		return strings.TrimSpace(string(out))
	}
	tmuxCmd(sock, "set-option", "-t", "=mc-x:", "@autofinish", "1999999999").Run()
	before := time.Now().Unix()
	if armed, err := Finish(bd.Bead{ID: "mc-x"}); err != nil || !armed {
		t.Fatalf("Finish(armed) = %v, %v; want true, nil", armed, err)
	}
	if n, _ := strconv.ParseInt(opt("mc-x"), 10, 64); n < before || n > time.Now().Unix() {
		t.Errorf("@autofinish = %q, want about now", opt("mc-x"))
	}
	if armed, err := Finish(bd.Bead{ID: "mc-y"}); err != nil || armed {
		t.Errorf("Finish(unarmed) = %v, %v; want false, nil", armed, err)
	}
	if got := opt("mc-y"); got != "" {
		t.Errorf("unarmed @autofinish = %q after Finish, want unset", got)
	}
}

func TestCalledByAgent(t *testing.T) {
	for _, tc := range []struct {
		effort, pane string
		want         bool
	}{{"", "", false}, {"mc-x", "", true}, {"", "/s,%1", true}, {"mc-x", "/s,%1", true}} {
		t.Setenv(eventlog.EffortEnv, tc.effort)
		t.Setenv(paneVar, tc.pane)
		if got := CalledByAgent(); got != tc.want {
			t.Errorf("effort %q pane %q: %v, want %v", tc.effort, tc.pane, got, tc.want)
		}
	}
}
