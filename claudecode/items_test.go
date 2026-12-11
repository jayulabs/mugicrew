package claudecode

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestItemParser(t *testing.T) {
	lines := []string{
		`{"type":"user","timestamp":"2026-10-15T08:44:00Z","origin":{"kind":"human"},"message":{"content":"the launch prompt"}}`,
		`{"type":"user","isMeta":true,"message":{"content":"meta"}}`,
		`{"type":"user","message":{"content":"<local-command-stdout>x</local-command-stdout>"}}`,
		`{"type":"assistant","message":{"content":[{"type":"thinking","thinking":""},{"type":"text","text":" hi \n"},{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls\nwc"}},{"type":"tool_use","id":"t2","name":"X","input":{"a":1}}]}}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"out\n"},{"type":"tool_result","tool_use_id":"t2","is_error":true,"content":[{"type":"text","text":"bad"}]}]}}`,
		`{"type":"user","message":{"content":[{"type":"text","text":"[Request interrupted by user]"},{"type":"text","text":"ignored"}]}}`,
		`{"type":"user","origin":{"kind":"human"},"message":{"content":"second human turn"}}`,
		`{"type":"assistant","isApiErrorMessage":true,"message":{"content":[{"type":"text","text":"429"}]}}`,
		`{"type":"cost-state"}`,
		`not json`,
	}
	var p ItemParser
	got := p.Write([]byte(strings.Join(lines, "\n") + "\n{\"type\":\"user\",\"mess"))
	got = append(got, p.Write([]byte(`age":{"content":"torn"},"origin":{"kind":"human"}}`+"\n"))...)
	var kinds []string
	for _, it := range got {
		kinds = append(kinds, it.Kind)
	}
	want := "prompt text tool tool result result interrupt human apierr human"
	if strings.Join(kinds, " ") != want {
		t.Fatalf("kinds = %v, want %s", kinds, want)
	}
	if got[0].Text != "the launch prompt" || got[1].Text != "hi" || got[2].Full != "ls\nwc" || got[3].Full != `{"a":1}` {
		t.Errorf("bodies wrong: %+v", got[:4])
	}
	if got[4].IsErr || got[4].ID != "t1" || !got[5].IsErr || got[5].Text != "bad" || got[9].Text != "torn" {
		t.Errorf("results wrong: %+v", got[4:])
	}
}

func TestItemsFindsTranscriptUnderConfigDir(t *testing.T) {
	writeTranscript(t, "other", "")
	if _, ok := Items("abc"); ok {
		t.Fatal("missing transcript reported found")
	}
	writeTranscript(t, "abc", `{"type":"user","origin":{"kind":"human"},"message":{"content":"p"}}`) // no trailing newline
	if got, ok := Items("abc"); !ok || len(got) != 1 {
		t.Errorf("Items = %v, %v", got, ok)
	}
}

// writeSessions puts each id's transcript body in one fresh config dir.
func writeSessions(t *testing.T, bodies map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	os.MkdirAll(filepath.Join(dir, "projects", "p"), 0o755)
	for id, b := range bodies {
		os.WriteFile(filepath.Join(dir, "projects", "p", id+".jsonl"), []byte(b), 0o644)
	}
}

func uline(uuid, text string) string {
	return `{"type":"user","uuid":"` + uuid + `","origin":{"kind":"human"},"message":{"content":"` + text + `"}}` + "\n"
}

func cont(to string) string {
	return `{"type":"cost-state"}` + "\n" + `{"type":"continued-in","continuedInSessionId":"` + to + `"}` + "\n"
}

func kindsOf(its []Item) string {
	var k []string
	for _, it := range its {
		k = append(k, it.Kind)
	}
	return strings.Join(k, " ")
}

func TestItemsFollowsContinuedIn(t *testing.T) {
	writeSessions(t, map[string]string{
		"src": uline("u1", "go") + uline("u2", "one") + cont("dst"),
		"dst": uline("u1", "go") + uline("u2", "one") + uline("u3", "two"),
	})
	got, ok := Items("src")
	if !ok || kindsOf(got) != "prompt human continued human" || got[2].Text != "dst" || got[3].Text != "two" {
		t.Errorf("items = %+v, %v", got, ok)
	}
}

func TestItemsFollowsChainAndStopsAtCycle(t *testing.T) {
	writeSessions(t, map[string]string{
		"a": uline("u1", "go") + cont("b"),
		"b": uline("u2", "x") + cont("c"),
		"c": uline("u3", "y") + cont("a"), // back to a: stops, no marker
	})
	got, _ := Items("a")
	if kindsOf(got) != "prompt continued human continued human" {
		t.Errorf("chain = %s", kindsOf(got))
	}
}

func TestItemsMissingDestinationEndsWithMarker(t *testing.T) {
	writeSessions(t, map[string]string{"a": uline("u1", "go") + cont("gone")})
	got, ok := Items("a")
	if !ok || kindsOf(got) != "prompt continued" {
		t.Errorf("items = %s, %v", kindsOf(got), ok)
	}
}

