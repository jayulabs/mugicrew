package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/launch"
	"jayulabs.org/mugicrew/session"
	"jayulabs.org/mugicrew/tui"
)

// sessionLaunchIO is runSession's seams, a var so main's tests replace the real
// launch wiring.
type sessionLaunchIO struct {
	IsTerminal func() bool // stdin is a terminal
	Run        func(id string, in launch.Inputs) launch.Result
	Attach     func(id string) error
	Socket     func() (string, error)
}

var sessionSeams = sessionLaunchIO{
	IsTerminal: func() bool { return isTerminal(os.Stdin) },
	Run: func(id string, in launch.Inputs) launch.Result {
		return launch.Run(sessionRealIO(), newCtx(), crew(), id, in)
	},
	Attach: attachSession, // a client switch inside the private server, else a blocking attach
	Socket: session.SocketPath,
}

// sessionRealIO is launch.Real plus the launch sync, so a launch that takes no claim
// and every resume pull the graph before their refusals, as the TUI's do.
func sessionRealIO() launch.IO {
	io := launch.Real()
	io.Sync = func() { autoSync(eventlog.SyncLaunch, launchSyncTimeout) }
	return io
}

const sessionLaunchUsage = "usage: mugicrew session launch <bead> [--detach] [--allow-blocked] [--drop-orphan] [--takeover] [--json]"

const sessionListUsage = "usage: mugicrew session list [--json]"
const sessionDropUsage = "usage: mugicrew session drop <bead> [--json]"
const sessionFinishUsage = "usage: mugicrew session finish <bead> [--json]"
const sessionUsage = "usage: mugicrew session launch|list|drop|finish ..."

// sessionListRead is the list verb's read, a var as actionableRead is, so its tests pin the rows.
var sessionListRead = tui.SessionRows

// runSession is `mugicrew session ...`: launch, list and drop.
func runSession(argv []string, stdout, stderr io.Writer) int {
	if len(argv) == 0 {
		fmt.Fprintln(stderr, sessionUsage)
		return 1
	}
	switch argv[0] {
	case "launch":
		if refuseAgent("launch", "launched", stderr) { // before the arguments are read; a driver session is no crew session
			return 1
		}
		return runSessionLaunch(sessionSeams, argv[1:], stdout, stderr)
	case "drop":
		if refuseAgent("drop", "dropped", stderr) { // before the arguments are read, as launch's is
			return 1
		}
		return runSessionDrop(argv[1:], stdout, stderr)
	case "finish":
		if refuseAgent("finish", "finished", stderr) { // before the arguments are read, as drop's is
			return 1
		}
		return runSessionFinish(argv[1:], stdout, stderr)
	case "list": // read-only: open to crewmates too
		return runSessionList(argv[1:], stdout, stderr)
	}
	fmt.Fprintln(stderr, sessionUsage)
	return 1
}

// refuseAgent prints the refusal of a verb a crewmate (or driver) session may not run
// and reports whether it did; done is the verb's past tense, for the "not <done>" tail.
func refuseAgent(verb, done string, stderr io.Writer) bool {
	return refuseCrewmate("session "+verb, verb+" sessions", done, stderr)
}

// refuseCrewmate is the one refusal wording of a verb only a human's driver may run: "<verb>:
// refused: a crewmate cannot <what> — not <done>". It reports whether it printed.
func refuseCrewmate(verb, what, done string, stderr io.Writer) bool {
	if !session.CalledByAgent() {
		return false
	}
	fmt.Fprintf(stderr, "%s: refused: a crewmate cannot %s — not %s\n", verb, what, done)
	return true
}

