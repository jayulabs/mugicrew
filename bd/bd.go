// Package bd is the choke point for bd CLI access (spec §3.1). Today it files a
// Signal; reads, edges, and spawnSuccessorIfAbsent (§4.3) grow here. Footguns
// live in this package, never at call sites. It has a second way out beside the
// bd CLI, DoltSQL (doltclient.go), the dolt CLI as a SQL client, for the two
// callers bd's ~10 s read cap cannot serve: the backup and the cold Graph-root
// scan (ADR 0477).
package bd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// run shells out to the bd CLI and returns trimmed stdout. Every bd call routes
// through here, so the §3.1 footguns are encapsulated in one place. A var so a
// test can fake the CLI and assert the argv a read sends.
var run = func(args ...string) (string, error) { return runIn("", args...) }

// runIn is run from dir ("" for this process's cwd). bd -C ignores an ambient
// BEADS_DIR, so a call that must resolve from a dir sets the cwd instead.
func runIn(dir string, args ...string) (string, error) {
	if sealed {
		return "", errSealed(args...)
	}
	if err := errUnpinned(args...); err != nil {
		return "", err
	}
	return retrying(func() (string, error) { return runOnce(dir, args...) })
}

// retrying runs once up to maxAttempts times, backing off between retryable failures.
func retrying(once func() (string, error)) (string, error) {
	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		var out string
		if out, err = once(); err == nil {
			return out, nil
		}
		if attempt == maxAttempts-1 || !retryable(err) {
			break
		}
		sleep(backoff(attempt))
	}
	return "", err
}

// runOnce is one bd exec; a var so a test fakes the process under the retry.
var runOnce = func(dir string, args ...string) (string, error) { return execBd(dir, args...) }

// ErrTimeout is what a bd call returns, wrapped, when it outlived the deadline
// SetDeadline set; the call's bd process was killed.
var ErrTimeout = errors.New("bd did not answer in time")

// deadline bounds every bd exec; zero, the default, is none. Only a short-lived
// verb such as mugicrew doctor sets it.
var deadline time.Duration

// SetDeadline bounds each later bd exec of this process to d (0 clears it).
func SetDeadline(d time.Duration) { deadline = d }

// bdCommand is bd with args plus the process-wide deadline, if any. The returned
// func cancels the deadline and reports whether it, not bd, ended the call.
func bdCommand(args ...string) (*exec.Cmd, func() (timedOut bool)) {
	if deadline <= 0 {
		return exec.Command("bd", args...), func() bool { return false }
	}
	ctx, cancel := context.WithTimeout(context.Background(), deadline)
	cmd := exec.CommandContext(ctx, "bd", args...)
	cmd.WaitDelay = time.Second // a bd child holding the pipe must not outlast the kill
	return cmd, func() bool {
		defer cancel()
		return ctx.Err() == context.DeadlineExceeded
	}
}

func timeoutErr(args []string) error {
	return fmt.Errorf("bd %s: %w", strings.Join(args, " "), ErrTimeout)
}

func execBd(dir string, args ...string) (string, error) {
	cmd, expired := bdCommand(args...)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // a loop's Ctrl-C drains; it must not kill an effort's bd write (ADR 0050)
	out, err := cmd.Output()
	if expired() && err != nil {
		return "", timeoutErr(args)
	}
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return "", fmt.Errorf("bd %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(string(ee.Stderr)))
		}
		return "", fmt.Errorf("bd %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}

func init() {
	git.SetBdReads(readGraphRoot, func() (string, error) {
		out, err := run("config", "get", "issue_prefix")
		if err != nil {
			return "", fmt.Errorf("bd: read issue_prefix: %w", err)
		}
		return out, nil
	})
}

// graphRootSQL is the Bead Graph's identity: its Dolt root commit hash, which
// survives a re-clone and differs between graphs sharing an issue_prefix
// (docs/research/stable-per-graph-identity-for-the-graph-trailer.md).
const graphRootSQL = "SELECT commit_hash FROM dolt_commit_ancestors WHERE parent_hash IS NULL"

// ErrGraphRootUnread is the retryable error GraphID returns when the Bead Graph's
// root could not be read (its check or its scan failed); it is git's sentinel, so
// a caller that imports only git can errors.Is it.
var ErrGraphRootUnread = git.ErrGraphRootUnread

// graphRowDDL is mugicrew_graph's one frozen shape (ADR 0480 (mugicrew-the-graph-id-is-read-from-a-
// committed-row…), Spec D2): never edited once shipped, created lazily beside bd's tables.
const graphRowDDL = `CREATE TABLE IF NOT EXISTS mugicrew_graph (
  k varchar(32) NOT NULL,
  v varchar(64) NOT NULL,
  PRIMARY KEY (k)
)`

// graphRowKey is the one fixed key the Graph id is stored under.
const graphRowKey = "graph_id"

const graphRowSQL = "SELECT v FROM mugicrew_graph WHERE k = '" + graphRowKey + "'"

// graphRowSeedSQL creates the table, inserts the row (a no-op when another Device
// already did: identical rows under one key merge clean) and commits it alone.
func graphRowSeedSQL(root string) string {
	return graphRowDDL + "; INSERT IGNORE INTO mugicrew_graph (k, v) VALUES ('" + graphRowKey + "', '" + root + "'); " +
		"CALL DOLT_ADD('mugicrew_graph'); CALL DOLT_COMMIT('-m', 'mugicrew: graph id')"
}

// graphRootCheckSQL confirms a root: one row with a NULL parent_hash.
func graphRootCheckSQL(root string) string {
	return "SELECT parent_hash FROM dolt_commit_ancestors WHERE commit_hash = '" + root + "'"
}

// wellFormedRoot is exactly 32 characters of Dolt's base32 alphabet (0-9a-v).
func wellFormedRoot(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'v') {
			return false
		}
	}
	return true
}

func unread(route string, err error) error {
	return fmt.Errorf("bd: read Bead Graph root (%s): %w: %w", route, ErrGraphRootUnread, err)
}

// ErrGraphIDMismatch is the hard, non-retryable error for a committed Graph id row that is
// not the store's root commit. It is not ErrGraphRootUnread: a wrong id would write wrong
// Graph: trailers, so nothing retries it.
var ErrGraphIDMismatch = errors.New("the committed Graph id is not this Bead Graph's root commit")

// RowState is what reading the Graph id row found.
type RowState int

const (
	RowConfirmed     RowState = iota // row present, confirmed against the root
	RowShallow                       // row present on a shallow store, trusted unchecked
	RowAbsent                        // no row, the root present: seedable
	RowAbsentBounded                 // no row on a shallow store: sync from a seeded copy or re-cut
	RowMismatch                      // row present, not the root commit
)

// StoreShallow reports whether beadsDir's store is a --depth copy (it holds ghostObjects.txt).
// A store it can't locate counts as shallow: the conservative side, which never hard-fails.
// A var so tests fake it.
var StoreShallow = func(dir string) bool {
	db, err := DoltDatabase(dir)
	if err != nil {
		return true
	}
	_, err = os.Stat(filepath.Join(dir, "dolt", db, ".dolt", "noms", "ghostObjects.txt"))
	return err == nil
}

func missingGraphTable(err error) bool {
	m := strings.ToLower(err.Error())
	return strings.Contains(m, "mugicrew_graph") && (strings.Contains(m, "not found") || strings.Contains(m, "doesn't exist"))
}

// readGraphRow is the committed row's value, "" when the table or the row is absent.
func readGraphRow() (string, error) {
	out, err := run("sql", "--csv", graphRowSQL)
	if err != nil {
		if missingGraphTable(err) {
			return "", nil
		}
		return "", unread("row", err)
	}
	rows := strings.Fields(out)
	if len(rows) < 2 {
		return "", nil
	}
	if len(rows) != 2 || !wellFormedRoot(rows[1]) {
		return "", fmt.Errorf("bd: the Graph id row is malformed: %q", out)
	}
	return rows[1], nil
}

// confirmRoot is the by-hash lookup: true when root is a commit with a NULL parent.
func confirmRoot(root string) (bool, error) {
	out, err := run("sql", "--csv", graphRootCheckSQL(root))
	if err != nil {
		return false, unread("check", err)
	}
	// bd renders a NULL cell as <nil>; anything but that one row is a miss.
	rows := strings.Fields(out)
	return len(rows) == 2 && rows[0] == "parent_hash" && rows[1] == "<nil>", nil
}

func mismatchErr(row, dir string) error {
	actual := "unread"
	if r, err := scanGraphRoot(dir); err == nil {
		actual = r
	}
	return fmt.Errorf("bd: %w: row %s, root %s", ErrGraphIDMismatch, row, actual)
}

// CheckGraphRow reads the row and grades it for doctor: the row (or the root named
// by a mismatch) and its state. A failed read is the retryable ErrGraphRootUnread.
func CheckGraphRow(dir string) (string, RowState, error) {
	row, err := readGraphRow()
	if err != nil {
		return "", RowAbsent, err
	}
	shallow := StoreShallow(dir)
	switch {
	case row == "" && shallow:
		return "", RowAbsentBounded, nil
	case row == "":
		return "", RowAbsent, nil
	case shallow:
		return row, RowShallow, nil
	}
	ok, err := confirmRoot(row)
	if err != nil {
		return "", RowAbsent, err
	}
	if !ok {
		return row, RowMismatch, nil
	}
	return row, RowConfirmed, nil
}

