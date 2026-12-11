package chopper

import (
	"fmt"
	"log/slog"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/graphsync"
)

// HandoverClaim takes the claim holder has on b through graphsync.Handover and records one
// claim.handed_over (or claim.handover_failed) event. No Drafts are dropped: session.Start
// drops leftovers as on one Device (ADR 0059 §6).
func HandoverClaim(beadsDir string, b bd.Bead, holder string) (graphsync.HandoverOutcome, error) {
	out, err := graphsync.Handover(beadsDir, b.ID, holder, true)
	switch out {
	case graphsync.HandoverWon:
		slog.Info("claim.handed_over", append(eventlog.BeadAttrs(b), "holder", holder, "by", "human")...)
	case graphsync.HandoverLost, graphsync.HandoverFailed:
		slog.Error("claim.handover_failed", append(eventlog.BeadAttrs(b), "holder", holder, "by", "human", "err", fmt.Sprint(err))...)
	}
	return out, err
}
