package jinbe

import (
	"log/slog"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/eventlog"
)

// editShared edits the body of a bead more than one jinbe handler writes, under the land
// lock (ADR 0430, mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…, §1, widened by
// ADR 0429, mugicrew-a-guard-or-body-two-held-claims-write-takes-the-land-lock). It re-reads
// the bead with Show inside the lock, so a line another handler wrote since the caller's own
// read survives, applies edit, and writes the result through SetDescription under the lock's
// token. edit returns the next body and whether to write it: false writes nothing. The body
// written, or the current body when nothing was, comes back.
//
// The multi-writer bodies: the container's Rate limited:, Close-outs due/failing: and
// Anchor: lines and their clearing on a closed container; the Landing's body; an MR Watch's
// body; a closed Forge Review's mark and award lines; an Approval's MR:/MR link: lines (OpenApprovalMR) and its undraft close (closeApprovalApproved).
//
// It is never called while the land lock is held, only after lg.land and the git operations
// have returned: the lock is not reentrant.
func editShared(id string, edit func(body string) (string, bool)) (string, error) {
	return editSharedBead(id, func(b bd.Bead) (string, bool) { return edit(b.Description) })
}

// editSharedBead is editShared with the whole re-read bead handed to edit, for an edit that
// depends on its status: a Landing's marker writes nothing once the Landing is closed.
func editSharedBead(id string, edit func(b bd.Bead) (string, bool)) (string, error) {
	var written string
	err := bd.WithLandLock(func(land bd.Serializer) error {
		b, err := bd.Show(id)
		if err != nil {
			return err
		}
		next, ok := edit(b)
		if !ok {
			written = b.Description
			return nil
		}
		if err := bd.SetDescription(id, next, land); err != nil {
			return err
		}
		written = next
		return nil
	})
	return written, err
}

// changed adapts a body edit to editShared's form: the next body, and whether it differs.
func changed(edit func(body string) string) func(string) (string, bool) {
	return func(cur string) (string, bool) {
		next := edit(cur)
		return next, next != cur
	}
}

// bodyForm is how a handler writes one edit of a bead's body: sharedForm for a multi-writer
// body (the Landing's, an MR Watch's), or viaSer for the bead one handler writes.
// A helper two legs share takes the form from its caller, so each
// leg keeps its own. edit maps the current body to the next; b's body is kept current.
type bodyForm func(b *bd.Bead, edit func(body string) string) error

// sharedForm writes through editShared, under the land lock, over the re-read body: a line
// another handler wrote since b was read survives, and an edit that changes nothing writes
// nothing.
func sharedForm(b *bd.Bead, edit func(body string) string) error {
	body, err := editShared(b.ID, changed(edit))
	if err == nil {
		b.Description = body
	}
	return err
}

// viaSer writes edit over b's own copy of the body: through SetDescription under ser.
func viaSer(ser bd.Serializer) bodyForm {
	return func(b *bd.Bead, edit func(body string) string) error {
		body := edit(b.Description)
		if body == b.Description {
			return nil
		}
		if err := bd.SetDescription(b.ID, body, ser); err != nil {
			return err
		}
		b.Description = body
		return nil
	}
}

// lineSetter sets b's body line under key unless it has one: setLineShared for a multi-writer
// body, lineVia(ser) otherwise.
type lineSetter func(b *bd.Bead, key, line string) error

func lineVia(ser bd.Serializer) lineSetter {
	return func(b *bd.Bead, key, line string) error { return setLine(b, ser, key, line) }
}

// writeUnclosedSharedMarker is writeSharedMarker for the Landing or an MR Watch, writing nothing
// once the bead is closed: a cleanup after the pass that closed it leaves the body as the pass closed it
// (ADR 0430, mugicrew-jinbe-s-multi-writer-bodies-take-the-land-lock…, §2).
func writeUnclosedSharedMarker(b bd.Bead, edit func(body string) string) {
	_, err := editSharedBead(b.ID, func(cur bd.Bead) (string, bool) {
		if !cur.Unclosed() {
			return cur.Description, false
		}
		return changed(edit)(cur.Description)
	})
	if err != nil {
		slog.Warn("land.dedup_write_failed", append(eventlog.BeadAttrs(b), "err", err)...)
	}
}
