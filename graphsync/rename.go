package graphsync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/cfglayer"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/liveness"
)

// Seams a test replaces: bd rename as its own process, the live-session check, and
// the branch rename across the repos a Workspace declares.
var (
	renameBead   = runRename
	aliveBeads   = liveness.Alive
	renameBranch = renameBranches
)

// Renamed is what a Rename moved: the collided id and the id it took, each renamed
// bead as old, new (deepest first), and, when the sync after it still held, the beads
// edited on both Devices that the hold now stands on.
type Renamed struct {
	Old, New string
	Beads    [][2]string
	Held     []string
}

// branchKinds are the local branches that carry a bead's id.
var branchKinds = []string{"effort", "chart", "checkpoint"}

// Rename is `mugicrew sync --rename <id>` (ADR 0453): it recovers a child id minted
// on two Devices by renaming this Device's child and its subtree to the next id free on
// both sides, deepest first and the collided bead last, repairing what bd rename
// misses and moving the local branches; then it syncs. It refuses, before writing,
// an id the diff from the merge base does not show as added on both Devices, and a
// subtree some session is live on. An interrupted run is finished by running it again:
// the collision stays listed until the last rename. If edited-on-both beads are also in
// conflict the rename is kept and Held names them; the sync's own Failed outcome is
// returned.
func Rename(beadsDir, trigger, id string) (Outcome, Result, *Renamed, error) {
	s, out, err := open(beadsDir, trigger, false)
	if s == nil {
		return out, Result{}, nil, err
	}
	pw := s.creds.Password
	r, err := s.renameSubtree(id)
	s.lock.Close()
	if err != nil {
		var refused *ResolveRefused
		if errors.As(err, &refused) {
			return Failed, Result{}, r, err
		}
		o, res, e := unrecorded(trigger, eventlog.SyncTransient, err, pw)
		return o, res, r, e
	}
	o, res, err := Sync(beadsDir, trigger)
	var se *Error
	if errors.As(err, &se) && se.Class == eventlog.SyncConflict {
		if l, lerr := List(beadsDir); lerr == nil {
			r.Held = l.EditBeads()
		}
	}
	return o, res, r, err
}

// renameSubtree is Rename's work under the sync lock.
func (s *session) renameSubtree(id string) (*Renamed, error) {
	dir := s.beadsDir
	parent, ok := parentOf(id)
	if !ok {
		return nil, &ResolveRefused{"sync: " + id + " is a top-level id; top-level ids never collide, so there is nothing to rename"}
	}
	if _, err := backup.SQL(dir, prepareBatch); err != nil {
		return nil, err
	}
	if res, err := s.finishCollided(id); res != nil || err != nil {
		return res, err
	}
	twice, err := mintedTwice(dir, id)
	if err != nil {
		return nil, err
	}
	if !twice {
		return nil, &ResolveRefused{"sync: " + id + " was not minted on both Devices (the diff from the merge base does not show it added on both); nothing renamed. A re-run finishes only a rename that stopped part way"}
	}
	ids, err := subtree(dir, id)
	if err != nil {
		return nil, err
	}
	live := aliveBeads(ids)
	var busy []string
	for _, b := range ids {
		if live[b] {
			busy = append(busy, b)
		}
	}
	if len(busy) > 0 {
		return nil, &ResolveRefused{"sync: a session is live on " + strings.Join(busy, ", ") + "; end it before renaming"}
	}
	next, err := nextChild(dir, parent)
	if err != nil {
		return nil, err
	}
	res := &Renamed{Old: id, New: next}
	// A run that stopped between bd rename and its repair left a bead under next that
	// is gone from the old subtree; the repair is idempotent, so apply it to each.
	if err := s.repairRenamed(next, id, ids); err != nil {
		return res, err
	}
	for _, old := range ids {
		nw := next + strings.TrimPrefix(old, id)
		if old == id {
			// The collision is gone once bd rename lands, so a re-run could not find it:
			// the marker lets that re-run finish this bead's repair.
			if err := writeRenameMarker(markerPath(), id, nw); err != nil {
				return res, err
			}
		}
		if err := renameBranch(old, nw); err != nil {
			return res, fmt.Errorf("sync: renaming %s's branches: %w", old, err)
		}
		if err := renameBead(dir, old, nw); err != nil {
			return res, fmt.Errorf("sync: bd rename %s %s: %w", old, nw, err)
		}
		if _, err := backup.SQL(dir, repairSQL(old, nw)); err != nil {
			return res, fmt.Errorf("sync: repairing what bd rename missed for %s: %w", old, err)
		}
		if old == id {
			_ = os.Remove(markerPath())
		}
		res.Beads = append(res.Beads, [2]string{old, nw})
	}
	return res, nil
}