func TestTailFollowOfACycleEndsOnItsOwn(t *testing.T) {
	writeSessions(t, map[string]string{
		"a": uline("u1", "go") + cont("b"),
		"b": uline("u2", "x") + cont("a"),
	})
	tl := NewTail("a")
	tl.Poll()
	if !tl.Ended() {
		t.Error("A→B→A follow does not end")
	}
}

func TestItemParserHumanInput(t *testing.T) {
	pr := `{"type":"user","timestamp":"2026-11-18T03:18:46.460Z","origin":{"kind":"human"},"message":{"content":"launch"}}`
	tests := []struct {
		name, line, kind, text string
		at                     string // want TS, UTC RFC3339Nano; empty = no item
	}{
		{"A string", `{"type":"user","timestamp":"2026-11-18T05:56:09.680Z","origin":{"kind":"human"},"promptSource":"queued","message":{"role":"user","content":"yes"}}`, "human", "yes", "2026-11-18T05:56:09.68Z"},
		{"A block array", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","origin":{"kind":"human"},"message":{"content":[{"type":"text","text":"look"},{"type":"image"}]}}`, "human", "look", "2026-11-18T05:56:09Z"},
		{"A skill command", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","origin":{"kind":"human"},"message":{"content":"<command-message>loop</command-message><command-name>/loop</command-name>"}}`, "human", "<command-message>loop</command-message><command-name>/loop</command-name>", "2026-11-18T05:56:09Z"},
		{"A sentAtMs wins", `{"type":"user","timestamp":"2026-11-18T05:57:22Z","sentAtMs":1763445000000,"origin":{"kind":"human"},"message":{"content":"queued"}}`, "human", "queued", "2025-11-18T05:50:00Z"},
		{"B mid-turn", `{"type":"attachment","timestamp":"2026-11-29T09:27:50.558Z","attachment":{"type":"queued_command","prompt":"pause once the current beads are closed","origin":{"kind":"human"},"humanTurn":true}}`, "human", "pause once the current beads are closed", "2026-11-29T09:27:50.558Z"},
		{"C approve", `{"type":"user","timestamp":"2026-12-04T22:38:22.075Z","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"x"}]},"permissionDecision":{"decision":"accept","source":"user_temporary","grantScope":"once"}}`, "decision", "approved", "2026-12-04T22:38:22.075Z"},
		{"C permanent", `{"type":"user","timestamp":"2026-12-04T22:38:22Z","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"x"}]},"permissionDecision":{"decision":"accept","source":"user_permanent"}}`, "decision", "approved", "2026-12-04T22:38:22Z"},
		{"C reject", `{"type":"user","timestamp":"2026-12-04T22:38:22Z","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"x","is_error":true}]},"permissionDecision":{"decision":"reject","source":"user_reject"}}`, "decision", "denied", "2026-12-04T22:38:22Z"},
		{"D interrupt", `{"type":"user","timestamp":"2026-12-04T22:40:00Z","message":{"content":[{"type":"text","text":"[Request interrupted by user for tool use]"}]}}`, "interrupt", "[Request interrupted by user for tool use]", "2026-12-04T22:40:00Z"},

		{"compaction summary", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","isCompactSummary":true,"origin":{"kind":"human"},"message":{"content":"This session is being continued"}}`, "", "", ""},
		{"compaction summary, no origin", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","isCompactSummary":true,"message":{"content":"This session is being continued"}}`, "", "", ""},
		{"isMeta", `{"type":"user","isMeta":true,"origin":{"kind":"human"},"message":{"content":"meta"}}`, "", "", ""},
		{"sdk prompt", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","promptSource":"sdk","turnOrigin":"sdk","message":{"content":"You are a crewmate"}}`, "", "", ""},
		{"config decision", `{"type":"user","timestamp":"2026-12-04T22:38:22Z","message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"x"}]},"permissionDecision":{"decision":"reject","source":"config","reasonCode":"safetyCheck"}}`, "result", "x", "2026-12-04T22:38:22Z"},
		{"task notification", `{"type":"attachment","timestamp":"2026-11-29T09:27:50Z","attachment":{"type":"queued_command","prompt":"<task-notification>","origin":{"kind":"task-notification"}}}`, "", "", ""},
		{"peer queued_command", `{"type":"attachment","timestamp":"2026-11-29T09:27:50Z","attachment":{"type":"queued_command","prompt":"hi","origin":{"kind":"peer"}}}`, "", "", ""},
		{"unmarked command-name", `{"type":"user","timestamp":"2026-11-18T05:56:09Z","message":{"content":"<command-name>/clear</command-name>"}}`, "", "", ""},
		{"sidechain prompt", `{"type":"user","isSidechain":true,"timestamp":"2026-11-18T05:56:09Z","origin":{"kind":"human"},"message":{"content":"sub"}}`, "", "", ""},
		{"sidechain decision", `{"type":"user","isSidechain":true,"timestamp":"2026-12-04T22:38:22Z","message":{"content":[{"type":"text","text":"x"}]},"permissionDecision":{"source":"user_temporary"}}`, "", "", ""},
		{"other attachment", `{"type":"attachment","timestamp":"2026-11-29T09:27:50Z","attachment":{"type":"todo_reminder","origin":{"kind":"human"}}}`, "", "", ""},
	}
	for _, tc := range tests {
		var p ItemParser
		p.Write([]byte(pr + "\n")) // the launch prompt, excluded from the human's own input
		got := p.Write([]byte(tc.line + "\n"))
		var kinds []string
		for _, it := range got {
			kinds = append(kinds, it.Kind)
		}
		last := Item{}
		if len(got) > 0 {
			last = got[len(got)-1]
		}
		if tc.at == "" {
			if len(got) != 0 {
				t.Errorf("%s: items = %v, want none", tc.name, kinds)
			}
			continue
		}
		if last.Kind != tc.kind || last.Text != tc.text || last.TS.UTC().Format(time.RFC3339Nano) != tc.at {
			t.Errorf("%s: last = %s %q at %s, want %s %q at %s", tc.name, last.Kind, last.Text, last.TS.UTC().Format(time.RFC3339Nano), tc.kind, tc.text, tc.at)
		}
	}
}

func TestItemParserLaunchPromptStaysExcluded(t *testing.T) {
	var p ItemParser
	got := p.Write([]byte(`{"type":"user","timestamp":"2026-11-18T03:18:46Z","sentAtMs":1763445000000,"origin":{"kind":"human"},"message":{"content":"launch"}}` + "\n"))
	if len(got) != 1 || got[0].Kind != "prompt" {
		t.Fatalf("launch = %+v", got)
	}
}

// Times separates the human's own moments from the transcript's activity; the launch
// prompt, tool results and meta lines are never the human, and a missing file is not ok.
func TestTimes(t *testing.T) {
	writeSessions(t, map[string]string{"s": strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-09T09:00:00Z","origin":{"kind":"human"},"message":{"content":"launch prompt"}}`,
		`{"type":"assistant","timestamp":"2026-12-09T09:00:05Z","message":{"content":[{"type":"text","text":"hi"}]}}`,
		`{"type":"user","timestamp":"2026-12-09T09:10:00Z","sentAtMs":1796807399000,"origin":{"kind":"human"},"message":{"content":"typed"}}`,
		`{"type":"user","isMeta":true,"timestamp":"2026-12-09T09:10:01Z","message":{"content":"hook"}}`,
		`{"type":"user","timestamp":"2026-12-09T09:11:00Z","permissionDecision":{"source":"user_temporary"},"message":{"content":[{"type":"tool_result","tool_use_id":"t","content":"ok"}]}}`,
		`{"type":"cost-state"}`,
	}, "\n") + "\n"})
	human, activity, ok := Times("s")
	if !ok || len(activity) != 5 {
		t.Fatalf("ok=%v activity=%v, want 5 timestamped lines", ok, activity)
	}
	want := []time.Time{time.UnixMilli(1796807399000), time.Date(2026, 12, 9, 9, 11, 0, 0, time.UTC)}
	if len(human) != 2 || !human[0].Equal(want[0]) || !human[1].Equal(want[1]) {
		t.Errorf("human = %v, want %v", human, want)
	}
	if _, _, ok := Times("nope"); ok {
		t.Error("missing transcript reported found")
	}
}

// Times is the session's own lines: a handoff destination's later lines, and lines a
// destination repeats, are not its activity.
func TestTimesStopAtHandoffAndCountRepeatsOnce(t *testing.T) {
	writeSessions(t, map[string]string{
		"s": `{"type":"assistant","uuid":"a","timestamp":"2026-12-09T09:00:00Z","message":{"content":[{"type":"text","text":"x"}]}}` + "\n" +
			`{"type":"continued-in","continuedInSessionId":"d"}` + "\n",
		"d": `{"type":"assistant","uuid":"a","timestamp":"2026-12-09T09:00:00Z","message":{"content":[{"type":"text","text":"x"}]}}` + "\n" +
			`{"type":"assistant","uuid":"b","timestamp":"2026-12-09T20:00:00Z","message":{"content":[{"type":"text","text":"y"}]}}` + "\n",
	})
	_, activity, ok := Times("s")
	if !ok || len(activity) != 1 {
		t.Fatalf("ok=%v activity=%v, want only s's own line", ok, activity)
	}
	// a repeated uuid inside one Items follow is counted once
	var p ItemParser
	line := `{"type":"assistant","uuid":"a","timestamp":"2026-12-09T09:00:00Z","message":{"content":[{"type":"text","text":"x"}]}}` + "\n"
	p.Write([]byte(line))
	p.Write([]byte(line))
	if len(p.activity) != 1 {
		t.Errorf("activity = %v, want a repeated uuid once", p.activity)
	}
}