// GraphRoot is the cold scan with its dolt-client fallback, read only: the Bead Graph's
// root commit, for doctor to name beside a Graph id row that does not match it.
func GraphRoot(dir string) (string, error) { return scanGraphRoot(dir) }

// SeedGraphRoot is the cold scan with its dolt-client fallback, and commits the root it
// finds as the Graph id row. It sets no deadline of its own: a caller that armed
// SetDeadline or DoltDeadline (doctor) cuts it, so doctor's fix runs it in a process that
// did not. With no beads dir it only scans.
func SeedGraphRoot(dir string) (string, error) {
	root, err := scanGraphRoot(dir)
	if err != nil {
		return "", err
	}
	if dir != "" {
		if _, err := doltSQL(dir, graphRowSeedSQL(root)); err != nil && !strings.Contains(strings.ToLower(err.Error()), "nothing to commit") {
			return "", unread("seed", err)
		}
	}
	return root, nil
}

// confirmedRow is the row this process already confirmed against the root.
var (
	confirmedMu  sync.Mutex
	confirmedRow string
)

// readGraphRoot is the Bead Graph's Dolt root commit hash: the committed mugicrew_graph
// row. Absent with the root present, it seeds; absent on a shallow store, it is the
// retryable ErrGraphRootUnread. Once per process, on a non-shallow store, the row is
// confirmed by hash; a miss is the hard ErrGraphIDMismatch. With BEADS_DIR empty the store
// cannot be located, so whether it is shallow is unknowable and a confirm could misread a
// shallow store as a mismatch: the present row is returned unconfirmed (FR 21's check is
// skipped). Mugicrew's user verbs export BEADS_DIR, so this path is for a bare bd cwd only.
func readGraphRoot() (string, error) {
	dir := os.Getenv("BEADS_DIR")
	row, err := readGraphRow()
	if err != nil {
		return "", err
	}
	if row == "" {
		if dir != "" && StoreShallow(dir) {
			return "", unread("row", errors.New("no Graph id row on a shallow store"))
		}
		return SeedGraphRoot(dir)
	}
	confirmedMu.Lock()
	defer confirmedMu.Unlock()
	if confirmedRow == row || dir == "" || StoreShallow(dir) {
		return row, nil
	}
	ok, err := confirmRoot(row)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", mismatchErr(row, dir)
	}
	confirmedRow = row
	return row, nil
}

// doltSQL is the dolt-client seam, a var so tests fake it.
var doltSQL = DoltSQL

// isPoolReadTimeout reports bd's 10 s pool read timeout: the wrapped error text
// carries both "i/o timeout" and "invalid connection" (its "query error:" and
// "reading rows:" forms alike). It reads stderr, so it holds only while bd keeps
// the MySQL driver's default logger; graphroot_test.go pins the text.
func isPoolReadTimeout(err error) bool {
	s := err.Error()
	return strings.Contains(s, "i/o timeout") && strings.Contains(s, "invalid connection")
}

// scanGraphRoot is the cold scan of every Dolt commit for the NULL-parent one:
// through bd sql first, and only when bd's pool read timeout cuts that off, again
// through the dolt client against bd's sql-server (no deadline here; the server's
// read timeout bounds it). dir is the beads dir, empty when none resolves.
func scanGraphRoot(dir string) (string, error) {
	out, err := run("sql", "--csv", graphRootSQL)
	if err != nil {
		if dir == "" || !isPoolReadTimeout(err) {
			return "", unread("scan", err)
		}
		if out, err = doltSQL(dir, graphRootSQL); err != nil {
			return "", unread("scan (dolt client)", err)
		}
	}
	rows := strings.Fields(out) // header, then one hash per root commit
	if len(rows) != 2 {
		return "", fmt.Errorf("bd: returned %d Dolt root commits, want exactly 1: %q", max(len(rows)-1, 0), out)
	}
	return rows[1], nil
}

// unparentedSpec is the create for an unparented bead of kind: a Signal (chain head), a
// Rollback (leaf, ADR 0047 §3) or an Initiative (epic, s.Container), NoInherit set as on
// every create, so the one-kind-routing invariant holds by construction. The title is
// kind-prefix stripped (ADR 0097); with no parent, the event names the kind. prio, when
// set, is the bead's birth priority; ser is the create's read-then-create exclusion, nil
// for a plain insert.
func unparentedSpec(s Successor, title, description string, prio *int, ser Serializer) (CreateSpec, error) {
	s.Title, s.Description, s.Serializer = stripTitle(title, "kind", string(s.Kind)), description, ser
	spec, err := successorSpec("", s)
	if err != nil {
		return CreateSpec{}, err
	}
	spec.Priority = prio
	return spec, nil
}

// createUnparented runs unparentedSpec through the core.
func createUnparented(s Successor, title, description string, prio *int, ser Serializer) (string, error) {
	spec, err := unparentedSpec(s, title, description, prio, ser)
	if err != nil {
		return "", err
	}
	return core.Create(spec)
}

// NewSignal files a Signal as a chain head (spec §7.1): a kind:signal task with
// no parent. Returns the new bead ID.
func NewSignal(title, description string) (string, error) {
	return NewSignalAt(title, description, nil)
}

// NewSignalAt is NewSignal born at priority prio (bd 0-4); nil leaves bd's default.
func NewSignalAt(title, description string, prio *int) (string, error) {
	return createUnparented(Successor{Kind: contract.KindSignal}, title, description, prio, nil)
}

// OffshootOrder is which way an offshoot Signal is ordered against its cause's container.
type OffshootOrder int

const (
	// Unordered lays no order edge.
	Unordered OffshootOrder = iota
	// FollowUp is blocked by the container.
	FollowUp
	// Prerequisite blocks the container.
	Prerequisite
)

// NewOffshoot files an offshoot Signal as draftedBy's Draft in one atomic create (ADR 0267):
// discovered-from cause, plus an order edge against container (a blocks Dep for a follow-up, an
// Incoming blocks edge for a prerequisite) when order is not Unordered, and born a direct child
// of the Initiative parent when set (ADR 0348 §6, §7). ser serializes the placement read.
func NewOffshoot(title, body, draftedBy, cause, container string, order OffshootOrder, parent string, ser Serializer) (string, error) {
	s := Successor{Kind: contract.KindSignal, DraftedBy: draftedBy, Parent: parent, Title: stripTitle(title, "kind", string(contract.KindSignal)), Description: body, Serializer: ser}
	deps := []Edge{{Type: "discovered-from", To: cause}}
	if order == FollowUp {
		deps = append(deps, Edge{Type: "blocks", To: container})
	}
	spec, err := successorSpec("", s, deps...)
	if err != nil {
		return "", err
	}
	if order == Prerequisite {
		spec.Incoming = []Edge{{From: container, Type: "blocks"}}
	}
	return core.Create(spec)
}

// NewSignalWithRef is NewSignal carrying an external ref (a jira-<KEY> intake).
func NewSignalWithRef(title, description, ref string, ser Serializer) (string, error) {
	return createUnparented(Successor{Kind: contract.KindSignal, ExternalRef: ref}, title, description, nil, ser)
}

// NewDiscussion files a Robin discussion (ADR 0194 §5): an open, unparented
// kind:discussion task, a human action so not a Draft. Returns the new bead ID.
func NewDiscussion(title, description string) (string, error) {
	return createUnparented(Successor{Kind: contract.KindDiscussion}, title, description, nil, nil)
}

// NewInitiative starts an Initiative from the Initiatives tab: an open, unparented
// kind:initiative epic with no predecessor and its seed text verbatim as the body.
func NewInitiative(title, body, ref string) (string, error) {
	return NewInitiativeUnder(title, body, ref, nil, nil)
}

// NewInitiativeUnder is NewInitiative born at priority prio (nil leaves bd's default), its
// create serialized by s (a caller that read initiativesByRef first); nil s is a plain insert.
func NewInitiativeUnder(title, body, ref string, prio *int, s Serializer) (string, error) {
	id, err := createUnparented(Successor{Kind: contract.KindInitiative, Container: true, ExternalRef: ref}, title, body, prio, s)
	if err == nil {
		slog.Info("initiative.new", "bead", id, "kind", "initiative")
	}
	return id, err
}

// NewRollback files a human Rollback of a landed Checkpoint (ADR 0047 §3): an
// unparented kind:rollback task with one related edge to target, which rides the
// create (--deps related:), so the Rollback is born with its edge or not at all.
// Returns the new bead ID; on any error the ID is "".
//
// A nested target's context: and repo: labels are copied onto the Rollback, so the
// tick scan can hold it paused:context on drift (ADR 0158, 0167). An unstamped
// target adds no label. The caller passes the target it already loaded, so no read
// here can fail the human's action.
func NewRollback(title, body string, target Bead) (string, error) {
	return NewRollbackUnder(title, body, target, nil)
}

// NewRollbackUnder is NewRollback with the create serialized by s; nil s is a plain insert.
func NewRollbackUnder(title, body string, target Bead, s Serializer) (string, error) {
	return newRelated(Successor{Kind: contract.KindRollback}, title, body, target, true, s)
}

