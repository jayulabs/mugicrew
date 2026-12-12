package bd

import (
	"fmt"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/contract"
)

// checkpointPrefix is an Errand's binding label: checkpoint:<id>. The binding is a link,
// never membership: no parent, no edge, and never in the body (ADR 0505).
const checkpointPrefix = "checkpoint:"

// BoundCheckpoint is the Checkpoint id b is bound to, read off its labels only; ok is
// false when it carries none.
func BoundCheckpoint(b Bead) (id string, ok bool) {
	for _, l := range b.Labels {
		if id, ok := strings.CutPrefix(l, checkpointPrefix); ok && id != "" {
			return id, true
		}
	}
	return "", false
}

// Rebind points Errand id's binding at checkpoint: it adds the new checkpoint: label
// first, then removes any other. A re-run that finds the new label already present writes nothing.
func Rebind(id, checkpoint string) error {
	b, err := Show(id)
	if err != nil {
		return err
	}
	want := checkpointPrefix + checkpoint
	if !slices.Contains(b.Labels, want) { // add first: a crash between the calls never leaves the Errand unbound
		if err := AddLabel(id, want); err != nil {
			return err
		}
	}
	for _, l := range b.Labels {
		if l != want && strings.HasPrefix(l, checkpointPrefix) {
			if err := RemoveLabel(id, l); err != nil {
				return err
			}
		}
	}
	return nil
}

// checkOpenCheckpoint refuses an --on target that is not an open Checkpoint, naming it and why.
func checkOpenCheckpoint(id string) error {
	b, err := Show(id)
	if err != nil {
		return fmt.Errorf("--on %s: %w", id, err)
	}
	if b.Kind != contract.KindCheckpoint {
		return fmt.Errorf("--on %s (%s) is a %s, not a Checkpoint", id, b.Title, b.Kind)
	}
	if !b.Unclosed() {
		return fmt.Errorf("--on %s (%s) is %s, not an open Checkpoint", id, b.Title, b.Status)
	}
	return nil
}

// OpenBoundErrands is every unclosed Errand bound to checkpoint, read by label, so a bound
// Errand with no ordering is included as is one also ordered against it.
func OpenBoundErrands(checkpoint string) ([]Bead, error) {
	bs, err := ListByLabel(checkpointPrefix + checkpoint)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(bs, func(b Bead) bool { return b.Kind != contract.KindErrand || !b.Unclosed() }), nil
}
