package tui

import (
	"slices"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/loop"
)

// branchInputs adds the Device leg to a run-now verdict's inputs, on a graph with a sync
// remote only (Spec mc-wuaek.10 D9); a single-Device graph judges as before.
func (g graphData) branchInputs(in loop.Inputs) loop.Inputs {
	in.SyncHold = g.syncHold
	in.LandHold = g.landHold
	if g.syncRemote {
		in.Device, in.RemoteKnown = g.device, true
		in.Gates = g.pivotHost
	}
	return in
}

// pivotHost is the Checkpoint a loaded Pivot blocks, "" when the snapshot holds none.
func (g graphData) pivotHost(p bd.Bead) (string, error) {
	for _, c := range g.beads {
		if slices.Contains(c.BlockedBy, p.ID) && c.Container {
			return c.ID, nil
		}
	}
	return "", nil
}

// branchWhy is "branch on Device <x>" when b's work needs the branch of a container
// another Device stamped, else "". It reads the loaded snapshot only: no I/O, nothing written.
func (g graphData) branchWhy(b *bd.Bead) string {
	if !g.syncRemote {
		return ""
	}
	owner, err := bd.BranchOwnerOn(*b, g.device, bd.BranchResolver{
		Get:   func(id string) (bd.Bead, error) { return *g.beadByID(id), nil },
		Gates: g.pivotHost,
	})
	if err != nil || owner == "" {
		return ""
	}
	return bd.BranchOnLine(owner)
}
