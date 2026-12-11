package tui

// The Plan usage poller (FR53; Spec §4): the reader runs off the event loop on
// its own 300s tick, the Model keeps the state and backoff, and render only
// formats what is cached (ADR 0101, ADR 0098).

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"jayulabs.org/mugicrew/claudecode"
	"jayulabs.org/mugicrew/contract"
)

// Plan usage cadence and tab-bar thresholds. ponytail: hard-coded, configurable only if asked.
const (
	usageWarnPct    = 80
	usageErrPct     = 95
	usageBackoff    = 300 * time.Second // a RetryAfter with no retry-after
	usageMaxBackoff = 3600 * time.Second
	usageFloor      = 60 * time.Second  // entering Stats and f5 on it read only past this
	usageStale      = 600 * time.Second // the band dims a good read older than this
	usageInterval   = 300 * time.Second // the background poll's period (tests defuse the tick in timerCmd)
)

var (
	clock = time.Now // the poller's clock, a var so cadence tests pin it

	usageWarnSty lipgloss.Style // the caution colour
	usageErrSty  lipgloss.Style // the red error colour
)

// usageReader is claudecode.ReadUsage's shape: the token that last got a 401 in,
// the Plan usage and the token it used out.
type usageReader func(skipToken string) (contract.PlanUsage, string, error)

// usageTickMsg fires a background Plan usage poll; usageMsg is one read's result.
type usageTickMsg struct{}

type usageMsg struct {
	usage contract.PlanUsage
	token string
	err   error
}

// usageState is the poller's cache and backoff; the shell owns it and render only
// formats it.
type usageState struct {
	syncRun     syncRunner         // the graph sync (WithSync); nil = none
	usageRead   usageReader        // the Plan usage reader (WithUsage); nil = unavailable, no polling
	usage       contract.PlanUsage // the last good Plan usage read
	usageAt     time.Time          // when that read landed; zero = no good read yet
	usageErr    error              // the latest read's failure, its text the unavailable reason; nil after a good read
	usageNext   time.Time          // a RetryAfter backoff: polls before it send nothing
	usageReadAt time.Time          // the latest read's fire or landing, for the 60s floor
	usageSkip   string             // the token that last got a 401, passed back as skipToken
}

// WithUsage hands the model its Plan usage reader (main wires claudecode.ReadUsage).
// nil means Plan usage is unavailable and nothing polls, so tui tests never touch
// the network or the credentials file.
func (m Model) WithUsage(read usageReader) Model {
	m.usageRead = read
	return m
}

func usageTick() tea.Cmd {
	return timerCmd(usageInterval, func(time.Time) tea.Msg { return usageTickMsg{} })
}

// pollUsage is a usageTickMsg: read unless a RetryAfter backoff is in force, and
// re-arm the tick either way.
func (m Model) pollUsage() tea.Cmd {
	if m.usageRead == nil {
		return nil
	}
	if clock().Before(m.usageNext) {
		return usageTick()
	}
	return tea.Batch(m.readUsage(), usageTick())
}

// readUsage is one off-loop read of Plan usage.
func (m Model) readUsage() tea.Cmd {
	read, skip := m.usageRead, m.usageSkip
	return func() tea.Msg {
		u, tok, err := read(skip)
		return usageMsg{u, tok, err}
	}
}

// refreshUsage is Stats entry and f5's read (FR15): only when the last read is
// over usageFloor old and no backoff is in force.
func (m *Model) refreshUsage() tea.Cmd {
	now := clock()
	if m.usageRead == nil || now.Sub(m.usageReadAt) <= usageFloor || now.Before(m.usageNext) {
		return nil
	}
	m.usageReadAt = now // in flight counts, so f5 spam during a slow read sends one
	return m.readUsage()
}

// foldUsage keeps the last good Plan usage, the latest error, the 401 token and
// any RetryAfter backoff.
func (m *Model) foldUsage(msg usageMsg) {
	now := clock()
	m.usageErr, m.usageReadAt = msg.err, now
	var ra *claudecode.RetryAfterError
	switch {
	case msg.err == nil:
		m.usage, m.usageAt = msg.usage, now
		logUsageRead(msg.usage)
	case errors.Is(msg.err, claudecode.ErrTokenExpired):
		m.usageSkip = msg.token // a new token in the file differs, so it clears itself
	case errors.As(msg.err, &ra):
		d := ra.After
		if d == 0 {
			d = usageBackoff
		}
		m.usageNext = now.Add(min(d, usageMaxBackoff))
		m.usageErr = fmt.Errorf("rate-limited, retry %s", m.usageNext.Format("15:04"))
	}
}

