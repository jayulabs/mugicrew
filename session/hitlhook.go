package session

import (
	"encoding/json"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
)

// paneVar is the pane's address, <socket>,<pane id>, that hitl-run exports to its
// agent and hitl-hook reads (Spec D3): hitl-run strips TMUX/TMUX_PANE from
// the agent's env, so this is how a hook finds its session.
const paneVar = "MUGICREW_HITL_PANE"

// InPane reports whether this process runs under a HITL pane's agent (paneVar set).
func InPane() bool { return os.Getenv(paneVar) != "" }

// CalledByAgent reports whether this process runs inside a crewmate session: an AFK
// effort (eventlog.EffortEnv set) or a HITL pane (InPane). The one predicate integrate's
// attribution and the rebase verb's refusal share, so they can't drift on who is an agent.
func CalledByAgent() bool { return os.Getenv(eventlog.EffortEnv) != "" || InPane() }

// HitlHook is the hidden `mugicrew hitl-hook` a Claude Code hook runs (ADR 0099):
// it reads the hook event from stdin and the pane address from paneVar, and sets or
// unsets the waiting bit on the pane's session per waitEdge, and arms or disarms its
// Auto-exit per autoExitEdge (ADR 0111), autoExit being the Workspace's auto_exit
// setting resolved from the pane's socket, never from the event's cwd (ADR 0356
// (hitl-hook-resolves-its-workspace-root-from-the-panes-socket)). It never fails
// and writes nothing to stdout, so it never blocks Stop or a prompt and never adds to Claude's context: a missing var, bad JSON or a failed
// tmux call is a no-op (a failed read just makes its write a failing one too).
//
// A Stop that leaves background_tasks or session_crons pending is not a turn the
// human owes a reply to (ADR 0447 (mugicrew-pending-background-work-holds-waiting-back…) §1):
// it unsets the waiting bit and records a @grace deadline for hitl-run's clock, the
// period being the Workspace's background_grace setting (grace, resolved from the
// pane's socket like autoExit) and read once, only on such a Stop.
func HitlHook(stdin io.Reader, autoExit, grace func(sock string) time.Duration) {
	sock, pane, ok := strings.Cut(os.Getenv(paneVar), ",")
	if !ok || sock == "" || pane == "" {
		return
	}
	event, err := io.ReadAll(stdin)
	if err != nil {
		return
	}
	// ponytail: read-then-set, so two hooks racing (a tool run's clear against a Stop)
	// can drop an edge; make the clear an if-shell -F inside tmux if that shows up.
	// hitl-run's re-read at the deadline is Auto-exit's backstop (Spec D3).
	armed, graced, cur := readHookOptions(sock, pane)
	var graceOnce *time.Duration
	setting := func() time.Duration {
		if graceOnce == nil {
			d := grace(sock)
			graceOnce = &d
		}
		return *graceOnce
	}
	var args []string
	if next := waitEdge(event, cur, setting); next == NotWaiting && cur != NotWaiting {
		args = append(args, ";", "set-option", "-u", "-t", pane, "@waiting")
	} else if next != cur {
		args = append(args, ";", "set-option", "-t", pane, "@waiting", string(next))
	}
	if d, change := autoExitEdge(event, func() time.Duration { return autoExit(sock) }); change && d > 0 {
		// Re-arming restarts the full duration (FR6), even over a running countdown.
		args = append(args, ";", "set-option", "-t", pane, "@autofinish", strconv.FormatInt(time.Now().Add(d).Unix(), 10))
	} else if change && !armed.IsZero() {
		args = append(args, ";", "set-option", "-u", "-t", pane, "@autofinish")
	}
	if d, change := graceEdge(event, setting); change && d > 0 {
		// Every Stop with pending work restarts a full period.
		args = append(args, ";", "set-option", "-t", pane, "@grace", strconv.FormatInt(time.Now().Add(d).Unix(), 10))
	} else if change && !graced.IsZero() {
		args = append(args, ";", "set-option", "-u", "-t", pane, "@grace")
	}
	if len(args) > 0 {
		tmuxCmd(sock, args[1:]...).Run()
	}
}

// readHookOptions reads, in one tmux call, the session's @autofinish and @grace
// deadlines (zero when unset or unreadable) and its waiting bit.
func readHookOptions(sock, pane string) (autofinish, grace time.Time, w Waiting) {
	out, err := tmuxCmd(sock, "display-message", "-p", "-t", pane, "#{@autofinish}\t#{@grace}\t#{@waiting}").Output()
	if err != nil {
		return
	}
	parts := strings.SplitN(strings.TrimSuffix(string(out), "\n"), "\t", 3)
	if len(parts) != 3 {
		return
	}
	at := func(s string) time.Time {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil {
			return time.Unix(n, 0)
		}
		return time.Time{}
	}
	return at(parts[0]), at(parts[1]), Waiting(parts[2])
}