// sessionListRow is one --json object of `session list`.
type sessionListRow struct {
	Bead    string `json:"bead"`
	Title   string `json:"title"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	State   string `json:"state"`
	Waiting bool   `json:"waiting"`
	Started string `json:"started"`
	Pane    string `json:"pane"`
}

// runSessionList is `mugicrew session list [--json]`: every HITL session of the Workspace
// in the Sessions modal's rows and state words. It prints nothing on a failed read.
func runSessionList(argv []string, stdout, stderr io.Writer) int {
	asJSON := len(argv) == 1 && argv[0] == "--json"
	if len(argv) > 0 && !asJSON {
		fmt.Fprintln(stderr, sessionListUsage)
		return 1
	}
	inheritGraph()
	rows, err := sessionListRead()
	if err != nil {
		fmt.Fprintln(stderr, "session list: "+err.Error())
		return 1
	}
	if asJSON {
		out := make([]sessionListRow, len(rows))
		for i, r := range rows {
			out[i] = sessionListRow{Bead: r.Bead.ID, Title: r.Bead.Title, Kind: string(r.Bead.Kind), Session: r.Session,
				State: r.State, Waiting: r.Waiting, Started: r.Start.UTC().Format(time.RFC3339), Pane: r.Pane}
		}
		b, _ := json.Marshal(out)
		fmt.Fprintln(stdout, string(b))
		return 0
	}
	for _, r := range rows {
		fmt.Fprintf(stdout, "%s · %s · %s · %s · %s\n", r.Bead.ID, r.Bead.Kind, r.State, tui.HumanAge(r.Start), r.Bead.Title)
	}
	return 0
}

// sessionDropRun is the drop verb's shared drop, a var so its tests fake it. It passes no
// expected session: the session current under the launch lock is the one dropped.
var sessionDropRun = func(id string) (launch.DropResult, error) {
	return launch.Drop(launch.RealDrop(), id, "")
}

// sessionDropReport is the drop verb's --json object.
type sessionDropReport struct {
	Bead    string `json:"bead"`
	Result  string `json:"result"`
	Session string `json:"session"`
}

// runSessionDrop is `mugicrew session drop <bead> [--json]`: the TUI's drop, under the
// bead's launch lock. A refusal drops nothing; a failed follow-up step still reports the drop.
func runSessionDrop(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("session drop", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil {
		fmt.Fprintln(stderr, sessionDropUsage)
		return 1
	}
	inheritGraph()
	r, err := sessionDropRun(id)
	if err != nil {
		fmt.Fprintln(stderr, id+": drop: "+err.Error()+" — not dropped")
		return 1
	}
	switch r.Refusal {
	case launch.DropNoSession: // DropSessionChanged is unreachable: the CLI names no expected session
		fmt.Fprintln(stderr, id+" has no session — not dropped")
		return 1
	case launch.DropClosing:
		fmt.Fprintln(stderr, id+"'s session is closing — not dropped")
		return 1
	case launch.DropBeadMissing:
		fmt.Fprintln(stderr, id+" not found — not dropped")
		return 1
	case launch.DropLockBusy:
		fmt.Fprintln(stderr, id+"'s launch lock is held ("+r.LockFile+") — not dropped")
		return 1
	}
	if r.DropErr != nil {
		fmt.Fprintln(stderr, id+": drop: "+r.DropErr.Error()+" — not dropped")
		return 1
	}
	if *asJSON {
		b, _ := json.Marshal(sessionDropReport{Bead: id, Result: "dropped", Session: r.Session})
		fmt.Fprintln(stdout, string(b))
	} else {
		fmt.Fprintf(stdout, "%s: dropped %s's session\n", id, id)
	}
	if r.StepErr != nil {
		fmt.Fprintf(stderr, "%s: %s: %s\n", id, r.Step, r.StepErr)
		return 1
	}
	return 0
}

// sessionFinishRun is the finish verb's shared finish, a var so its tests fake it.
var sessionFinishRun = func(id string) (launch.FinishResult, error) {
	return launch.Finish(launch.RealFinish(), id)
}

// runSessionFinish is `mugicrew session finish <bead> [--json]`: the TUI's Finish on an
// armed session, under the bead's launch lock. It never falls back to a drop.
func runSessionFinish(argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("session finish", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	asJSON := fs.Bool("json", false, "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil {
		fmt.Fprintln(stderr, sessionFinishUsage)
		return 1
	}
	inheritGraph()
	r, err := sessionFinishRun(id)
	if err != nil {
		fmt.Fprintln(stderr, id+": finish: "+err.Error()+" — not finished")
		return 1
	}
	switch r.Refusal {
	case launch.FinishNoSession:
		fmt.Fprintln(stderr, id+" has no session — not finished; mugicrew session drop "+id+" discards one")
		return 1
	case launch.FinishUnarmed:
		fmt.Fprintln(stderr, id+"'s session is not armed for Auto-exit — not finished; mugicrew session drop "+id+" discards it")
		return 1
	case launch.FinishDisarmed:
		fmt.Fprintln(stderr, id+"'s session disarmed before the finish — not finished; mugicrew session drop "+id+" discards it")
		return 1
	case launch.FinishBeadMissing:
		fmt.Fprintln(stderr, id+" not found — not finished")
		return 1
	case launch.FinishLockBusy:
		fmt.Fprintln(stderr, id+"'s launch lock is held ("+r.LockFile+") — not finished")
		return 1
	}
	if *asJSON {
		b, _ := json.Marshal(sessionDropReport{Bead: id, Result: "finishing", Session: r.Session})
		fmt.Fprintln(stdout, string(b))
	} else {
		fmt.Fprintf(stdout, "%s: finishing %s's session\n", id, id)
	}
	return 0
}

// sessionReport is the --json object.
type sessionReport struct {
	Bead    string `json:"bead"`
	Result  string `json:"result"` // launched, resumed, reattached, already running or published
	Session string `json:"session,omitempty"`
	Socket  string `json:"socket,omitempty"`
}

func runSessionLaunch(x sessionLaunchIO, argv []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("session launch", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	detach := fs.Bool("detach", false, "")
	allowBlocked := fs.Bool("allow-blocked", false, "")
	dropOrphan := fs.Bool("drop-orphan", false, "")
	takeover := fs.Bool("takeover", false, "")
	asJSON := fs.Bool("json", false, "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil {
		fmt.Fprintln(stderr, sessionLaunchUsage)
		return 1
	}
	if !*detach && !x.IsTerminal() {
		fmt.Fprintln(stderr, id+": stdin is not a terminal to attach — pass --detach to launch without attaching — not launched")
		return 1
	}
	res := x.Run(id, launch.Inputs{AllowHold: *allowBlocked, DropOrphan: *dropOrphan, Takeover: *takeover})
	if line := sessionRefusal(res, id); line != "" {
		fmt.Fprintln(stderr, line)
		return 1
	}
	if res.Outcome.Published { // a closed bound Errand's publish-only resume: no session exists afterwards
		if *asJSON {
			b, _ := json.Marshal(sessionReport{Bead: id, Result: "published"})
			fmt.Fprintln(stdout, string(b))
		} else {
			fmt.Fprintf(stdout, "%s: published; no session was started\n", id)
		}
		return 0
	}
	happened := "launched"
	switch {
	case res.Action == launch.Reattach && *detach:
		happened = "already running"
	case res.Action == launch.Reattach:
		happened = "reattached"
	case res.Outcome.Resume:
		happened = "resumed"
	}
	// The session has started or resumed: a failed socket lookup must not turn that into
	// exit 1 (a retry would then say "reattached"), so it reports an empty socket.
	sock, err := x.Socket()
	if err != nil {
		fmt.Fprintln(stderr, id+": socket path unknown: "+err.Error())
		sock = ""
	}
	if *asJSON {
		b, _ := json.Marshal(sessionReport{Bead: id, Result: happened, Session: id, Socket: sock})
		fmt.Fprintln(stdout, string(b))
	} else {
		fmt.Fprintf(stdout, "%s: %s (tmux session %s, socket %s)\n", id, happened, id, sock)
	}
	if *detach {
		return 0
	}
	if err := x.Attach(id); err != nil {
		fmt.Fprintln(stderr, id+": attach: "+err.Error())
		return 1
	}
	return 0
}

// sessionRefusal words a launch result that did not start, resume or find a
// session, "" for success. The gate's own lines end "— not launched", as checkup's do;
// a line relayed from the launch (a handover, branch, read or lock failure) is that
// failure's own wording prefixed with the bead id.
func sessionRefusal(res launch.Result, id string) string {
	b := res.Outcome.Bead
	switch res.Refusal {
	case launch.RefuseClosing:
		return id + "'s session is closing — not launched"
	case launch.RefuseClosed:
		return id + " is closed — not launched"
	case launch.RefuseDraft:
		return id + " is a Draft, not yet published — not launched"
	case launch.RefuseClaimedElsewhere:
		return id + " is claimed by " + res.Holder + " — not launched"
	case launch.RefuseStranded:
		return id + " is in progress with no session here, a possibly stranded claim — not launched"
	case launch.RefuseNotHITL:
		switch {
		case b.Kind == contract.KindApproval:
			return id + " is an Approval this Workspace resolves AFK — not launched"
		case b.Container && b.Kind != contract.KindInitiative:
			return id + " is a " + string(b.Kind) + ", a container other than an Initiative head — not launched"
		}
		return id + " is an AFK bead with no session — not launched"
	}
	if h := res.Hold; h != nil {
		return id + " " + holdWhy(h) + "; --allow-blocked launches it anyway — not launched"
	}
	if bz := res.Outcome.Busy; bz != nil {
		switch bz.Holder {
		case launch.HolderOrphan:
			return id + "'s branch " + bz.Branch + " is held by an orphaned worktree " + bz.Path + "; --drop-orphan drops it and discards its uncommitted work — not launched"
		case launch.HolderAFK:
			return id + "'s branch " + bz.Branch + " is held by " + bz.Bead + "'s AFK effort (" + bz.Path + ") — not launched"
		case launch.HolderSession:
			return id + "'s branch " + bz.Branch + " is held by " + bz.Bead + "'s session (" + bz.Path + ") — not launched"
		}
		return id + "'s branch " + bz.Branch + " is held by another worktree " + bz.Path + " — not launched"
	}
	if err := res.Outcome.Err; err != nil {
		msg := err.Error()
		if t := res.Outcome.Takeover; t != nil { // the TUI's wording asks for enter; the CLI asks for the flag
			msg = fmt.Sprintf("%s is claimed by %s (%s); --takeover takes it over — not launched", t.Bead, t.Holder, t.Reading)
		}
		if !strings.HasSuffix(msg, "not launched") {
			msg = id + ": " + msg
		}
		return msg
	}
	if res.Outcome.Refused {
		return id + ": refused — not launched"
	}
	return ""
}

// holdWhy words a blocked and/or paused hold: the first open blocker, the pause
// and the ancestor it is inherited from.
func holdWhy(h *launch.Hold) string {
	var parts []string
	if h.Blocked {
		if len(h.Blockers) > 0 {
			parts = append(parts, "is blocked by "+blockerName(h.Blockers[0]))
		} else {
			parts = append(parts, "is marked blocked")
		}
	}
	if len(h.Causes) > 0 {
		parts = append(parts, "is paused ("+strings.Join(h.Causes, ", ")+")")
	}
	if h.PausedAncestor != "" {
		parts = append(parts, "inherits a pause from "+h.PausedAncestor)
	}
	return strings.Join(parts, " and ")
}

func blockerName(b bd.Bead) string { return b.ID + " (" + b.Title + ")" }