// logUsageRead records a good read as a usage.read event: the Plan usage history
// the Stats tab charts (ADR 0260). Attrs are flat, an absent window or zero reset
// omits its own, and there is no top-level kind (it would join the f picker).
func logUsageRead(u contract.PlanUsage) {
	var attrs []any
	for _, w := range []struct {
		key string
		win *contract.UsageWindow
	}{{"five_hour", u.FiveHour}, {"weekly", u.Weekly}} {
		if w.win == nil {
			continue
		}
		attrs = append(attrs, w.key+"_pct", w.win.Pct)
		if !w.win.ResetsAt.IsZero() {
			attrs = append(attrs, w.key+"_resets_at", w.win.ResetsAt)
		}
	}
	slog.Info("usage.read", attrs...)
}

// usageWindows is the last good read's windows, labelled as the tab bar and band show them.
func (m Model) usageWindows() []struct {
	label string
	win   *contract.UsageWindow
} {
	return []struct {
		label string
		win   *contract.UsageWindow
	}{{"5h", m.usage.FiveHour}, {"wk", m.usage.Weekly}}
}

// usageWarning is the tab bar's ` · 5h NN% · wk NN%`: each window at usageWarnPct
// or more and not yet reset, error-styled from usageErrPct; "" with no good read
// or nothing over.
func (m Model) usageWarning() string {
	var s string
	for _, w := range m.usageWindows() {
		if w.win == nil || w.win.Pct < usageWarnPct || !w.win.ResetsAt.IsZero() && clock().After(w.win.ResetsAt) {
			continue // a window past its reset no longer holds that % (FR7)
		}
		st := usageWarnSty
		if w.win.Pct >= usageErrPct {
			st = usageErrSty
		}
		s += dimSt.Render(" · ") + st.Render(fmt.Sprintf("%s %d%%", w.label, int(w.win.Pct)))
	}
	return s
}

// usageBand is the Stats tab's Plan usage line: each window's % and reset time,
// "reset" once past it, dimmed with "as of HH:MM" when stale (FR7, FR10/11);
// with no good read ever, "usage unavailable: <reason>" (FR8, FR36).
func (m Model) usageBand() string {
	switch {
	case m.usageAt.IsZero() && m.usageErr != nil:
		return warnSt.Render("usage unavailable: " + m.usageErr.Error())
	case m.usageAt.IsZero() && m.usageRead == nil:
		return warnSt.Render("usage unavailable")
	case m.usageAt.IsZero():
		return dimSt.Render("reading plan usage…")
	}
	now := clock()
	stale := m.usageErr != nil || now.Sub(m.usageAt) > usageStale
	var parts []string
	for _, w := range m.usageWindows() {
		switch {
		case w.win == nil:
		case w.win.ResetsAt.IsZero():
			parts = append(parts, fmt.Sprintf("%s %d%%", w.label, int(w.win.Pct)))
		case now.After(w.win.ResetsAt):
			parts = append(parts, w.label+" reset")
		default:
			at := w.win.ResetsAt.Local()
			layout := "Jan 2 15:04"
			if y, mo, d := now.Date(); at.Year() == y && at.Month() == mo && at.Day() == d {
				layout = "15:04"
			}
			parts = append(parts, fmt.Sprintf("%s %d%% (resets %s)", w.label, int(w.win.Pct), at.Format(layout)))
		}
	}
	s := strings.Join(parts, " · ")
	if stale {
		return dimSt.Render(s + " · as of " + m.usageAt.Format("15:04"))
	}
	return s
}

// backupFailed reports whether the latest backup.* event is backup.failed (D5). The digest
// holds the whole log's backup events, so it survives a restart.
func (m Model) backupFailed() bool {
	for i := len(m.digest) - 1; i >= 0; i-- {
		switch m.digest[i].Msg {
		case "backup.failed":
			return true
		case "backup.pushed":
			return false
		}
	}
	return false
}

// backupMark is the tab bar's `backup failed (see Logs) · ` while the latest backup push
// failed; the error is on the backup.failed event in Logs.
func (m Model) backupMark() string {
	if !m.backupFailed() {
		return ""
	}
	return warnSt.Render("backup failed (see Logs)") + dimSt.Render(" · ")
}
