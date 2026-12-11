package session

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/claudecode"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
	"jayulabs.org/mugicrew/worklog"
)

// The Work log's seams (Spec D4): whether it is on right now, the row insert, the row's
// Workspace/Device/title context, and the clock. Vars so HitlRun's rows are testable
// without a graph.
var (
	worklogEnabled = func() bool {
		root, err := git.RepoRoot()
		return err == nil && worklog.EnabledSetting(root).On
	}
	// worklogEnabledAt is the same read for a given repo root, for a caller whose cwd may be
	// gone (the /bg follower).
	worklogEnabledAt = func(root string) bool { return worklog.EnabledSetting(root).On }
	worklogInsert    = worklog.Insert
	// worklogInsertAt is the insert against a named graph, for the /bg follower.
	worklogInsertAt = worklog.InsertAt
	// worklogTitle is the bead's title, "" when it can't be read.
	worklogTitle = func(bead string) string {
		if b, err := bd.Show(bead); err == nil {
			return b.Title
		}
		return ""
	}
	// worklogTitleAt is worklogTitle against the graph at beadsDir.
	worklogTitleAt = func(beadsDir, bead string) string {
		out, err := bd.RunAt(beadsDir, "show", bead, "--json")
		if err != nil {
			return ""
		}
		var one struct{ Title string }
		if json.Unmarshal([]byte(out), &one) == nil && one.Title != "" {
			return one.Title
		}
		var many []struct{ Title string }
		if json.Unmarshal([]byte(out), &many) == nil && len(many) > 0 {
			return many[0].Title
		}
		return ""
	}
	worklogContext = func(bead string) (workspace, device, title string) {
		workspace, _ = git.GraphID()
		if bead != "" {
			title = worklogTitle(bead)
		}
		return workspace, bd.DeviceName(), title
	}
	worklogNow = time.Now
	// worklogTimes reads the session's transcript: the human's moments and every line's
	// time; ok is false when there is none. worklogIdleGap is [worklog] idle_gap.
	worklogTimes   = claudecode.Times
	worklogIdleGap = func() time.Duration {
		root, err := git.RepoRoot()
		if err != nil {
			return worklog.DefaultIdleGap
		}
		return worklog.IdleGapSetting(root)
	}

	// worklogUsed is whether this Device ever wrote a Work log row for this repo's graph: a
	// local marker beside the event log, so an opted-out user who never turned the log on
	// costs the sweep and the setting read no graph call (Spec D2, D7). worklogMarkUsed
	// leaves it, before the first insert is attempted.
	worklogUsed = func() bool {
		dir, err := git.CommonDir()
		if err != nil {
			return false
		}
		_, err = os.Stat(filepath.Join(dir, "mugicrew", WorklogMarker))
		return err == nil
	}
	worklogMarkUsed = func() {
		dir, err := git.CommonDir()
		if err != nil {
			return
		}
		if os.MkdirAll(filepath.Join(dir, "mugicrew"), 0o755) == nil {
			os.WriteFile(filepath.Join(dir, "mugicrew", WorklogMarker), nil, 0o644)
		}
	}

	// worklogLastSetting is the enabled value of the newest setting row this Device wrote.
	worklogLastSetting = worklog.LastSetting

	// The recovery sweep's seams: this Device's open entries and the live pane table.
	worklogOrphans  = worklog.OpenOrphans
	worklogNext     = worklog.NextOpened // the next run on a claude session, bounding a recovered close
	worklogSessions = Sessions
	// worklogAfkLive says whether an AFK orphan's session may still be running: an AFK
	// session has no pane, so the pane table can't judge it.
	worklogAfkLive = afkLive
)

// afkRunning is this process's in-flight AFK sessions, by session id: registered by
// BeginAfkWorklog, dropped by its close func.
var (
	afkMu      sync.Mutex
	afkRunning = map[string]bool{}
)