// newRelated files an unparented s bead and the related edge to target in the one
// bd create, copying target's context and repo stamp when stamp is set. An error
// returns id "".
func newRelated(s Successor, title, body string, target Bead, stamp bool, ser Serializer) (string, error) {
	if dir := RepoStampOf(target); stamp && dir != "" && ContextOf(target) != "" {
		s.Context, s.Repo = ContextOf(target), dir
	}
	spec, err := unparentedSpec(s, title, body, nil, ser)
	if err != nil {
		return "", err
	}
	spec.Deps = []Edge{{Type: "related", To: target.ID}}
	id, err := core.Create(spec)
	if err != nil {
		return "", err
	}
	return id, nil
}

// NewCheckup files a human Checkup on target (ADR 0272 §2), shaped like
// NewRollback: an unparented kind:checkup task, not a Draft, whose body names the
// target and carries problem when given, the related edge to target riding the create.
func NewCheckup(target Bead, problem string) (string, error) {
	return NewCheckupUnder(target, problem, nil)
}

// NewCheckupUnder is NewCheckup with the create serialized by s; nil s is a plain insert.
func NewCheckupUnder(target Bead, problem string, s Serializer) (string, error) {
	body := fmt.Sprintf("Target: %s (%s)", target.ID, target.Title)
	if problem != "" {
		body += "\n\nProblem: " + problem
	}
	return newRelated(Successor{Kind: contract.KindCheckup}, "Repair "+target.Title, body, target, true, s)
}

// NewRetrospective files a human Retrospective on a finished target: an unparented
// "Retrospective <title>" kind:discussion task, not a Draft, with the related edge to
// target riding the create, so it is born with the edge or not at all. It copies no
// context: or repo: label even from a stamped target: a stamp guards a bead that acts
// on a repo (ADR 0167), and a Retrospective only reads sessions and drafts Signals.
// spine is the target's spine ids. On any error the ID is "".
func NewRetrospective(target Bead, spine []string) (string, error) {
	body := "A Robin retrospective on " + target.ID + ", started from the TUI.\nTarget: " + target.ID + "\nSpine: " + strings.Join(spine, " ")
	return newRelated(Successor{Kind: contract.KindDiscussion}, "Retrospective "+target.Title, body, target, false, nil)
}

// OpenCheckupOn is target's open Checkup, if any (ADR 0272 §2: at most one): an
// unclosed kind:checkup bead with a related edge to target.
func OpenCheckupOn(target string) (Bead, bool, error) {
	open, err := OpenSet()
	if err != nil {
		return Bead{}, false, err
	}
	b, ok := openCheckupIn(open, target)
	return b, ok, nil
}

func openCheckupIn(beads []Bead, target string) (Bead, bool) {
	for _, b := range beads {
		if b.Kind == contract.KindCheckup && b.Open() && slices.Contains(b.Related, target) {
			return b, true
		}
	}
	return Bead{}, false
}

// cutBranch is the cut-at-SHA helper Jinbe's handOff uses; a var so a test fakes it.
var cutBranch = git.CutBranch

// CutCheckpoint is NewSurgery's fresh cut of checkpoint/<cp> at head. The contexts layer,
// which sits above bd, replaces it with the Device-stamping seam (Spec D8); this default is
// the bare cut.
var CutCheckpoint = func(cp, branch, head string, cut func(name, base string) (bool, error)) error {
	_, err := cut(branch, head)
	return err
}

// fetchBeforeCut brings main current before a branch cut, under push and gitlab; a var so a test fakes it.
var fetchBeforeCut = func() error { return git.Repo("").FetchMainlineBeforeCut() }

// NewSurgery files a human Surgery (Spec D3, ADR 0487): an unparented
// kind:checkpoint container with no caused-by edge (so SpecOf is not-found), its
// checkpoint/<id> branch cut at main HEAD's SHA with no anchor, and the
// kind:surgery leaf as its child. Both beads are born Drafts, each labelled
// drafted-by:<checkpoint>, so no loop tick sees a half-filed Surgery; one id-list
// publish batch then opens the Checkpoint and claims the Surgery, so it starts idle
// and never enters bd ready. Any failure from the Checkpoint create onward deletes
// the ids created so far and the cut branch: empty ids come back when nothing is
// left behind, otherwise the ids (and the branch checkpoint/<id>, named in the
// error) that remain.
// A non-empty initiative must be an open Initiative and files the Checkpoint as
// its member (--parent, still no caused-by edge); required (Require Initiatives)
// refuses an empty one. Both are checked before any create.
func NewSurgery(title, problem, initiative string, required bool) (surgeryID, checkpointID string, err error) {
	return NewSurgeryUnder(title, problem, initiative, required, nil)
}

// NewSurgeryUnder is NewSurgery with the Checkpoint create serialized by s when an Initiative was checked (s is ignored otherwise).
// The cleanup delete runs under s even with no Initiative (ADR 0070 serializes every Delete).
func NewSurgeryUnder(title, problem, initiative string, required bool, s Serializer) (surgeryID, checkpointID string, err error) {
	return NewSurgeryIn(title, problem, initiative, "", "", required, s)
}

// childRepoFor is the child repo at Workspace-root-relative dir; a var so a test fakes it.
var childRepoFor = func(dir string) (git.Repo, error) {
	root, err := git.RepoRoot()
	if err != nil {
		return "", err
	}
	return git.Repo(filepath.Join(root, dir)), nil
}

// fetchChildBeforeCut is fetchBeforeCut in a child repo; a var so a test fakes it.
var fetchChildBeforeCut = func(r git.Repo) error { return r.FetchMainlineBeforeCut() }

// NewSurgeryIn is NewSurgeryUnder for a Surgery that names a context (Spec D5, D6): a
// non-empty context puts context: on the Checkpoint's create, and a non-empty repoDir (a
// repo = context's dir; "" for a path = subtree context) also repo:<dir> and moves the
// fetch, the head read and the cut into that child repo. The caller has validated both.
func NewSurgeryIn(title, problem, initiative, context, repoDir string, required bool, s Serializer) (surgeryID, checkpointID string, err error) {
	if initiative == "" && required {
		return "", "", errors.New("surgery new: Require Initiatives is on — name an open Initiative (--initiative <id>)")
	}
	if initiative != "" {
		if err := requireOpenInitiative("surgery new", initiative); err != nil {
			return "", "", err
		}
	}
	// The cleanup delete always runs under s: ADR 0070 requires every Delete to be serialized,
	// guard read or not. Only the Checkpoint create below follows a guard read.
	cleanup := s
	if initiative == "" {
		s = nil // no guard read was made, so there is nothing to serialize against
	}
	var child git.Repo
	if repoDir != "" {
		if child, err = childRepoFor(repoDir); err != nil {
			return "", "", err
		}
		err = fetchChildBeforeCut(child)
	} else {
		err = fetchBeforeCut()
	}
	if err != nil { // before any create: a refused fetch leaves no orphan Checkpoint
		return "", "", err
	}
	var made []string
	undo := func(err error) (string, string, error) { return surgeryUndo(made, cleanup, err) }
	labels := []string{"kind:" + string(contract.KindCheckpoint)}
	if context != "" {
		labels = append(labels, contextPrefix+context)
		if repoDir != "" {
			labels = append(labels, repoPrefix+repoDir)
		}
	}
	cp, err := core.Create(CreateSpec{Type: "epic", Labels: labels, NoInherit: true, Deferred: true,
		Parent: initiative, Title: stripTitle(title, "kind", string(contract.KindCheckpoint)), Serializer: s})
	if err != nil {
		return undo(err)
	}
	made = append(made, cp)
	if err := core.AddLabels(cp, contract.DraftedBy(cp)); err != nil {
		return undo(err)
	}
	sg, err := SpawnChild(cp, Successor{Kind: contract.KindSurgery, Title: title, Description: problem, DraftedBy: cp})
	if err != nil {
		return undo(err)
	}
	made = append(made, sg)
	cut, headOf, trunk := cutBranch, git.Head, git.Mainline()
	if child != "" {
		cut, headOf, trunk = child.CutBranch, child.Head, child.Mainline()
	}
	sha, err := headOf(trunk)
	if err != nil {
		return undo(err)
	}
	if err := CutCheckpoint(cp, git.BranchName(string(contract.KindCheckpoint), cp), sha, cut); err != nil {
		return undo(err)
	}
	if _, err := PublishIDs([]string{cp, sg}, nil, []string{sg}); err != nil {
		return undo(err)
	}
	return sg, cp, nil
}

// BranchLeft is surgeryUndo's error when the beads are gone but the cut branch remains:
// no ids come back, yet the Surgery is not "nothing left" — the branch is a leftover.
type BranchLeft struct {
	Branch string
	Cause  error
}

func (e *BranchLeft) Error() string {
	return fmt.Sprintf("surgery new: %v (cleanup left branch %s)", e.Cause, e.Branch)
}

func (e *BranchLeft) Unwrap() error { return e.Cause }