// pendingWork reports whether a Stop event left background_tasks or session_crons
// not empty, the same emptiness test the Auto-exit edge uses (only emptiness is read).
func pendingWork(tasks, crons []json.RawMessage) bool { return len(tasks) > 0 || len(crons) > 0 }

// graceEdge is the @grace edge of hook event (its JSON) (ADR 0447 §2): a Stop with
// pending work sets a deadline of setting() from now (d > 0; read only then, so a
// zero setting, off, unsets). A Stop with nothing pending, a StopFailure and a
// UserPromptSubmit unset it (d = 0). PermissionRequest, elicitations, tool runs,
// anything else and bad JSON keep it (change false).
func graceEdge(event []byte, setting func() time.Duration) (d time.Duration, change bool) {
	var e struct {
		Name  string            `json:"hook_event_name"`
		Tasks []json.RawMessage `json:"background_tasks"`
		Crons []json.RawMessage `json:"session_crons"`
	}
	if json.Unmarshal(event, &e) != nil {
		return 0, false
	}
	switch e.Name {
	case "Stop":
		if pendingWork(e.Tasks, e.Crons) {
			return setting(), true
		}
		return 0, true
	case "StopFailure", "UserPromptSubmit":
		return 0, true
	}
	return 0, false
}

// autoExitEdge is the Auto-exit edge of hook event (its JSON) (Spec D2,
// ADR 0111): a Stop whose last_assistant_message shows contract.ClosingPhrase and
// left no background_tasks or session_crons arms for setting(), read only then, so
// an off (0) setting disarms. setting is closed over the pane's socket, which
// anchors the Workspace root; the event's cwd takes no part (ADR 0356
// (hitl-hook-resolves-its-workspace-root-from-the-panes-socket)); every other hooked edge
// (UserPromptSubmit, PermissionRequest, an elicitation Notification, StopFailure, a
// non-arming Stop, a tool run) disarms (d = 0). Anything else, bad JSON included,
// keeps (change false).
func autoExitEdge(event []byte, setting func() time.Duration) (d time.Duration, change bool) {
	var e struct {
		Name    string            `json:"hook_event_name"`
		Type    string            `json:"notification_type"`
		Message string            `json:"last_assistant_message"`
		Tasks   []json.RawMessage `json:"background_tasks"`
		Crons   []json.RawMessage `json:"session_crons"`
	}
	if json.Unmarshal(event, &e) != nil {
		return 0, false
	}
	switch e.Name {
	case "Stop":
		if strings.Contains(e.Message, contract.ClosingPhrase) && len(e.Tasks) == 0 && len(e.Crons) == 0 {
			return setting(), true
		}
		return 0, true
	case "Notification":
		return 0, e.Type == "elicitation_dialog" || e.Type == "elicitation_url_dialog"
	case "StopFailure", "UserPromptSubmit", "PermissionRequest", "PostToolUse", "PostToolUseFailure":
		return 0, true
	}
	return 0, false
}

// waitEdge is the waiting bit after hook event (its JSON) given the current bit
// cur (ADR 0099 §4, amended by ADR 0447 §1): Stop sets turn, unless it leaves
// background_tasks or session_crons pending and setting() (background_grace, read
// only then) is above zero, which unsets the bit, a stale ask included; StopFailure
// sets turn whatever is pending; PermissionRequest (any agent) and
// an MCP elicitation Notification set ask; UserPromptSubmit clears either; a tool
// run (PostToolUse/PostToolUseFailure) clears only ask, since a background
// subagent's tools run after Stop. Anything else, bad JSON included, keeps cur.
func waitEdge(event []byte, cur Waiting, setting func() time.Duration) Waiting {
	var e struct {
		Name  string            `json:"hook_event_name"`
		Type  string            `json:"notification_type"`
		Tasks []json.RawMessage `json:"background_tasks"`
		Crons []json.RawMessage `json:"session_crons"`
	}
	if json.Unmarshal(event, &e) != nil {
		return cur
	}
	switch e.Name {
	case "Stop":
		if pendingWork(e.Tasks, e.Crons) && setting() > 0 {
			return NotWaiting
		}
		return WaitTurn
	case "StopFailure":
		return WaitTurn
	case "PermissionRequest":
		return WaitAsk
	case "Notification":
		if e.Type == "elicitation_dialog" || e.Type == "elicitation_url_dialog" {
			return WaitAsk
		}
	case "UserPromptSubmit":
		return NotWaiting
	case "PostToolUse", "PostToolUseFailure":
		if cur == WaitAsk {
			return NotWaiting
		}
	}
	return cur
}