// afkLive spares an AFK orphan unless its effort is provably gone: this process runs the
// session, or the bead's effort hold is alive in any process (the loop's dispatch or a
// detached run-now host, ADR 0330). A session with no bead has no effort to judge.
func afkLive(sessionID, bead string) bool {
	afkMu.Lock()
	mine := afkRunning[sessionID]
	afkMu.Unlock()
	if mine {
		return true
	}
	return bead != "" && liveness.Alive([]string{bead})[bead]
}

// WorklogMarker (exported so the main package's test guard reuses it) is the file worklogMarkUsed leaves under the git common dir's mugicrew dir.
const WorklogMarker = "worklog-used"

// worklogInert is whether the Work log is off and this Device never wrote a row here: the
// graph holds nothing of ours to read, close or record, so those reads are skipped.
func worklogInert() bool { return !worklogEnabled() && !worklogUsed() }

// worklogEntry is one hitl-run wrapper run's Work log entry (Spec D3): its fresh key, minted
// at wrapper start and carried in process to its closed row. A nil *worklogEntry is the
// setting off, and every method on it is a no-op.
type worklogEntry struct {
	base   worklog.Row
	opened time.Time // the opened row's at, the lower bound of every Active span
}

// beginWorklog writes the entry's opened row, with at = wall-clock UTC now, when the
// setting is on, and returns it for the closed row; nil when off. A write failure is
// recorded and warned, never the session's (FR 26): the entry is still returned, so a
// transient failure at open doesn't drop the close.
func beginWorklog(bead, claudeSession, crewmate string) *worklogEntry {
	RecordWorklogSetting()
	if !worklogEnabled() {
		return nil
	}
	ws, dev, title := worklogContext(bead)
	w := &worklogEntry{base: worklog.Row{
		SessionID: newWorklogKey(), Device: dev, Workspace: ws, Bead: bead, Title: title,
		Crewmate: crewmate, ClaudeSession: claudeSession, Mode: worklog.ModeHitl,
	}}
	w.write(worklog.KindOpened, nil)
	return w
}

// close writes the closed row, just before hitl.exited / hitl.failed, at wall-clock UTC
// now. With the setting off by now it writes nothing: off means off (Spec D2).
func (w *worklogEntry) close() {
	if w == nil || !worklogEnabled() {
		return
	}
	w.write(worklog.KindClosed, w.cutSpans)
}

// cutSpans fills r's Active spans, the raw human times they were cut from and the gap
// used, from the session's transcript (Spec D6). No transcript leaves them NULL: the
// entry's open and close still stand. A transcript without origin marks has no human
// times, so its spans are empty.
func (w *worklogEntry) cutSpans(r *worklog.Row) {
	if w.base.Mode != worklog.ModeHitl || w.base.ClaudeSession == "" { // AFK time is never Active
		return
	}
	human, activity, ok := worklogTimes(w.base.ClaudeSession)
	if !ok {
		return
	}
	gap := worklogIdleGap()
	secs := int(gap / time.Second)
	var own []time.Time // a resumed session's transcript holds earlier runs' stamps: keep this entry's
	for _, t := range human {
		if !t.Before(w.opened) && !t.After(r.At) {
			own = append(own, t)
		}
	}
	r.Spans = worklog.SpansJSON(worklog.Cut(w.opened, r.At, own, activity, gap))
	r.HumanAt, r.IdleGapS = worklog.TimesJSON(own), &secs
}

// write inserts the entry's row of kind; fill, when set, completes it once its time is known.
func (w *worklogEntry) write(kind string, fill func(*worklog.Row)) {
	r := w.base
	r.Kind, r.At = kind, worklogNow().UTC()
	if kind == worklog.KindOpened {
		w.opened = r.At
	}
	if fill != nil {
		fill(&r)
	}
	insertRow(r)
}

// insertRow writes r, a failure warned and never the caller's (FR 26).
func insertRow(r worklog.Row) { insertRowWith(worklogInsert, nil, r) }

