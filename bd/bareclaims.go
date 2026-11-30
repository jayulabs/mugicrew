package bd

import "slices"

// InProgressAssignedTo lists the in_progress beads whose assignee is exactly name:
// the claims made under a bare user name before the Bead actor gained a Device
// (ADR 0376 §5). It reads the cwd's graph through the Core and filters by assignee in Go.
func InProgressAssignedTo(name string) ([]Bead, error) {
	bs, err := core.List(Query{Status: []string{"in_progress"}})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(bs, func(b Bead) bool { return b.Assignee != name }), nil
}

// ListByLabel lists the beads carrying label in bd's default open set (every non-closed
// status), through the Core on the cwd's graph.
func ListByLabel(label string) ([]Bead, error) { return core.List(Query{Label: label}) }
