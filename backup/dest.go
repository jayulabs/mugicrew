package backup

import (
	"fmt"
	"strings"
)

// EmptyRootHash is the hash of Dolt's empty root value (a database with no tables, not even a
// system-table row), on the pinned dolt 2.3.4. It is shared by every dolt init and CREATE
// DATABASE; their commit hashes are not.
const EmptyRootHash = "vt5n73lho7q40t91ucetlr9qv4eqhasl"

// destState is what classifyDest found at a ref.
type destState int

const (
	destAbsent destState = iota // the ref does not exist
	destEmpty                   // the ref is Dolt's empty starting commit: no parent, no tables
	destOther                   // anything else
)

// classifyDest classifies ref (spelled <remote>/<branch>, never with the remotes/ prefix, which
// dolt_hashof_db and hashof reject) in the dolt working directory dir. For destEmpty it also
// returns the head's hash. The structural reads run only after the presence check, because they
// error on an absent ref. "No parent" is the head's own parents column, never a count of
// dolt_log (1 for history cut at a shallow clone's depth) and never dolt_commit_ancestors
// (errors in a shallow clone); "no tables" is the empty-root hash, not SHOW TABLES AS OF (a root
// holding only dolt_ignore rows passes it). The commit's message and author are never read.
func classifyDest(dir, ref string) (destState, string, error) {
	out, err := Dolt(dir, nil, "branch", "-r")
	if err != nil {
		return destAbsent, "", err
	}
	want := "remotes/" + ref
	found := false
	for _, l := range strings.Split(out, "\n") {
		if strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(l), "* ")) == want {
			found = true
		}
	}
	if !found {
		return destAbsent, "", nil
	}
	return classifyRef(dir, ref)
}

// classifyRef is classifyDest's structural half, for a ref known to exist (a clone's own main): it
// classifies it as destEmpty (with the head's hash) or destOther, and errors on an absent ref.
func classifyRef(dir, ref string) (destState, string, error) {
	q := Quote(ref)
	csv, err := Dolt(dir, nil, "sql", "-r", "csv", "-q",
		"select dolt_hashof_db("+q+") as root, hashof("+q+") as head, "+
			"(select parents from dolt_log("+q+", '--parents') limit 1) as parents")
	if err != nil {
		return destAbsent, "", fmt.Errorf("read %s: %w", ref, err)
	}
	rows, err := ParseRows(csv)
	if err != nil || len(rows) == 0 || len(rows[0]) != 3 {
		return destAbsent, "", fmt.Errorf("read %s: unreadable output %q", ref, csv)
	}
	root, head, parents := rows[0][0], rows[0][1], rows[0][2]
	if parents == "" && root == EmptyRootHash {
		return destEmpty, head, nil
	}
	return destOther, head, nil
}