// insertRowWith writes r through insert; a failure is recorded as worklog.failed on lg (the
// default logger when nil) and warned on stderr.
func insertRowWith(insert func(worklog.Row) error, lg *slog.Logger, r worklog.Row) {
	if lg == nil {
		lg = slog.Default()
	}
	worklogMarkUsed()
	if err := insert(r); err != nil {
		lg.Error("worklog.failed", "kind", r.Kind, "session", r.SessionID, "bead", r.Bead, "err", err)
		fmt.Fprintf(os.Stderr, "mugicrew: warning: Work log %s row not written: %v\n", r.Kind, err)
	}
}

// newWorklogKey is a fresh random (v4) uuid, the entry key.
func newWorklogKey() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("t%d", time.Now().UnixNano()) // never reached on Linux; the key just must be unique
	}
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:])
}

// BeginAfkWorklog writes the opened row of an AFK crewmate session (Spec D4, FR 12), keyed by
// the session id the dispatch harness pre-assigned, with mode afk and no spans; attrs are the
// session's event attrs, which name the bead and crewmate. The returned func writes the closed
// row, beside session.ended / session.failed. Same gate and failure policy as hitl-run: off
// writes nothing, a write failure is warned and never the dispatch's.
func BeginAfkWorklog(attrs []any, sessionID string) (closeRow func()) {
	if !worklogEnabled() {
		return func() {}
	}
	bead, crewmate := AttrValue(attrs, "bead"), AttrValue(attrs, "crewmate")
	ws, dev, title := worklogContext(bead)
	w := &worklogEntry{base: worklog.Row{
		SessionID: sessionID, Device: dev, Workspace: ws, Bead: bead, Title: title,
		Crewmate: crewmate, ClaudeSession: sessionID, Mode: worklog.ModeAfk,
	}}
	w.write(worklog.KindOpened, nil)
	afkMu.Lock()
	afkRunning[sessionID] = true
	afkMu.Unlock()
	return func() {
		w.close()
		afkMu.Lock()
		delete(afkRunning, sessionID)
		afkMu.Unlock()
	}
}

// AfkTailCtx is what the /bg follower needs to write its row, resolved by hitl-run before the
// session's worktree is torn down: the follower's own cwd is that deleted directory, so it
// reads nothing from it (ADR 0254).
type AfkTailCtx struct {
	Root      string // the repo root, for the [worklog] enabled read
	Workspace string // the graph's Workspace id
	Device    string
	BeadsDir  string       // absolute BEADS_DIR, "" when the process had none
	Log       *slog.Logger // where a failed write is recorded; nil is the default logger (the follower names its event log on argv)
}

// ResolveAfkTailCtx reads the follower's context from this process's cwd and env.
func ResolveAfkTailCtx() AfkTailCtx {
	var c AfkTailCtx
	c.Root, _ = git.RepoRoot()
	c.Workspace, _ = git.GraphID()
	c.Device = bd.DeviceName()
	if d := os.Getenv("BEADS_DIR"); d != "" {
		c.BeadsDir, _ = filepath.Abs(d)
	}
	return c
}

// RecordAfkTail is the /bg follower's write (Spec D3 as amended): one afk-tail row under the
// HITL entry's key, mode hitl, the Device in c, at = end, afk_spans = [[exited, end]] with end
// clamped to >= exited. Written only when the setting is on now, read at c.Root; a write
// failure is warned and never the follower's (FR 26). It reads nothing from the cwd.
func RecordAfkTail(c AfkTailCtx, key, bead, crewmate, claudeSession string, exited, end time.Time) {
	if key == "" || c.Root == "" || !worklogEnabledAt(c.Root) {
		return
	}
	if end.Before(exited) {
		end = exited
	}
	insert := worklogInsert
	var title string
	if c.BeadsDir != "" { // the graph is named, never exported to the process env
		insert = func(r worklog.Row) error { return worklogInsertAt(c.BeadsDir, r) }
		title = worklogTitleAt(c.BeadsDir, bead)
	} else {
		title = worklogTitle(bead)
	}
	insertRowWith(insert, c.Log, worklog.Row{
		SessionID: key, Kind: worklog.KindAfkTail, At: end.UTC(), Device: c.Device, Workspace: c.Workspace, Bead: bead, Title: title,
		Crewmate: crewmate, ClaudeSession: claudeSession, Mode: worklog.ModeHitl,
		AfkSpans: worklog.SpansJSON([]worklog.Span{{Start: exited.UTC(), End: end.UTC()}}),
	})
}

