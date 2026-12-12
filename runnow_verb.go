package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/runnow"
	"jayulabs.org/mugicrew/tui"
)

const runNowUsage = "usage: mugicrew run-now <bead> [--allow-blocked] [--allow-behind] [--json]"

// The run-now verb's seams, vars so tests swap them: the shared run-now's I/O (the TUI's
// wiring), the bead read, the crewmate map (the hidden run host's) and the context.
var (
	runNowIO   = tui.RunNowIO
	runNowShow = bd.Show
	runNowCrew = func() map[string]contract.Crewmate { return runCrew() }
	runNowCtx  = func() contract.Ctx { return newCtx() }
)

// runNowReport is the verb's --json object.
type runNowReport struct {
	Bead   string `json:"bead"`
	Result string `json:"result"`
	Effort string `json:"effort"`
	Output string `json:"output"`
}

// runRunNow is `mugicrew run-now <bead> [--allow-blocked] [--allow-behind] [--json]`: the
// TUI's enter on an AFK row through the shared claim and host spawn. It decides force per
// cause from a fresh non-forced verdict: --allow-blocked answers only a blocked refusal and
// --allow-behind only a behind-mainline one. It takes no launch lock; the claim's
// compare-and-swap guards it. It returns once the host is spawned.
func runRunNow(argv []string, stdout, stderr io.Writer) int {
	if refuseCrewmate("run-now", "run beads", "run", stderr) { // before the arguments are read
		return 1
	}
	fs := flag.NewFlagSet("run-now", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	allowBlocked := fs.Bool("allow-blocked", false, "")
	allowBehind := fs.Bool("allow-behind", false, "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil {
		fmt.Fprintln(stderr, runNowUsage)
		return 1
	}
	inheritGraph()
	b, err := runNowShow(id)
	if err != nil {
		fmt.Fprintf(stderr, "%s: run-now: %v — not run\n", id, err)
		return 1
	}
	if b.Kind == contract.KindInitiative {
		fmt.Fprintln(stderr, runnow.InitiativeRefusal(b.ID))
		return 1
	}
	rio := runNowIO()
	var verdict loop.Verdict
	hint := rio.Hint
	rio.Hint = func(b bd.Bead, v loop.Verdict) string { verdict = v; return hint(b, v) }
	crews, ctx := runNowCrew(), runNowCtx()
	res := runnow.Run(rio, ctx, b, crews, false)
	if !res.Claimed() && (verdict.Cause == loop.CauseBlocked || verdict.Cause == loop.CauseBehindMainline) {
		// A forced judge waives both legs, so each flag is checked against its own cause here.
		switch {
		case verdict.Cause == loop.CauseBehindMainline && !*allowBehind:
			fmt.Fprintf(stderr, "%s — pass --allow-behind to run it on the stale base\n", res.Status)
			return 1
		case verdict.Cause == loop.CauseBlocked && !*allowBlocked:
			fmt.Fprintf(stderr, "%s is blocked by %s — pass --allow-blocked to run it ahead of them\n", id, holderList(verdict.Holders))
			return 1
		case verdict.Cause == loop.CauseBlocked && !*allowBehind && b.Kind == contract.KindBuild:
			// Blocked is judged before behind-mainline: with only --allow-blocked, the behind leg is still unanswered.
			behind, err := loop.BehindMainlineBy(b, rio.NewView(runnow.MemoEfforts(bd.EffortRefsAcross)))
			if err != nil {
				fmt.Fprintf(stderr, "%s: run-now: %v — not run\n", id, err)
				return 1
			}
			if len(behind) > 0 {
				fmt.Fprintf(stderr, "%s runs behind mainline (%s landed after the cut) — pass --allow-behind to run it on the stale base\n", id, holderList(behind))
				return 1
			}
		}
		res = runnow.Run(rio, ctx, b, crews, true)
	}
	if !res.Claimed() {
		fmt.Fprintln(stderr, res.Status)
		return 1
	}
	cmd, out, err := runnow.SpawnHost(rio, res.Effort)
	if err != nil {
		fmt.Fprintf(stderr, "run %s failed to start: %v\n", id, err)
		return 1
	}
	if cmd != nil && cmd.Process != nil {
		cmd.Process.Release() // the host is detached and outlives this verb; nothing Waits on it
	}
	if *asJSON {
		j, _ := json.Marshal(runNowReport{Bead: id, Result: "running", Effort: res.Effort.ID, Output: out})
		fmt.Fprintln(stdout, string(j))
	} else {
		fmt.Fprintf(stdout, "%s: running, output %s\n", id, out)
	}
	return 0
}

// holderList is the holders as "<id> (<title>)", comma-separated.
func holderList(hs []loop.Holder) string {
	s := make([]string, len(hs))
	for i, h := range hs {
		s[i] = h.Bead.ID
		if h.Bead.Title != "" {
			s[i] += " (" + h.Bead.Title + ")"
		}
	}
	return strings.Join(s, ", ")
}