// surgeryUndo is NewSurgery's cleanup: delete the ids made so far (the Checkpoint first)
// and the cut branch. Clean: ("", "", cause + " (nothing filed)"). Otherwise the ids still in the graph come
// back, and the error names what remains and why.
func surgeryUndo(made []string, s Serializer, cause error) (string, string, error) {
	nothing := fmt.Errorf("%w (nothing filed)", cause)
	if len(made) == 0 {
		return "", "", nothing
	}
	cp, sg := made[0], ""
	if len(made) > 1 {
		sg = made[1]
	}
	outs, err := DeleteDraftIDs(made, s)
	if err != nil {
		return sg, cp, fmt.Errorf("%w (cleanup failed: %v; branch %s may remain)", cause, err, git.BranchName(string(contract.KindCheckpoint), cp))
	}
	for _, o := range outs {
		if o.Err != nil { // the beads are gone; the cut branch remains
			return "", "", &BranchLeft{Branch: o.Branch, Cause: fmt.Errorf("%w; %v", cause, o.Err)}
		}
	}
	return "", "", nothing
}

// CarrierOf returns the live bead (open or Draft; `bd list` omits closed and
// superseded) carrying external ref ref: the kind:initiative bead first, else the
// kind:signal bead, never by result order (ADR 0006). ok is false when none does.
func CarrierOf(ref string) (b Bead, ok bool, err error) {
	beads, err := core.List(Query{ExternalRef: ref, Limit: defaultListCap})
	if err != nil {
		return Bead{}, false, err
	}
	for _, kind := range []contract.Kind{contract.KindInitiative, contract.KindSignal} {
		for _, c := range beads {
			if c.Kind == kind && c.ExternalRef == ref {
				return c, true, nil
			}
		}
	}
	return Bead{}, false, nil
}

// InitiativesByRef returns every kind:initiative bead, in any status, carrying
// external ref ref exactly (case-sensitive, as bd matches). Not CarrierOf, which
// skips closed beads; Enforce external ID's uniqueness spans closed Initiatives too.
func InitiativesByRef(ref string) ([]Bead, error) {
	beads, err := core.List(Query{ExternalRef: ref, All: true})
	if err != nil {
		return nil, err
	}
	var hits []Bead
	for _, b := range beads {
		if b.Kind == contract.KindInitiative && b.ExternalRef == ref {
			hits = append(hits, b)
		}
	}
	return hits, nil
}

// External-ref prefixes of a Latch: the key (a Jira key, a canonical MR) follows.
const (
	JiraLatchRefPrefix = "jira-latch-"
	MRLatchRefPrefix   = "gitlab-mr-latch-"
)

// LatchOf returns the live (open or Draft) kind:latch bead carrying external ref ref.
func LatchOf(ref string) (b Bead, ok bool, err error) {
	beads, err := core.List(Query{ExternalRef: ref, Limit: defaultListCap})
	if err != nil {
		return Bead{}, false, err
	}
	for _, c := range beads {
		if c.Kind == contract.KindLatch && c.ExternalRef == ref {
			return c, true, nil
		}
	}
	return Bead{}, false, nil
}

// NewLatch files an unparented kind:latch carrying ref, born blocking every bead in blocks
// (one Incoming blocks edge each) in one create, so no write leaves it blocking nothing; a
// non-empty draftedBy files it as that bead's Draft. The one-Latch-per-ref guard is the land
// lock (ADR 0459 §3): it re-reads LatchOf inside the lock, and when another writer filed a
// Latch on ref meanwhile it files nothing and returns that Latch's id with found true, so the
// caller lays the blocks edges outside the lock as for a Latch it found before. A lock timeout
// is an ordinary error. The caller's own LatchOf read stays before the lock, after any network
// read, and no caller holds the lock, so it never nests.
func NewLatch(title, body, ref, draftedBy string, blocks []string) (id string, found bool, err error) {
	err = WithLandLock(func(land Serializer) error {
		if l, ok, err := LatchOf(ref); err != nil {
			return err
		} else if ok {
			id, found = l.ID, true
			return nil
		}
		spec, err := unparentedSpec(Successor{Kind: contract.KindLatch, ExternalRef: ref, DraftedBy: draftedBy}, title, body, nil, land)
		if err != nil {
			return err
		}
		for _, b := range blocks {
			spec.Incoming = append(spec.Incoming, Edge{From: b, Type: "blocks"})
		}
		id, err = core.Create(spec)
		return err
	})
	if err != nil {
		return "", false, err
	}
	return id, found, nil
}

// ListAll returns every bead including closed lineage (`bd list --all`, spec
// §9.1: the Graph tab shows all kinds and states). `-n 0` lifts the default
// 50-row cap so the whole graph comes back.
func ListAll() ([]Bead, error) { return core.List(Query{All: true}) }

// ListByID fetches the beads with the given ids in the list row shape. Always
// --all (without it closed ids silently return nothing), never --brief
// (Approvals' commit and detail panes read Description); an id bd does not
// have is absent from the result (ADR 0232).
func ListByID(ids []string) ([]Bead, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return core.List(Query{All: true, IDs: ids})
}

// SearchClosed finds the closed beads whose title and id contain every word of
// words: `bd search` on the longest word (a multi-word bd search is a phrase
// match, and bd query cannot match inside an id), the remaining words matched
// client-side, then the hits fetched in full by id since search rows lack parent
// and dependencies (ADR 0232). Longest-first is a heuristic: it keeps the first
// read small.
func SearchClosed(words string) ([]Bead, error) {
	ws := strings.Fields(strings.ToLower(words))
	if len(ws) == 0 {
		return nil, nil
	}
	longest := slices.MaxFunc(ws, func(a, b string) int { return len(a) - len(b) })
	rows, err := core.SearchClosed(longest)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, b := range rows {
		text := strings.ToLower(b.Title + " " + b.ID)
		if b.Status == "closed" && !slices.ContainsFunc(ws, func(w string) bool { return !strings.Contains(text, w) }) {
			ids = append(ids, b.ID)
		}
	}
	return ListByID(ids)
}

// ListWithAncestors fetches id and its ancestors: one ListByID with id plus its
// dotted prefixes, then parent followed for any still-missing ancestor, since a
// parent need not be the dotted prefix (ADR 0232). Not `bd show`: its dependency
// rows parse with empty BlockedBy/Related/CausedBy. A bead bd lacks is absent.
func ListWithAncestors(id string) ([]Bead, error) {
	want := []string{id}
	for p := id; strings.Contains(p, "."); {
		p = p[:strings.LastIndex(p, ".")]
		want = append(want, p)
	}
	asked := map[string]bool{}
	var out []Bead
	for len(want) > 0 {
		for _, w := range want {
			asked[w] = true
		}
		got, err := ListByID(want)
		if err != nil {
			return nil, err
		}
		out, want = append(out, got...), nil
		for _, b := range got {
			if b.Parent != "" && !asked[b.Parent] {
				asked[b.Parent] = true
				want = append(want, b.Parent)
			}
		}
	}
	return out, nil
}

// ListChildren fetches the beads whose parent is id, closed ones included.
func ListChildren(id string) ([]Bead, error) { return childBeads(id) }

// DependentIDs returns the ids of the beads that point at id by any edge (blocks,
// caused-by, successor…): `bd dep list --direction=up`. The rows are thin, so the
// caller fetches full rows with ListByID.
func DependentIDs(id string) ([]string, error) {
	rows, err := depTargets(id, "up", "")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(rows))
	for i, b := range rows {
		ids[i] = b.ID
	}
	return ids, nil
}

// OpenSet returns the beads that are not closed (`bd list --status
// open,in_progress,blocked,deferred`) — the TUI's fast-tier read (ADR 0197).
// Not OpenList, which omits blocked and feeds the loop's frontier.
func OpenSet() ([]Bead, error) {
	return core.List(Query{Status: []string{"open", "in_progress", "blocked", "deferred"}})
}

// BuildChildren counts a Checkpoint's kind:build members across all statuses —
// the artifact-existence check reconcileSpec gates the Spec close on (FR22, ADR
// 0015): the slicing fork lays the Builds itself, so a fork that returned nil
// while laying zero is not done. Reuses childBeads (includes closed) so a Build
// already built still counts. slicing.md lays `kind:build` and this is where
// Zoro's side reads it back — one const (contract.KindBuild) now names both.
func BuildChildren(id string) (int, error) {
	kids, err := childBeads(id)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, k := range kids {
		if k.Kind == contract.KindBuild {
			n++
		}
	}
	return n, nil
}

// OpenChildrenOfKind counts a container's still-open children of one kind — the
// open-tail-of-kind gate a Checkpoint reconcile reads, combining
// OpenChildren's open filter with BuildChildren's kind filter. countOpenKind is
// split out so the filter is checkable without a DB.
func OpenChildrenOfKind(id string, kind contract.Kind) (int, error) {
	kids, err := childBeads(id)
	if err != nil {
		return 0, err
	}
	return countOpenKind(kids, kind), nil
}

func countOpenKind(kids []Bead, kind contract.Kind) int {
	n := 0
	for _, k := range kids {
		if k.Open() && k.Kind == kind {
			n++
		}
	}
	return n
}

// OpenChildrenOfKindBeads returns a container's still-open children of one kind
// WITH their bodies — the read the stale-Approval obsoletion needs:
// approveIfClean must inspect each open Approval's Commit: pin to obsolete the ones
// an advanced HEAD has stranded. Mirrors OpenChildrenOfKind (the count twin) and
// ClosedChildrenOfKindBeads (the closed twin); openChildrenOfKind is split out so the
// filter is checkable without a DB.
func OpenChildrenOfKindBeads(id string, kind contract.Kind) ([]Bead, error) {
	kids, err := childBeads(id)
	if err != nil {
		return nil, err
	}
	return openChildrenOfKind(kids, kind), nil
}