// markerPath is the Device-local marker of a collided bead's rename in flight, beside
// the sync lock.
func markerPath() string {
	common, err := commonDir()
	if err != nil {
		return ""
	}
	return filepath.Join(common, "mugicrew", "rename-pending")
}

func writeRenameMarker(path, old, nw string) error {
	if path == "" {
		return errors.New("sync: no git common dir to hold the rename marker")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(old+" "+nw+"\n"), 0o644)
}

// finishCollided finishes the last step of a run that stopped after the collided bead's
// bd rename: its marker names old and new, and new is in the graph with old gone. It returns nil when
// there is nothing to finish (no marker for id, or bd rename never landed).
func (s *session) finishCollided(id string) (*Renamed, error) {
	path := markerPath()
	raw, err := os.ReadFile(path)
	if path == "" || err != nil {
		return nil, nil
	}
	f := strings.Fields(string(raw))
	if len(f) != 2 || f[0] != id {
		return nil, nil
	}
	nw := f[1]
	// new present and old absent: if old is still there, bd rename never ran and new is
	// another Device's bead, so the marker is stale.
	present := func(want string) (bool, error) {
		rows, err := backup.Query(s.beadsDir, "select id from issues where id = "+backup.Quote(want))
		if err != nil {
			return false, err
		}
		return len(rows) > 0 && len(rows[0]) > 0 && rows[0][0] == want, nil
	}
	newHere, err := present(nw)
	if err != nil {
		return nil, err
	}
	oldHere, err := present(id)
	if err != nil {
		return nil, err
	}
	if oldHere {
		_ = os.Remove(path)
		return nil, nil
	}
	if !newHere {
		return nil, nil
	}
	res := &Renamed{Old: id, New: nw}
	if err := renameBranch(id, nw); err != nil {
		return res, fmt.Errorf("sync: renaming %s's branches: %w", id, err)
	}
	if _, err := backup.SQL(s.beadsDir, repairSQL(id, nw)); err != nil {
		return res, fmt.Errorf("sync: repairing what bd rename missed for %s: %w", id, err)
	}
	_ = os.Remove(path)
	res.Beads = [][2]string{{id, nw}}
	return res, nil
}

// repairRenamed re-applies the repair for every bead already under next whose old id
// (the same suffix under id) is no longer in the graph: what an interrupted run renamed.
func (s *session) repairRenamed(next, id string, ids []string) error {
	rows, err := backup.Query(s.beadsDir, "select id from issues where left(id, "+strconv.Itoa(len(next)+1)+") = "+
		backup.Quote(next+".")+" or id = "+backup.Quote(next))
	if err != nil {
		return err
	}
	present := map[string]bool{}
	for _, b := range ids {
		present[b] = true
	}
	for _, r := range rows {
		if len(r) == 0 || r[0] == "" {
			continue
		}
		old := id + strings.TrimPrefix(r[0], next)
		if present[old] {
			continue
		}
		if _, err := backup.SQL(s.beadsDir, repairSQL(old, r[0])); err != nil {
			return fmt.Errorf("sync: repairing what bd rename missed for %s: %w", old, err)
		}
	}
	return nil
}

// parentOf is id's parent: its id up to the last dot.
func parentOf(id string) (string, bool) {
	i := strings.LastIndex(id, ".")
	if i <= 0 {
		return "", false
	}
	return id[:i], true
}

// mintedTwice reports whether the diff from the merge base shows id added on both
// local main and the remote's main. The fetch has run.
func mintedTwice(beadsDir, id string) (bool, error) {
	added := func(to string) string {
		return "(select count(*) from dolt_diff(DOLT_MERGE_BASE('main', '" + remoteMain + "'), '" + to +
			"', 'issues') where diff_type = 'added' and to_id = " + backup.Quote(id) + ")"
	}
	rows, err := backup.Query(beadsDir, "select "+added("main")+" as ours, "+added(remoteMain)+" as theirs")
	if err != nil {
		return false, err
	}
	if len(rows) == 0 || len(rows[0]) < 2 {
		return false, fmt.Errorf("sync: unreadable collision check for %s", id)
	}
	return rows[0][0] != "0" && rows[0][1] != "0", nil
}

