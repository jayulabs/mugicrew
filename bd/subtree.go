package bd

import (
	"slices"
)

// Subtree is a bead's group head and everything under it (Graph's goto scope).
type Subtree struct {
	Head   string   // the group head: the container at the root of the parent chain, else the bead itself
	Self   bool     // the read self-scoped: the root is no container, so Head is the asked bead alone
	IDs    []string // every id in the head's subtree (E's set, Head included), closed ones too
	Beads  []Bead   // the subtree's beads fetched in full: IDs less those the snapshot already held
	Strays []string // fetched beads (or the head) whose parent chain does not end at Head: the depth guard's report
}

// ListSubtree reads the group of any member id in two bd calls: E (the skeleton read) names the head
// and the subtree's ids, then F (ListByID) fetches those not already in snapshot, which
// maps the caller's open/default beads by id. A root that is not a container gives a
// self-scope {id}. ok is false when E returns no rows: bd lacks the bead.
func ListSubtree(id string, snapshot map[string]Bead) (st Subtree, ok bool, err error) {
	sk, err := core.Skeleton()
	if err != nil {
		return Subtree{}, false, err
	}
	rows := subtreeRows(sk, id)
	if len(rows) == 0 {
		return Subtree{}, false, nil
	}
	return buildSubtree(id, rows, snapshot, ListByID)
}

func buildSubtree(id string, rows [][]string, snapshot map[string]Bead, fetch func([]string) ([]Bead, error)) (Subtree, bool, error) {
	var head, rootType string
	var ids []string
	for _, r := range rows {
		if len(r) < 2 {
			continue
		}
		if r[1] != "" { // only the root row carries its issue_type
			head, rootType = r[0], r[1]
		}
		if !slices.Contains(ids, r[0]) {
			ids = append(ids, r[0])
		}
	}
	self := head == "" || rootType != "epic"
	if self {
		head, ids = id, []string{id}
	}
	var need []string
	for _, i := range ids {
		if _, held := snapshot[i]; !held {
			need = append(need, i)
		}
	}
	beads, err := fetch(need)
	if err != nil {
		return Subtree{}, true, err
	}
	return Subtree{Head: head, Self: self, IDs: ids, Beads: beads, Strays: strays(head, ids, beads, snapshot)}, true, nil
}

// strays flags what breaks the two-edge assumption: a head with a parent of its own, and a
// fetched bead whose parent chain ends somewhere other than head. It reports, never refetches.
func strays(head string, ids []string, fetched []Bead, snapshot map[string]Bead) []string {
	known := make(map[string]Bead, len(snapshot)+len(fetched))
	for k, b := range snapshot {
		known[k] = b
	}
	for _, b := range fetched {
		known[b.ID] = b
	}
	var out []string
	if h, ok := known[head]; ok && h.Parent != "" && len(ids) > 1 { // a self-scope bead may have any parent
		out = append(out, head)
	}
	for _, b := range fetched {
		if b.ID == head {
			continue
		}
		p := b.Parent
		for hops := 0; ; hops++ {
			pb, loaded := known[p]
			if p == head || (!loaded && slices.Contains(ids, p)) {
				break // reached the head, or a subtree member not loaded to follow further
			}
			if p == "" || !loaded || hops > len(ids) {
				out = append(out, b.ID)
				break
			}
			p = pb.Parent
		}
	}
	return out
}