func openChildrenOfKind(kids []Bead, kind contract.Kind) []Bead {
	var out []Bead
	for _, k := range kids {
		if k.Open() && k.Kind == kind {
			out = append(out, k)
		}
	}
	return out
}

// ClosedChildrenOfKindBeads returns ALL closed children of the given kind under a
// container, with their bodies — the closed-Approval read Jinbe's land gate needs.
// Closed is not approved: callers keep only Bead.ApprovedClosed (Luffy closes
// approved on the human OK; declining leaves it open; rework and Usopp's
// obsoletion close otherwise), then compare the Commit: pin git.ApprovedAtHead
// reads to the branch tip. Returning ALL (not the first) matters: after a
// stale-Approval self-heal a Checkpoint has >=2 closed Approvals — the stale
// obsoleted one (created first) and the real at-head one — and a first-match read hits
// the stale pin and strands the land. Mirrors OpenChildrenOfKindBeads (the open twin);
// closedChildrenOfKind is split out so the filter is checkable without a DB.
func ClosedChildrenOfKindBeads(id string, kind contract.Kind) ([]Bead, error) {
	kids, err := childBeads(id)
	if err != nil {
		return nil, err
	}
	return closedChildrenOfKind(kids, kind), nil
}

func closedChildrenOfKind(kids []Bead, kind contract.Kind) []Bead {
	var out []Bead
	for _, k := range kids {
		if k.Kind == kind && !k.Open() {
			out = append(out, k)
		}
	}
	return out
}

// SurgeriesOf is every kind:surgery child of a Checkpoint, closed and abandoned
// included, in filing order. bd's children order is not pinned, so it sorts by
// creation time (stable, so equal stamps keep bd's order). Other kinds are ignored.
func SurgeriesOf(checkpointID string) ([]Bead, error) {
	kids, err := childBeads(checkpointID)
	if err != nil {
		return nil, err
	}
	var out []Bead
	for _, k := range kids {
		if k.Kind == contract.KindSurgery {
			out = append(out, k)
		}
	}
	slices.SortStableFunc(out, func(a, b Bead) int { return a.Created.Compare(b.Created) })
	return out, nil
}

// Pause causes (ADR 0055 §2): each is its own additive paused:<cause> label, so
// a bead may carry several (ADR 0070 §3). Only foreign-hold and profile clear
// themselves; failing is lifted by the human or a successful run-now (ADR 0078);
// manual is the human's; abandoned (a force stop or quit left an effort behind) only the human lifts (ADR 0082).
const (
	PausedForeignHold = "foreign-hold"
	PausedFailing     = "failing"
	PausedManual      = "manual"
	PausedAbandoned   = "abandoned"
	// PausedProfile: the bead's kind resolves to an unrunnable Agent Profile; the
	// loop lifts it once the profile runs again (ADR 0123 §3).
	PausedProfile = "profile"
	// PausedContext: the container's context: label names an undeclared context; the
	// loop lifts it once the label or the config is fixed (ADR 0158). Cascades like manual.
	PausedContext = "context"
	// PausedIntegrateConflict: the backstop's integrate hit a conflict (rebase, held,
	// landed); only a successful mugicrew integrate lifts it (ADR 0102 §6, ADR 0104).
	PausedIntegrateConflict = "integrate-conflict"
	// PausedNotBuilt: a Build's backstop integrated but found no integrate trailer
	// for it on its Checkpoint; a re-run that integrates lifts it (ADR 0248).
	PausedNotBuilt = "not-built"
	// PausedBehindMainline: a Build reported the Checkpoint branch lacks mainline code it
	// needs and the backstop confirmed it; a human-requested rebase lifts it (ADR 0420).
	PausedBehindMainline = "behind-mainline"
	// PausedUnmet: Brook read a Latch's watched MR closed unmerged or missing (a 404),
	// its deploy-reach environment gone, or its landed commit unnameable; a human
	// unpause, or a run-now whose re-read finds the MR open or merged, or a deploy-reach
	// Latch waiting (MR open, or merged and not yet deployed), lifts it.
	// Loop-written, so it pauses only its own bead and does not cascade.
	PausedUnmet = "unmet"
	// PausedRecovering: recover's fence while it repairs a stranded bead; left
	// behind only by a repair that failed partway, lifted by re-running it (ADR 0127 §6).
	PausedRecovering = "recovering"
	// PausedCheckup: a Checkup's fence on its target while the human repairs it with
	// Chopper; lifted by the Checkup's close, drop, or recover (ADR 0272 §3).
	PausedCheckup = "checkup"
)

const pausedPrefix = "paused:"

// PauseRank is every known cause, highest first (ADR 0078, 0082, 0104 §4, 0123
// §3, 0127 §6, 0248, 0420): it ranks PausedCauses and is the list the TUI's pause colours must cover.
var PauseRank = []string{PausedManual, PausedAbandoned, PausedRecovering, PausedCheckup, PausedIntegrateConflict, PausedNotBuilt, PausedBehindMainline, PausedUnmet, PausedFailing, PausedContext, PausedProfile, PausedForeignHold}

// BehindMainlineRemedy is the one phrase for the behind-mainline parent Checkpoint and its remedy,
// shared by the pause line, the pause hint and the cause hint.
func BehindMainlineRemedy(parent string) string {
	return "checkpoint/" + parent + " is behind mainline — r requests a rebase"
}

// The unmet case labels: Brook writes unmet:<case> beside paused:unmet so the pause
// line can say which unmet case hit. The check never reads them.
const (
	unmetPrefix = "unmet:"
	// UnmetMR: the watched MR is closed unmerged or missing.
	UnmetMR = "mr"
	// UnmetEnvironment: the deploy-reach environment is gone.
	UnmetEnvironment = "environment"
	// UnmetLandedCommit: the merged MR's landed commit cannot be named.
	UnmetLandedCommit = "landed-commit"
)

// UnmetLabels is every unmet:<case> label b carries.
func UnmetLabels(b Bead) []string {
	var out []string
	for _, l := range b.Labels {
		if strings.HasPrefix(l, unmetPrefix) {
			out = append(out, l)
		}
	}
	return out
}

// UnmetLabel is the label for unmet case c.
func UnmetLabel(c string) string { return unmetPrefix + c }

// RemoveLabel removes label from id.
func RemoveLabel(id, label string) error {
	return core.RemoveLabel([]string{id}, label)
}

// unmetWords is each unmet case's words and fix on the pause line.
var unmetWords = map[string]string{
	UnmetMR:           "watched MR is closed or missing — reopen it and run-now, or withdraw the latch",
	UnmetEnvironment:  "environment gone — withdraw and re-file",
	UnmetLandedCommit: "landed commit unnameable — withdraw",
}

// PauseNote is the pause line's words for cause on b: the cause itself, except
// paused:context, which names the undeclared context and the three fixes (ADR 0158),
// and paused:unmet, which names the one unmet case its unmet:<case> label records and
// that case's fix, then the Watches value. With no case label a Latch with no condition
// prints the MR case and a deploy-reach Latch prints all three cases.
func PauseNote(b Bead, cause string) string {
	if cause == PausedUnmet {
		w := watchesLine(b)
		words := ""
		for _, c := range []string{UnmetMR, UnmetEnvironment, UnmetLandedCommit} {
			if b.HasLabel(UnmetLabel(c)) {
				words = unmetWords[c]
				break
			}
		}
		if words == "" {
			if len(strings.Fields(w)) <= 2 {
				words = unmetWords[UnmetMR]
			} else {
				words = unmetWords[UnmetMR] + "; " + unmetWords[UnmetEnvironment] + "; " + unmetWords[UnmetLandedCommit]
			}
		}
		note := "unmet (" + words + ")"
		if w != "" {
			note += ": " + w
		}
		return note
	}
	if cause == PausedBehindMainline {
		return "behind-mainline (" + BehindMainlineRemedy(b.Parent) + ")"
	}
	if cause != PausedContext {
		return cause
	}
	return fmt.Sprintf("context (%q undeclared — relabel it, remove the label, or declare it in .mugicrew/config.toml)", ContextOf(b))
}