// subtree is id and every bead under it, deepest first and id last.
func subtree(beadsDir, id string) ([]string, error) {
	rows, err := backup.Query(beadsDir, "select id from issues where id = "+backup.Quote(id)+
		" or left(id, "+strconv.Itoa(len(id)+1)+") = "+backup.Quote(id+"."))
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, r := range rows {
		if len(r) > 0 && r[0] != "" {
			ids = append(ids, r[0])
		}
	}
	sort.SliceStable(ids, func(i, j int) bool {
		di, dj := strings.Count(ids[i], "."), strings.Count(ids[j], ".")
		if di != dj {
			return di > dj
		}
		return ids[i] < ids[j]
	})
	if len(ids) == 0 || ids[len(ids)-1] != id {
		return nil, fmt.Errorf("sync: %s is not in this graph", id)
	}
	return ids, nil
}

// nextChild is the id one past the highest direct child of parent on local main and on
// the remote's main, and past both child counters.
func nextChild(beadsDir, parent string) (string, error) {
	p, n := backup.Quote(parent), strconv.Itoa(len(parent)+1)
	direct := func(as string) string {
		return "select id as v from issues" + as + " where left(id, " + n + ") = " + backup.Quote(parent+".") +
			" and locate('.', substr(id, " + strconv.Itoa(len(parent)+2) + ")) = 0"
	}
	counter := func(as string) string {
		return "select cast(last_child as char) as v from child_counters" + as + " where parent_id = " + p
	}
	as := " as of '" + remoteMain + "'"
	rows, err := backup.Query(beadsDir, direct("")+" union all "+direct(as)+" union all "+counter("")+" union all "+counter(as))
	if err != nil {
		return "", err
	}
	top := 0
	for _, r := range rows {
		if len(r) == 0 {
			continue
		}
		v := strings.TrimPrefix(r[0], parent+".")
		if k, err := strconv.Atoi(v); err == nil && k > top {
			top = k
		}
	}
	return parent + "." + strconv.Itoa(top+1), nil
}

// reEsc writes id as a regular expression without a backslash: the dot in a class.
func reEsc(id string) string { return strings.ReplaceAll(id, ".", "[.]") }

// repairSQL is what bd rename misses for the bead renamed old to nw (ADR 0453 §6):
// labels on other beads that end in the old id; the old id as a whole token (not
// followed by a letter or digit) in comment text, close reasons and the bead's own
// description, notes, design and acceptance criteria; and its rows in events.
func repairSQL(old, nw string) string {
	q, n := backup.Quote(old), strconv.Itoa(len(old))
	pat, rep := backup.Quote(reEsc(old)+"([^A-Za-z0-9]|$)"), backup.Quote(nw+"$1")
	var b strings.Builder
	fmt.Fprintf(&b, "UPDATE labels SET label = CONCAT(LEFT(label, CHAR_LENGTH(label) - %s), %s) WHERE RIGHT(label, %s) = %s AND label NOT REGEXP %s;\n",
		n, backup.Quote(nw), n, q, backup.Quote("[A-Za-z0-9.-]"+reEsc(old)+"$"))
	text := func(table, col, where string) {
		fmt.Fprintf(&b, "UPDATE %[1]s SET %[2]s = REGEXP_REPLACE(%[2]s, %[3]s, %[4]s) WHERE %[2]s LIKE %[5]s%[6]s;\n",
			table, col, pat, rep, backup.Quote("%"+old+"%"), where)
	}
	text("comments", "text", "")
	text("issues", "close_reason", "")
	for _, col := range []string{"description", "notes", "design", "acceptance_criteria"} {
		text("issues", col, " AND id = "+backup.Quote(nw))
	}
	fmt.Fprintf(&b, "UPDATE events SET issue_id = %s WHERE issue_id = %s", backup.Quote(nw), q)
	return b.String()
}

// runRename runs bd rename as its own process against the graph.
func runRename(beadsDir, old, nw string) error {
	_, err := bd.RunAt(beadsDir, "rename", old, nw)
	return err
}

// renameBranches renames the local effort, chart and checkpoint branches carrying old
// in the cwd's repo and every declared repo; absent ones are skipped.
func renameBranches(old, nw string) error {
	repos := []git.Repo{git.Repo("")}
	if cfg := cfglayer.Repos("."); len(cfg) > 0 {
		root, err := git.RepoRoot()
		if err != nil {
			return err
		}
		for _, dir := range cfg {
			if p := filepath.Join(root, dir); git.IsRepoRoot(p) {
				repos = append(repos, git.Repo(p))
			}
		}
	}
	for _, r := range repos {
		for _, k := range branchKinds {
			if _, err := r.RenameBranch(git.BranchName(k, old), git.BranchName(k, nw)); err != nil {
				return err
			}
		}
	}
	return nil
}