// RecordWorklogSetting is SyncWorklogSetting for a command-line caller: a failure is
// recorded and also warned on stderr, never the caller's (FR 26).
func RecordWorklogSetting() {
	if err := SyncWorklogSetting(); err != nil {
		fmt.Fprintf(os.Stderr, "mugicrew: warning: %v\n", err)
	}
}

// SyncWorklogSetting reads the effective [worklog] enabled value now and, when it differs
// from the last setting row this Device wrote (none counts as off), writes one setting row:
// a fresh uuid key, at, Device, enabled (Spec D2, FR 5). Every writer calls it at the moment
// it would write (the Settings tab toggle, a loop tick, a hitl-run start), so a hand edit of
// the TOML is recorded within one tick. An unchanged value writes nothing; with the setting
// off and no row ever written by this Device it reads nothing, and the table is never
// created. A failure is recorded and returned, never printed: the TUI shows it on its own
// status line, a command-line caller through RecordWorklogSetting.
func SyncWorklogSetting() error {
	if worklogInert() {
		return nil
	}
	now := worklogEnabled()
	seenMu.Lock()
	defer seenMu.Unlock()
	if worklogSeen != nil && *worklogSeen == now {
		return nil // this process already settled this value: a tick costs no graph read
	}
	ws, dev, _ := worklogContext("")
	last, err := worklogLastSetting(dev)
	if err != nil {
		slog.Error("worklog.failed", "kind", worklog.KindSetting, "err", err)
		return fmt.Errorf("Work log setting not read: %w", err)
	}
	if now == last {
		worklogSeen = &now
		return nil
	}
	r := worklog.Row{SessionID: newWorklogKey(), Kind: worklog.KindSetting, At: worklogNow().UTC(),
		Device: dev, Workspace: ws, Enabled: &now}
	worklogMarkUsed()
	if err := worklogInsert(r); err != nil {
		slog.Error("worklog.failed", "kind", worklog.KindSetting, "session", r.SessionID, "err", err)
		return fmt.Errorf("Work log setting row not written: %w", err)
	}
	worklogSeen = &now
	return nil
}

// worklogSeen is the value this process last settled with the log (read equal or written),
// so a loop tick that sees no change skips the graph read.
var (
	seenMu      sync.Mutex
	worklogSeen *bool
)