// watchesLine is the item a Latch's "Watches:" line names, "" when it has none.
func watchesLine(b Bead) string {
	for _, l := range strings.Split(b.Description, "\n") {
		if v, ok := strings.CutPrefix(l, "Watches:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// PausedCauses are the bead's pause causes off its own labels, ranked by
// PauseRank, unknown causes alongside foreign-hold in label order, nil when
// unpaused — no extra bd call on the hot path.
func PausedCauses(b Bead) []string {
	var out []string
	for _, l := range b.Labels {
		if cause, ok := strings.CutPrefix(l, pausedPrefix); ok {
			out = append(out, cause)
		}
	}
	rank := func(c string) int {
		if i := slices.Index(PauseRank, c); i >= 0 {
			return i
		}
		return len(PauseRank) - 1 // unknown ties with the last, kept in label order
	}
	slices.SortStableFunc(out, func(a, b string) int { return rank(a) - rank(b) })
	return out
}

// Paused reports whether the bead carries any paused:* label.
func Paused(b Bead) bool {
	return slices.ContainsFunc(b.Labels, func(l string) bool { return strings.HasPrefix(l, pausedPrefix) })
}

// PausedBy reports whether the bead carries paused:<cause>, whatever else it carries.
func PausedBy(b Bead, cause string) bool { return b.HasLabel(pausedPrefix + cause) }

// PausedAncestor is the inherited-pause predicate (ADR 0081, Spec B), one
// for loop candidacy and TUI run-now parity: it walks b's membership chain
// (Bead.Parent) upward, at any depth, and returns the nearest ancestor carrying
// paused:manual or paused:context, "" when none. Only those cascade and caused-by is never walked.
// lookup resolves an id to its bead, and its error is returned; a zero Bead (no
// parent) ends the walk, as does a parent cycle.
func PausedAncestor(b Bead, lookup func(id string) (Bead, error)) (string, error) {
	seen := map[string]bool{b.ID: true}
	for id := b.Parent; id != "" && !seen[id]; {
		seen[id] = true
		anc, err := lookup(id)
		if err != nil {
			return "", err
		}
		if PausedBy(anc, PausedManual) || PausedBy(anc, PausedContext) {
			return id, nil
		}
		id = anc.Parent
	}
	return "", nil
}

// EffectivePriority is the most urgent of b's own priority and every open
// container ancestor's (ADR 0410 §1). src is the nearest ancestor holding that
// level, "" when b's own priority is effective (own wins ties). An ancestor
// counts only if unclosed (a Draft is unclosed, a paused one still counts) and
// a Checkpoint, Chart or Initiative. The walk stops at an empty parent, one
// lookup lacks, or a cycle, and never errors: it uses what it has seen.
func EffectivePriority(b Bead, lookup func(id string) (Bead, bool)) (level int, src string) {
	level = b.Priority
	seen := map[string]bool{b.ID: true}
	for id := b.Parent; id != "" && !seen[id]; {
		seen[id] = true
		anc, ok := lookup(id)
		if !ok {
			break
		}
		switch anc.Kind {
		case contract.KindCheckpoint, contract.KindChart, contract.KindInitiative:
			if anc.Status != "closed" && anc.Priority < level {
				level, src = anc.Priority, id
			}
		}
		id = anc.Parent
	}
	return level, src
}

// PausedList lists every paused bead, closed included, with its parent — the one
// extra read a loop tick makes so candidacy can see a paused ancestor (ADR 0081
// §7). Closed is in so a manual-paused ancestor is always in the list.
// ponytail: --all goes past Spec C — every closed paused bead is read each tick,
// and a closed manual ancestor still cascades — kept for parity with the TUI,
// whose ListAll snapshot sees closed ancestors too; drop --all if the read bites.
func PausedList() ([]Bead, error) {
	return core.List(Query{All: true, LabelPattern: pausedPrefix + "*"})
}

// Pause adds paused:<cause> (ADR 0070 §3): one commutative label add, so a loop
// foreign-hold racing a manual pause leaves both labels, a valid state.
func Pause(id, cause string) error { return core.AddLabels(id, pausedPrefix+cause) }

// AddLabel adds label to id: one commutative label add (ADR 0070 §3), as Pause
// is, for a marker a human removes with bd label remove.
func AddLabel(id, label string) error { return core.AddLabels(id, label) }

// NotBuiltNote is the body of id's newest "Not built:" comment, prefix and
// surrounding space trimmed; "" when none, or when the read fails (the pause it
// decorates must not wait on it).
func NotBuiltNote(id string) string {
	cs, err := Comments(id)
	if err != nil {
		return ""
	}
	return notBuiltFrom(cs)
}

// BehindMainlineReport is the newest "Behind mainline:" body when that comment is newer than id's
// newest "Not built:" comment (a later Not built: wins), else "" — also on a failed read.
func BehindMainlineReport(id string) string {
	cs, err := Comments(id)
	if err != nil {
		return ""
	}
	return behindMainlineReportFrom(cs)
}

// RationaleNote is the body of id's newest "Rationale:" comment, prefix and
// surrounding space trimmed; "" when none, or when the read fails (the close it
// decorates must not wait on it). Mirrors NotBuiltNote.
func RationaleNote(id string) string {
	cs, err := Comments(id)
	if err != nil {
		return ""
	}
	return rationaleFrom(cs)
}

// Comment is one `bd comments --json` element.
type Comment struct {
	Author  string    `json:"author"`
	Text    string    `json:"text"`
	Created time.Time `json:"created_at"`
}

// Comments is id's comments, oldest first (bd's order).
func Comments(id string) ([]Comment, error) { return core.Comments(id) }

// AddComment appends text as a comment on id.
func AddComment(id, text string) error { return core.AddComment(id, text) }

// CommentOnce writes text as a comment on id unless one already starts with prefix, so a re-run
// converges. A failed comment read is returned with nothing written.
func CommentOnce(id, prefix, text string) error {
	cs, err := Comments(id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(cs, func(c Comment) bool { return strings.HasPrefix(c.Text, prefix) }) {
		return nil
	}
	return AddComment(id, text)
}

// AppendNotes adds line to id's notes through the process default Core.
func AppendNotes(id, line string) error { return core.AppendNotes(id, line) }

func parseComments(js []byte) ([]Comment, error) {
	var cs []Comment
	if err := json.Unmarshal(js, &cs); err != nil {
		return nil, fmt.Errorf("bd comments: %w", err)
	}
	return cs, nil
}

func notBuiltFrom(cs []Comment) string { return newestNote(cs, "Not built:") }

func behindMainlineFrom(cs []Comment) string { return newestNote(cs, "Behind mainline:") }

// BehindMainlineNoteOf is the body of the newest "Behind mainline:" comment among cs, prefix
// and surrounding space trimmed; "" when none. A caller with the comments cached (the TUI render path) never forks bd for it.
func BehindMainlineNoteOf(cs []Comment) string { return behindMainlineFrom(cs) }

// behindMainlineReportFrom is the newest Behind mainline: body unless a Not built:
// comment sits after it.
func behindMainlineReportFrom(cs []Comment) string {
	for i := len(cs) - 1; i >= 0; i-- {
		t := strings.TrimSpace(cs[i].Text)
		if strings.HasPrefix(t, "Not built:") {
			return ""
		}
		if note, ok := strings.CutPrefix(t, "Behind mainline:"); ok {
			return strings.TrimSpace(note)
		}
	}
	return ""
}

func rationaleFrom(cs []Comment) string { return newestNote(cs, "Rationale:") }

// newestNote is the trimmed body of the newest comment starting with prefix.
func newestNote(cs []Comment, prefix string) string {
	for i := len(cs) - 1; i >= 0; i-- {
		if note, ok := strings.CutPrefix(strings.TrimSpace(cs[i].Text), prefix); ok {
			return strings.TrimSpace(note)
		}
	}
	return ""
}

// ReopenUnder reopens a closed bead through the core, under the Serializer the caller names
// for the read-then-write it belongs to: the integrate backstop's undo of a close whose work
// never reached its container (Spec D6).
func ReopenUnder(id string, s Serializer) error { return core.Reopen(id, s) }

// Unpause removes only its own paused:<cause>; any other cause stays.
func Unpause(id, cause string) error {
	return core.RemoveLabel([]string{id}, pausedPrefix+cause)
}

// SetField writes one whole field of id through the core, under the Serializer the
// read-then-write runs under. A title-field value loses a leading kind prefix first (ADR 0097).
func SetField(id string, f Field, value string, s Serializer) error {
	if f == TitleField {
		value = stripTitle(value, "id", id)
	}
	return core.SetField(id, f, value, s)
}

// SetFields writes several whole fields of id in one call, all or none, under s. A
// title-field value loses a leading kind prefix first, as SetField's does (ADR 0097).
func SetFields(id string, fs []FieldValue, s Serializer) error {
	fs = slices.Clone(fs)
	for i := range fs {
		if fs[i].Field == TitleField {
			fs[i].Value = stripTitle(fs[i].Value, "id", id)
		}
	}
	return core.SetFields(id, fs, s)
}

// SetDescription writes id's whole description through the core, under s.
func SetDescription(id, body string, s Serializer) error {
	return core.SetField(id, Description, body, s)
}

// JoinRefusal is a refusal to file a Surgery onto an existing Checkpoint (Spec D2,
// ADR 0162 §3/§7). Error() is the bare text; the CLI prefixes "surgery new: ",
// so the TUI renders the same words.
type JoinRefusal string

func (r JoinRefusal) Error() string { return string(r) }

// The refusal texts after the Checkpoint id; Tag and Resumes read them back, so the
// wording lives in one place.
const (
	joinLanding    = " is landing — no surgery while a Landing is live"
	joinPivot      = " is frozen at a pivot gate — resolve the pivot first"
	joinConflict   = " has an open Conflict Critique rewriting its branch — wait for it to publish"
	joinBaseTip    = " has an open Base+Tip Critique rewriting its branch — wait for it to publish"
	joinHasSurgery = " already has open Surgery "
	joinClosed     = " is closed — file on a new Checkpoint instead"
)

// Tag is the refusal as a short label, "" for a refusal with none.
func (r JoinRefusal) Tag() string {
	switch s := string(r); {
	case strings.HasSuffix(s, joinLanding):
		return "landing"
	case strings.HasSuffix(s, joinPivot):
		return "pivot gate"
	case strings.HasSuffix(s, joinConflict), strings.HasSuffix(s, joinBaseTip):
		return "branch rewriting"
	}
	return ""
}

// Resumes reports whether r is the open-Surgery refusal, which carries the resume hint.
func (r JoinRefusal) Resumes() bool { return strings.Contains(string(r), joinHasSurgery) }

// JoinVerdict is the pure eligibility check behind NewSurgeryOn: the first
// applicable refusal for cp given its children and its open pivot gates, in the
// ADR 0162 order, or "" when a Surgery may join. resume is the caller's key hint
// for resuming the open Surgery ("l to resume" in the CLI, "enter to resume" in
// the TUI). The TUI runs the same function over its snapshot, so the two cannot
// drift.
func JoinVerdict(cp Bead, kids, pivots []Bead, resume string) JoinRefusal {
	for _, k := range kids {
		if k.Open() && k.Kind == contract.KindLanding {
			return JoinRefusal(cp.ID + joinLanding)
		}
	}
	if len(pivots) > 0 {
		return JoinRefusal(cp.ID + joinPivot)
	}
	for _, k := range kids {
		if !k.Open() {
			continue
		}
		_, based := git.ParseBase(k.Description)
		_, tipped := git.ParseTip(k.Description)
		switch {
		case k.Kind == contract.KindConflict:
			return JoinRefusal(cp.ID + joinConflict)
		case k.Kind == contract.KindCritique && based && tipped:
			return JoinRefusal(cp.ID + joinBaseTip)
		}
	}
	for _, k := range kids {
		if k.Open() && k.Kind == contract.KindSurgery {
			return JoinRefusal(cp.ID + joinHasSurgery + k.ID + " — " + resume)
		}
	}
	if !cp.Open() {
		return JoinRefusal(cp.ID + joinClosed)
	}
	return ""
}

// NewSurgeryOn files a Surgery as a child of the existing Checkpoint cpID and
// claims it (Spec D2): no Checkpoint create, no branch cut. Eligibility is
// re-checked against bd here (JoinVerdict), so a Landing or pivot newer than any
// TUI snapshot still refuses; a refusal is a JoinRefusal.
func NewSurgeryOn(cpID, title, problem string) (string, error) {
	return NewSurgeryOnUnder(cpID, title, problem, nil)
}

// NewSurgeryOnUnder is NewSurgeryOn with the Surgery's create serialized by s (the JoinVerdict
// guard read it follows); nil s is a plain insert.
func NewSurgeryOnUnder(cpID, title, problem string, s Serializer) (string, error) {
	cp, err := Show(cpID)
	if err != nil {
		if IsNotFound(err) {
			return "", JoinRefusal("no such bead " + cpID)
		}
		return "", err
	}
	if cp.Kind != contract.KindCheckpoint {
		return "", JoinRefusal(cpID + " is not a Checkpoint")
	}
	if owner, err := ForeignBranch(cp); err != nil {
		return "", err
	} else if owner != "" {
		return "", JoinRefusal(BranchOnLine(owner))
	}
	kids, err := childBeads(cpID)
	if err != nil {
		return "", err
	}
	pivots, err := OpenPivots(cpID)
	if err != nil {
		return "", err
	}
	if r := JoinVerdict(cp, kids, pivots, "l to resume"); r != "" {
		return "", r
	}
	// File as a Draft, then one id-list batch opens and claims it (ADR 0487): no tick sees
	// an open, unclaimed Surgery, and another effort's Drafts on cpID are never touched. The
	// Surgery carries no context:/repo: of its own: it inherits its Checkpoint's by membership.
	sg, err := SpawnChild(cpID, Successor{Kind: contract.KindSurgery, Title: title, Description: problem, DraftedBy: cpID, Serializer: s})
	if err != nil {
		return "", err
	}
	if _, err := PublishIDs([]string{sg}, nil, []string{sg}); err != nil {
		// A failed publish deletes only this Draft. The id is returned only when the cleanup
		// failed too, so the caller names the leftover.
		if _, derr := DeleteDraftIDs([]string{sg}, s); derr != nil {
			return sg, fmt.Errorf("%w (and deleting Draft %s: %v)", err, sg, derr)
		}
		return "", err
	}
	return sg, nil
}

// SpawnBlockingErrand is SpawnBlockingErrandUnder behind a seam for tests: the loop's
// foreign-landing tests swap it, and HoldForeign reaches the create only through it.
var SpawnBlockingErrand = SpawnBlockingErrandUnder

// betweenHoldReads is a test-only hook (see export_test.go) HoldForeign runs after its
// unlocked read and before it takes the land lock. Production leaves it nil.
var betweenHoldReads func()

// HoldForeign is the answer to a trailer another Bead Graph landed (ADR 0187 §3):
// file one Brook-owned HITL Errand blocking the container, idempotent on (container,
// foreign sha), and return the refusal once, on the call that files it. An already-filed
// foreign-land hold Errand returns nil: the held bead stays pending, never failing toward
// a pause. It is the one home of this land policy and has no Serializer parameter: the
// loop, Nami, Jinbe and the TUI's run-now all call it, and the guard is read and written
// under the land lock (ADR 0450). A first, unlocked read returns at once when the hold
// exists, so a held container's every-tick re-run takes no lock; only when none is found
// does it take the land lock, read again (that read decides) and create, the create
// carrying the land token. A land-lock timeout is returned as the filing error. It runs
// no git and the lock is not reentrant: call it after every git and Forge read and outside
// any WithLandLock closure. Tests swap SpawnBlockingErrand.
func HoldForeign(cp Bead, foreign *git.ForeignLanding) error {
	return holdForeign(cp, foreign)
}

// holdFiled is whether an open blocking Errand of the container already carries key.
func holdFiled(containerID, key string) (bool, error) {
	_, found, err := OpenErrandWithKey(containerID, key)
	return found, err
}

// holdForeign is the one home of the policy and of the land lock: an unlocked read, then
// under the land lock the create, whose own read decides.
func holdForeign(cp Bead, foreign *git.ForeignLanding) error {
	key := "Foreign: " + foreign.Sha + "\n"
	held, err := holdFiled(cp.ID, key)
	if err != nil || held {
		return err
	}
	if betweenHoldReads != nil {
		betweenHoldReads()
	}
	return WithLandLock(func(land Serializer) error {
		return fileHold(cp, foreign, key, land)
	})
}

func fileHold(cp Bead, foreign *git.ForeignLanding, key string, land Serializer) error {
	where, probe := "Mainline", "mugicrew probe foreign"
	if c := ContextOf(cp); RepoStampOf(cp) != "" && c != "" {
		where, probe = "Mainline of context "+c, "mugicrew probe foreign --context "+c
	}
	branch := git.BranchName(string(cp.Kind), cp.ID)
	body := ErrandBody(
		fmt.Sprintf("%s holds %q at %s under another Bead Graph.", where, foreign.Trailer, foreign.Sha),
		[]string{"Foreign: " + foreign.Sha, "Graph (theirs): " + foreign.Theirs, "Graph (ours): " + foreign.Ours},
		[]ErrandStep{{
			Title:   fmt.Sprintf("Close the merge request for %s.", branch),
			Markers: []string{"irreversible"},
			Do:      fmt.Sprintf("close the Forge merge request whose source branch is %s.", branch),
			Check:   fmt.Sprintf("`mugicrew probe mr --branch %s` prints `none`.", branch),
		}, {
			Title: "Stop the loop.",
			Do:    "run `mugicrew loop stop`.",
			Ask:   "is the loop stopped?",
		}, {
			Title: "Give this graph a prefix distinct from the other graph's.",
			Do: "after this Errand closes, run `bd rename-prefix` to a prefix distinct from the other graph's (not a per-bead rename), " +
				"re-cut each open container branch under its new id, and restart the loop. " +
				"`" + probe + "` may be run first to confirm the foreign land.",
			Ask: "will you run the rename, the branch re-cuts and the loop restart after this Errand closes?",
		}}, "")
	_, created, err := SpawnBlockingErrand(cp.ID, key, cp.Title+": mainline holds a foreign land of this bead", body, "", land)
	if err != nil {
		return err
	}
	if !created {
		return nil
	}
	return foreign
}

// AnchorSeams are the caller's seams for Anchor.
type AnchorSeams struct {
	Strategy       func() (string, error)                    // the Workspace's land strategy name
	Show           func(string) (Bead, error)                // reads the Spec bead
	SetDescription func(id, body string, s Serializer) error // bd.SetDescription's shape
	Under          Serializer                                // the pin write's exclusion; nil is a plain write
	Fetch          func() (string, error)                    // the Workspace's Forge main fetch
	RepoFetch      func(git.Repo) (string, error)            // a child's Forge main fetch (Repo.FetchMainline)
	Landed         func(git.Repo, string) (string, error)    // the legacy "Spec: <id>" landed-base read (Repo.LandedBase; "" = the Workspace)
	Tip            func(git.Repo) (string, error)            // r's local mainline tip, lock- and fetch-free (Repo.ResolveProbeBase)
}

// Anchor anchors a direct Spec in repo r ("" = the Workspace) under every land
// strategy: an Anchor: pin on the Spec bead. An existing pin is returned as is (no tip
// read, no Forge call). Else a legacy "Spec: <id>" trailer commit in r wins, returning
// its sha and writing no pin (only git.ErrNotLanded falls through). Else the tip is
// recorded as the pin: the fetched Forge tip under gitlab, Tip(r) under local. No
// commit lands on any mainline and no land lock is taken. Every dependency is the
// caller's seam; Luffy and Zoro share it so the two cannot drift.
func Anchor(s AnchorSeams, r git.Repo, specID, trailer string) (string, error) {
	name, err := s.Strategy()
	if err != nil {
		return "", err
	}
	tip := func() (string, error) { return s.Tip(r) }
	if name == git.LandStrategyGitlab {
		tip = s.Fetch
		if r != "" {
			tip = func() (string, error) { return s.RepoFetch(r) }
		}
	} else if name == git.LandStrategyPush { // the helper-free fetch; no answer proceeds on local main
		tip = func() (string, error) { return r.FetchMainlineAt(name) }
	}
	return pinAnchor(s, r, tip, specID, trailer)
}

// pinAnchor is a direct Spec's anchor: its Anchor: pin when it has one, else a legacy
// trailer's sha, else tip's sha recorded as the pin through s.Update.
func pinAnchor(s AnchorSeams, r git.Repo, tip func() (string, error), specID, trailer string) (string, error) {
	b, err := s.Show(specID)
	if err != nil {
		return "", err
	}
	if sha, ok := git.ParseAnchor(b.Description); ok {
		return sha, nil
	}
	sha, err := s.Landed(r, trailer)
	if err == nil {
		return sha, nil
	}
	if !errors.Is(err, git.ErrNotLanded) {
		return "", err
	}
	if sha, err = tip(); err != nil {
		return "", err
	}
	if next, ok := withLineIfUnset(b.Description, "Anchor:", git.AnchorPin(sha)); ok {
		err = s.SetDescription(specID, next, s.Under)
	}
	return sha, err
}

// SetLineIfUnset appends line to the bead's body through SetDescription under s: it appends line
// unless body already carries a key line, writes only then, and returns the body as it
// now stands. It reaches only bd.Core.
func SetLineIfUnset(id, body, key, line string, s Serializer) (string, error) {
	next, ok := withLineIfUnset(body, key, line)
	if !ok {
		return body, nil
	}
	return next, SetDescription(id, next, s)
}

// withLineIfUnset is body with line appended, and true, unless body already carries a
// key line (then body, false): the derivation SetLineIfUnset and pinAnchor share.
func withLineIfUnset(body, key, line string) (string, bool) {
	if _, ok := git.ParseLine(body, key); ok {
		return body, false
	}
	return AppendBodyLine(body, line), true
}

// AutoApprovedPrefix opens every auto-approved Approval History line.
const AutoApprovedPrefix = "auto-approved ("

// ApprovalHistoryLast is the last non-blank line of the body's last Approval History section
// (in reports whether the body has one), ignoring the "MR:" and "MR link:" lines Go appends
// once it opens the Merge Request.
func ApprovalHistoryLast(body string) (last string, in bool) {
	for _, l := range strings.Split(body, "\n") {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "#") {
			in, last = strings.TrimLeft(t, "# ") == "Approval History", ""
			continue
		}
		if in && t != "" && !strings.HasPrefix(t, git.MRKey) && !strings.HasPrefix(t, git.MRLinkKey) {
			last = t
		}
	}
	return last, in
}

// AppendBodyLine is body with line appended: the one body-line appender.
func AppendBodyLine(body, line string) string {
	return strings.TrimRight(body, "\n") + "\n" + line + "\n"
}

// EndApprovalHistory appends line to the body's last Approval History section, before the next
// heading (or the end), and adds the section when the body has none. A body already ending
// that section with line is returned as is, so a retry after a crash before the close writes it once.
func EndApprovalHistory(body, line string) string {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	start := -1
	for i, l := range lines {
		if t := strings.TrimSpace(l); strings.HasPrefix(t, "#") && strings.TrimLeft(t, "# ") == "Approval History" {
			start = i
		}
	}
	if start < 0 {
		return strings.Join(lines, "\n") + "\n\n### Approval History\n\n" + line + "\n"
	}
	end := len(lines)
	for i := start + 1; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), "#") {
			end = i
			break
		}
	}
	sec := lines[start:end]
	for len(sec) > 1 && strings.TrimSpace(sec[len(sec)-1]) == "" {
		sec = sec[:len(sec)-1]
	}
	if strings.TrimSpace(sec[len(sec)-1]) == line {
		return body
	}
	out := slices.Concat(lines[:start], sec, []string{line})
	if end < len(lines) {
		out = append(out, "")
		out = append(out, lines[end:]...)
	}
	return strings.Join(out, "\n") + "\n"
}

