package bd

import (
	"fmt"
	"slices"

	"jayulabs.org/mugicrew/contract"
)

// spineRow is one spine-candidate edge with both ends' status and kind: label: from depends on to, via typ.
type spineRow struct{ from, to, typ, fromStatus, toStatus, fromLabel, toLabel string }

// Spine is target's spine (ADR 0281): every bead id on it, sorted, and whether
// any is unclosed (a Draft or blocked bead counts, as Unclosed does).
func Spine(target string) (ids []string, open bool, err error) {
	sk, err := core.Skeleton()
	if err != nil {
		return nil, false, fmt.Errorf("bd: read spine edges: %w", err)
	}
	ids, open = spineOf(target, spineRows(sk, target))
	return ids, open, nil
}

// spineOf is Spine's pure walk over parsed rows, table-testable without bd.
func spineOf(target string, rows []spineRow) (ids []string, open bool) {
	status, kind := map[string]string{}, map[string]contract.Kind{}
	note := func(id, st, label string) {
		status[id] = st
		if _, ok := kind[id]; !ok { // the first row's kind: label wins
			kind[id] = kindFromLabels([]string{label})
		}
	}
	for _, r := range rows {
		note(r.from, r.fromStatus, r.fromLabel)
		note(r.to, r.toStatus, r.toLabel)
	}
	// follows: the closure rule, either direction.
	follows := func(r spineRow) bool {
		switch r.typ {
		case "caused-by", "parent-child":
			return kind[r.from] != contract.KindInitiative && kind[r.to] != contract.KindInitiative
		case "related":
			return kind[r.from] == contract.KindRollback || kind[r.from] == contract.KindPivot || kind[r.from] == contract.KindRemnant
		case "discovered-from":
			return kind[r.from] == contract.KindPivot
		}
		return false
	}
	// ponytail: walk rescans every row per visited node, O(spine × rows); an adjacency map if it outgrows ~0.03 s.
	spine := map[string]bool{}
	var walk func(id string)
	walk = func(id string) {
		if spine[id] {
			return
		}
		spine[id] = true
		for _, r := range rows {
			if !follows(r) {
				continue
			}
			if r.from == id {
				walk(r.to)
			} else if r.to == id {
				walk(r.from)
			}
		}
	}
	if kind[target] == contract.KindInitiative {
		spine[target] = true
		for _, r := range rows {
			switch {
			case r.typ == "parent-child" && r.to == target:
				walk(r.from)
			case r.typ == "caused-by" && r.from == target && kind[r.to] == contract.KindSignal:
				spine[r.to] = true
			}
		}
	} else {
		walk(target)
	}
	ids = make([]string, 0, len(spine))
	for id := range spine {
		ids = append(ids, id)
		open = open || status[id] != "closed"
	}
	slices.Sort(ids)
	return ids, open
}