// RecoverWorklog is the recovery sweep (Spec D7, FR 19-22): for each opened row this Device
// wrote with no close whose session is no longer alive, it writes one recovered-close row, at
// the transcript's last timestamp (the opened time when there is no transcript) with the spans
// cut from the transcript as closed rows are. It runs at hitl-run start, before that run's
// own opened row, and on each loop tick; with the setting off it still closes entries opened
// while it was on. A pane of the row's bead that is alive spares the row, and a row with no
// bead is spared while any pane is alive: the pane table can't name its session. Every
// failure is recorded and warned, never the caller's (FR 26).
func RecoverWorklog() {
	if worklogInert() { // off, and this Device never wrote a row: nothing of ours to close
		return
	}
	_, dev, _ := worklogContext("")
	if dev == "" || dev == bd.NoDevice {
		return
	}
	orphans, err := worklogOrphans(dev)
	if err != nil {
		slog.Error("worklog.failed", "kind", worklog.KindRecoveredClose, "err", err)
		fmt.Fprintf(os.Stderr, "mugicrew: warning: Work log sweep not read: %v\n", err)
		return
	}
	if len(orphans) == 0 {
		return
	}
	sessions, err := worklogSessions()
	if err != nil { // a failed read must not make a live session an orphan
		slog.Error("worklog.failed", "kind", worklog.KindRecoveredClose, "err", err)
		fmt.Fprintf(os.Stderr, "mugicrew: warning: Work log sweep not run: %v\n", err)
		return
	}
	for _, o := range orphans {
		if o.Mode == worklog.ModeAfk {
			if worklogAfkLive(o.SessionID, o.Bead) {
				continue
			}
		} else if hitlLive(o, sessions) {
			continue
		}
		w := &worklogEntry{base: o, opened: o.At}
		w.base.Spans, w.base.AfkSpans, w.base.HumanAt, w.base.IdleGapS = "", "", "", nil
		at := o.At
		if o.ClaudeSession != "" {
			// A resume appends to the same transcript (D3): the next run's lines are not this run's.
			next, bounded, err := worklogNext(o.ClaudeSession, o.At)
			if err != nil {
				slog.Error("worklog.failed", "kind", worklog.KindRecoveredClose, "err", err)
				fmt.Fprintf(os.Stderr, "mugicrew: warning: Work log sweep not run for %s: %v\n", o.SessionID, err)
				continue
			}
			if _, activity, ok := worklogTimes(o.ClaudeSession); ok {
				for _, t := range activity {
					if t.After(at) && (!bounded || t.Before(next)) {
						at = t
					}
				}
			}
		}
		r := w.base
		r.Kind, r.At = worklog.KindRecoveredClose, at.UTC()
		w.cutSpans(&r)
		insertRow(r)
	}
}

// worklogTickEvery is the loop tick's sweep cadence: while a HITL session is live its opened
// row is an orphan, and each sweep costs a dolt client and a pane read. Spec FR 20 / D7 says
// "on each loop tick"; the third built-slice review asked for this throttle, so a crash is
// recovered within five minutes rather than within one tick.
//
// Limit (D7): the sweep reads transcripts under this process's CLAUDE_CONFIG_DIR. A session
// launched under a profile with a different CLAUDE_CONFIG_DIR and then hard-killed is
// recovered with no spans: its recovered-close falls back to the opened time.
//
// Limit (D7): a HITL orphan is spared while its bead has a live pane, and the run that is
// relaunching a crashed bead owns that pane, so the sweep at hitl-run start does not recover
// it. Its recovered-close waits for a loop tick or a later run once the pane ends; NextOpened
// keeps the eventual close bounded, so this delays recovery and never skews the data.
const worklogTickEvery = 5 * time.Minute

var lastTickSweep time.Time

// RecoverWorklogOnTick is RecoverWorklog at most once per worklogTickEvery, for the loop tick.
// Only the loop's tick goroutine calls it.
func RecoverWorklogOnTick() {
	if now := worklogNow(); lastTickSweep.IsZero() || now.Sub(lastTickSweep) >= worklogTickEvery {
		lastTickSweep = now
		RecoverWorklog()
	}
}

// hitlLive reports a HITL orphan whose session may still be running: its bead's session is
// alive, or, for an entry with no bead, any session is.
func hitlLive(o worklog.Row, sessions map[string]Info) bool {
	return (o.Bead != "" && sessions[o.Bead].State == Alive) || (o.Bead == "" && Live(sessions) > 0)
}

// AttrValue is the string value of key in a slog-style key, value attr list; "" when absent.
func AttrValue(attrs []any, key string) string {
	for i := 0; i+1 < len(attrs); i += 2 {
		if attrs[i] == key {
			v, _ := attrs[i+1].(string)
			return v
		}
	}
	return ""
}