// SetBodyLine is body with every line starting prefix replaced by line, appended when
// none was there.
func SetBodyLine(body, prefix, line string) string {
	return AppendBodyLine(RemoveBodyLine(body, prefix), line)
}

// RemoveBodyLine is body with every line starting prefix dropped, the rest untouched.
func RemoveBodyLine(body, prefix string) string {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	lines = slices.DeleteFunc(lines, func(s string) bool { return strings.HasPrefix(s, prefix) })
	return strings.Join(lines, "\n") + "\n"
}

// NoAnswerPrefix and NoAnswerLine are the Landing body marker Jinbe writes while its
// remote gives no answer; Jinbe, the TUI and Doctor all read it from here.
const (
	NoAnswerPrefix = "No answer: "
	NoAnswerLine   = "No answer: logged"
)

// HasBodyLine is whether the body holds line as a whole line, wherever it sits.
func HasBodyLine(body, line string) bool {
	return strings.Contains("\n"+body+"\n", "\n"+line+"\n")
}

// GraphUnreadPrefix and GraphUnreadLine are the body marker of a bead waiting on an
// unreadable Bead Graph root; Jinbe and Luffy write it through HoldGraphUnread.
const (
	GraphUnreadPrefix = "Graph unread: "
	GraphUnreadLine   = "Graph unread: logged"
)

