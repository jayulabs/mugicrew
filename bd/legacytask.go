package bd

import (
	"fmt"
	"slices"

	"jayulabs.org/mugicrew/contract"
)

// LegacyTaskLabel is the pre-rename kind label (ADR 0354); LegacyTaskBeads finds
// what still carries it and RelabelLegacyTasks moves it to kind:errand (ADR 0355).
const LegacyTaskLabel = "kind:task"

// LegacyTaskBeads lists the beads still labelled kind:task in every status, closed
// ones included. Doctor, the loop's start refusal and the TUI dispatch all read it,
// so the three agree. dir is where bd resolves the graph from ("" for this cwd).
func LegacyTaskBeads(dir string) ([]Bead, error) {
	var bs []Bead
	var err error
	if dir == "" {
		bs, err = core.List(Query{All: true, Label: LegacyTaskLabel})
	} else { // the Core has no directory argument
		var out string
		if out, err = runIn(dir, "list", "--all", "-n", "0", "--label", LegacyTaskLabel, "--json"); err == nil {
			bs, err = parseBeads([]byte(out))
		}
	}
	if err != nil {
		return nil, err
	}
	// bd's label filter is the source; this keeps the answer exact if it ever widens.
	return slices.DeleteFunc(bs, func(b Bead) bool { return !b.HasLabel(LegacyTaskLabel) }), nil
}

// RelabelLegacyTasks gives every kind:task bead kind:errand and drops kind:task, in
// place and whatever its status, returning how many it changed. Per bead it adds
// kind:errand when absent, then removes kind:task: label calls only, so closed_at, the
// claim and the body are left alone (ADR 0355). An interrupted run leaves a bead with
// both labels, which the next run lists and finishes.
func RelabelLegacyTasks() (int, error) {
	beads, err := LegacyTaskBeads("")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, b := range beads {
		errandLabel := "kind:" + string(contract.KindErrand)
		if !b.HasLabel(errandLabel) {
			if err := core.AddLabels(b.ID, errandLabel); err != nil {
				return n, fmt.Errorf("relabel %s: %w", b.ID, err)
			}
		}
		if err := core.RemoveLabel([]string{b.ID}, LegacyTaskLabel); err != nil {
			return n, fmt.Errorf("relabel %s: %w", b.ID, err)
		}
		n++
	}
	return n, nil
}

// RefuseLegacyTasks is the loop's start check and the TUI's dispatch check: nil when
// no bead carries kind:task, else an error naming the count and `mugicrew doctor fix`
// (ADR 0355). It only reads; relabelling unasked would write to the graph. It has no
// version flag, so a bead an old binary files after the cutover is caught too.
func RefuseLegacyTasks(dir string) error {
	beads, err := LegacyTaskBeads(dir)
	if err != nil {
		return err
	}
	if len(beads) == 0 {
		return nil
	}
	return fmt.Errorf("%d bead(s) still labelled kind:task, which mugicrew no longer reads: run `mugicrew doctor fix` to relabel them kind:errand", len(beads))
}
