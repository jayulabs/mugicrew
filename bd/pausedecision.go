package bd

import (
	"jayulabs.org/mugicrew/contract"
)

// PauseDir is the direction a pause request names: the TUI's p toggles by the label it
// sees, the pause and unpause verbs name theirs.
type PauseDir int

const (
	PauseToggle PauseDir = iota
	PausePause
	PauseUnpause
)

// PauseDecision is what a pause request does to one bead: a refusal, a no-op the request
// already holds, or the paused:manual write with the status suffix the TUI prints.
type PauseDecision struct {
	Refused string // the TUI's refusal words; nothing is written
	Noop    bool   // the bead is already so; nothing is written
	Unpause bool   // the write lifts paused:manual rather than adding it
	Suffix  string // the status suffix after "paused <id>" / "unpaused <id>"
}

// DecidePause is p's decision (ADR 0057 §6) shared with the pause and unpause verbs: it
// touches only paused:manual, refuses a closed bead, and words the suffix from the bead
// and anc, its nearest paused ancestor ("" for none), as seen at press time.
func DecidePause(b Bead, anc string, dir PauseDir) PauseDecision {
	if b.Status == "closed" {
		return PauseDecision{Refused: b.ID + ": closed beads are never dispatched"}
	}
	held := PausedBy(b, PausedManual)
	unpause := held
	switch dir {
	case PausePause:
		unpause = false
	case PauseUnpause:
		unpause = true
	}
	if unpause != held {
		return PauseDecision{Noop: true, Unpause: unpause}
	}
	d := PauseDecision{Unpause: unpause}
	if unpause {
		switch {
		case anc != "":
			d.Suffix = " — still paused via " + anc
		case b.Kind == contract.KindInitiative:
			d.Suffix = " — its member chains resume"
		case b.Container:
			d.Suffix = " — its members resume"
		}
		return d
	}
	if PausedBy(b, PausedForeignHold) {
		d.Suffix = " — foreign-hold stays until the loop lifts it"
	}
	switch {
	case b.Kind == contract.KindInitiative: // down every member chain, at any depth
		d.Suffix += " — its open member chains are out of dispatch too"
	case b.Container: // the pause cascades through membership (ADR 0081)
		d.Suffix += " — its open members are out of dispatch too"
		if b.Status == "in_progress" {
			d.Suffix += "; the running effort continues"
		}
	case b.Status == "in_progress":
		d.Suffix += " — the running effort continues"
	}
	return d
}