// HoldGraphUnread is the wait for an unreadable Bead Graph root (ErrGraphRootUnread): the
// bead stays open and it returns nil, so the loop parent never counts it toward paused:failing.
// It logs one event per wait carrying the error (its text names the failed route) and attrs,
// deduped by b's Graph unread: line, written through write; the first call that gets past the
// read drops the line. Any other err is returned unchanged; a root count other than one is
// not the sentinel and still fails.
func HoldGraphUnread(write func(Bead, func(string) string), b Bead, event string, err error, attrs []any) error {
	logged := HasBodyLine(b.Description, GraphUnreadLine)
	if !errors.Is(err, ErrGraphRootUnread) {
		if logged {
			write(b, func(body string) string { return RemoveBodyLine(body, GraphUnreadPrefix) })
		}
		return err
	}
	if logged {
		return nil
	}
	slog.Warn(event, append(slices.Clip(attrs), "err", err)...)
	write(b, func(body string) string { return SetBodyLine(body, GraphUnreadPrefix, GraphUnreadLine) })
	return nil
}

// EditBodyUnder reads id through Show and writes edit of its current body through
// SetDescription under s: reaching only the core.
func EditBodyUnder(id string, edit func(body string) string, s Serializer) error {
	b, err := Show(id)
	if err != nil {
		return err
	}
	return SetDescription(id, edit(b.Description), s)
}

// RunIn is one bd call from dir, the choke point for verbs outside this package
// (mugicrew init) that need bd's raw argv.
func RunIn(dir string, args ...string) (string, error) { return runIn(dir, args...) }

// RunAt runs bd once against the graph at beadsDir (BEADS_DIR set on that child
// only), for a verb that names its graph rather than taking the ambient one. It
// honours the bdtest seal and PinGraph like every other bd exec; a failure's
// message is bd's own output.
func RunAt(beadsDir string, args ...string) (string, error) {
	if sealed {
		return "", errSealed(args...)
	}
	if pinned != "" && beadsDir != pinned {
		return "", fmt.Errorf("bd %s: refused: BEADS_DIR is %q, pinned to %q", strings.Join(args, " "), beadsDir, pinned)
	}
	cmd, expired := bdCommand(args...)
	cmd.Env = append(os.Environ(), "BEADS_DIR="+beadsDir)
	out, err := cmd.CombinedOutput()
	if expired() && err != nil {
		return "", timeoutErr(args)
	}
	if err != nil {
		if msg := strings.TrimSpace(string(out)); msg != "" {
			return "", errors.New(msg)
		}
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// ErrandChildren counts a Spec's kind:errand dependents over discovered-from in every
// status (deferred, open, closed) — the Errand-existence check reconcileSpec gates
// the slicing re-fork on. Not an open-only scan: a closed Errand still counts, or
// the loop would re-fork over a Spec whose Errands are done.
func ErrandChildren(specID string) (int, error) {
	rows, err := depTargets(specID, "up", "discovered-from")
	if err != nil {
		return 0, err
	}
	n := 0
	for _, r := range rows {
		if r.Kind == contract.KindErrand {
			n++
		}
	}
	return n, nil
}
