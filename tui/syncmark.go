package tui

import (
	"jayulabs.org/mugicrew/eventlog"
)

// syncStatus is the latest sync attempt in the digest; none on a graph with no sync remote.
func (m Model) syncStatus() eventlog.SyncStatus {
	if !m.syncRemote {
		return eventlog.SyncStatus{}
	}
	return eventlog.SyncStatusOf(m.digest)
}

// syncMark is the tab bar's one sync mark, from the latest attempt (ADR 0446 §8, ADR 0451
// §6, ADR 0468 §2): a held conflict or skew, a repair failure or a failed sync, "" otherwise.
func (m Model) syncMark() string {
	text := m.syncStatus().Mark()
	if text == "" {
		return ""
	}
	return warnSt.Render(text) + dimSt.Render(" · ")
}
