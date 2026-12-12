package bd

import (
	"strings"

	"jayulabs.org/mugicrew/contract"
)

// RejectReason is a Signal reject's close reason, shared by the TUI's z and `mugicrew
// signal reject`: bare rejected for a blank input, rejected: <typed> otherwise, and a
// typed text already starting with rejected as given.
func RejectReason(typed string) string {
	typed = strings.TrimSpace(typed)
	switch {
	case typed == "":
		return RejectedReason
	case strings.HasPrefix(strings.ToLower(typed), RejectedReason):
		return typed
	}
	return RejectedReason + ": " + typed
}

// Rejectable is the reject gate: an open, unclaimed Signal. A claimed or in-progress one
// is a live session's or another actor's to close.
func Rejectable(b Bead) bool {
	return b.Kind == contract.KindSignal && b.Status == "open" && b.Assignee == ""
}
