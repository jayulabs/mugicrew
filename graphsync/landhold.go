package graphsync

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
)

// The land hold (Spec mc-wuaek.10 D10): a sync that pulls in a land the other Device
// made leaves this Device's main without it, and no Build may be cut from that main.
// The shas such merges closed wait in a Device-local pending set beside the sync lock,
// keyed per repo; every tick drops those main now holds.

// Seams a test replaces.
var (
	showBead     = func(id string) (bd.Bead, error) { return bd.Show(id) }
	repoOf       = contexts.RepoOf
	strategyName = git.LandStrategyName
)

// landSet is the pending file: the shas per repo ("" the Workspace's, else the child
// repo's directory), and Since, the pre-merge head of a pull whose diff is not yet read.
type landSet struct {
	Since   string              `json:"since,omitempty"`
	Pending map[string][]string `json:"pending,omitempty"`
}

var landMu sync.Mutex // one process's readers and writers; a dropped sha is re-read before it is removed

func landPath() (string, error) {
	common, err := commonDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(common, "mugicrew", "land-pending.json"), nil
}

func readLandSet(path string) landSet {
	var s landSet
	if raw, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(raw, &s)
	}
	return s
}

func writeLandSet(path string, s landSet) error {
	if s.Since == "" && len(s.Pending) == 0 {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, _ := json.Marshal(s)
	f, err := os.CreateTemp(filepath.Dir(path), "land-pending-*.tmp")
	if err != nil {
		return err
	}
	_, werr := f.Write(raw)
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr != nil {
		_ = os.Remove(f.Name())
		return werr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		_ = os.Remove(f.Name())
		return err
	}
	return nil
}

// lockLand takes the blocking cross-process flock beside the pending file, so a sync,
// a dispatch and the TUI never interleave one read-modify-write. The caller holds
// landMu too. The returned func releases it; a lock that cannot be taken is not fatal
// to the reader (the unlock is a no-op) since a lost update only re-reads a sha later.
func lockLand(path string) func() {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return func() {}
	}
	f, err := os.OpenFile(path+".lock", os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return func() {}
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return func() {}
	}
	return func() { f.Close() }
}

// landedDiff lists "id\tsha" for the beads the pull newly closed landed: <sha>, from
// head (main before the merge) to main now: only what the other Device wrote, never
// this Device's own lands.
func landedDiff(beadsDir, from string) ([]string, error) {
	rows, err := backup.Query(beadsDir, "select to_id, to_close_reason from dolt_diff("+backup.Quote(from)+", 'main', 'issues') "+
		"where to_status = 'closed' and to_close_reason like 'landed: %' "+
		"and (from_status is null or from_status <> 'closed' or from_close_reason is null or from_close_reason <> to_close_reason)")
	if err != nil {
		return nil, err
	}
	var out []string
	for _, r := range rows {
		if len(r) >= 2 {
			out = append(out, r[0]+"\t"+strings.TrimPrefix(r[1], "landed: "))
		}
	}
	return out, nil
}

// recordLanded adds the lands a pull from head brought in to the pending set (pulled
// false: only finishes a diff an earlier sync left unread). The pre-merge head is kept
// in the file until its diff is read, so a failed read is retried by the next sync
// instead of losing the shas.
func recordLanded(beadsDir, head string, pulled bool) error {
	path, err := landPath()
	if err != nil {
		return err
	}
	landMu.Lock()
	defer landMu.Unlock()
	defer lockLand(path)()
	set := readLandSet(path)
	if !pulled && set.Since == "" {
		return nil
	}
	if set.Since == "" {
		set.Since = head
		if err := writeLandSet(path, set); err != nil {
			return err
		}
	}
	rows, err := landedDiff(beadsDir, set.Since)
	if err != nil {
		return err
	}
	if set.Pending == nil {
		set.Pending = map[string][]string{}
	}
	for _, row := range rows {
		id, sha, _ := strings.Cut(row, "\t")
		if sha == "" {
			continue
		}
		key, err := repoKey(id)
		if err != nil {
			return err
		}
		if !slices.Contains(set.Pending[key], sha) {
			set.Pending[key] = append(set.Pending[key], sha)
		}
	}
	set.Since = ""
	heldAt = time.Time{} // the cached answer predates these lands
	return writeLandSet(path, set)
}

// repoKey is the repo whose trunk must hold bead id's land: a Landing's container's
// repo, a Checkpoint's own, as contexts.LandedBase resolves it.
func repoKey(id string) (string, error) {
	b, err := showBead(id)
	if err != nil {
		return "", err
	}
	if b.Kind == contract.KindLanding && b.Parent != "" {
		if b, err = showBead(b.Parent); err != nil {
			return "", err
		}
	}
	return string(repoOf(b)), nil
}

// LandHold is the one-line reason dispatch holds because the graph records a land this
// Device's main lacks, "" when none does. Each pending sha is checked against its
// repo's trunk: the ones it holds are dropped, a failed read stays pending (never "not
// in main"). Under land_strategy=local the reason names git pull; under push and gitlab
// the fetch sites cure the condition, so it shows only when the last mainline fetch got
// no answer (ADR 0456 section 4.4).
func LandHold() string {
	landMu.Lock()
	defer landMu.Unlock()
	if landHoldTTL > 0 && time.Since(heldAt) < landHoldTTL {
		return heldReason
	}
	heldReason, heldAt = landHold(), time.Now()
	return heldReason
}

// RetryLandFetch re-tries the mainline fetch for each repo with a pending land whose
// latest fetch got no answer, under push and gitlab. No dispatch runs a fetch while the
// hold is up, so without this the remembered no-answer would never clear. A fetch that
// succeeds clears it and brings the sha into main; the cached hold answer is dropped.
func RetryLandFetch() {
	path, err := landPath()
	if err != nil {
		return
	}
	strategy, _ := strategyName()
	if strategy != git.LandStrategyPush && strategy != git.LandStrategyGitlab {
		return
	}
	landMu.Lock()
	set := readLandSet(path)
	landMu.Unlock()
	for _, key := range slices.Sorted(maps.Keys(set.Pending)) {
		repo := git.Repo(key)
		if repo.LastFetchNoAnswer() != nil {
			_, _ = repo.FetchMainlineAt(strategy)
		}
	}
	landMu.Lock()
	heldAt = time.Time{}
	landMu.Unlock()
}

// landHoldTTL bounds how stale LandHold's answer may be: the TUI judges every row on a
// repaint, and each answer would otherwise read git. A test sets it to 0.
var landHoldTTL = time.Second

var (
	heldReason string
	heldAt     time.Time
)

func landHold() string {
	path, err := landPath()
	if err != nil {
		return ""
	}
	set := readLandSet(path)
	if len(set.Pending) == 0 {
		return ""
	}
	strategy, strategyErr := strategyName()
	var reason string
	dropped := map[string][]string{}
	for _, key := range slices.Sorted(maps.Keys(set.Pending)) {
		repo := git.Repo(key)
		for _, sha := range set.Pending[key] {
			in, err := repo.Contains(repo.Mainline(), sha)
			if err == nil && in {
				dropped[key] = append(dropped[key], sha)
				continue
			}
			if reason != "" {
				continue
			}
			switch {
			case err != nil:
				reason = fmt.Sprintf("main is behind the graph: could not read whether it holds the land %s: %v", short(sha), err)
			case strategyErr != nil:
				reason = fmt.Sprintf("main is behind the graph: the land %s is not in it and land_strategy is unreadable: %v", short(sha), strategyErr)
			case strategy == git.LandStrategyPush || strategy == git.LandStrategyGitlab:
				if na := repo.LastFetchNoAnswer(); na != nil {
					reason = fmt.Sprintf("main is behind the graph and %s did not answer: %s; retrying", na.Remote, strings.TrimSpace(na.Stderr))
				}
			default:
				reason = fmt.Sprintf("main is behind the graph: the land %s is not in it; run `git pull`", short(sha))
			}
		}
	}
	if len(dropped) > 0 {
		unlock := lockLand(path)
		defer unlock()
		fresh := readLandSet(path)
		for key, shas := range dropped {
			if _, ok := fresh.Pending[key]; !ok {
				continue
			}
			fresh.Pending[key] = slices.DeleteFunc(fresh.Pending[key], func(s string) bool { return slices.Contains(shas, s) })
			if len(fresh.Pending[key]) == 0 {
				delete(fresh.Pending, key)
			}
		}
		_ = writeLandSet(path, fresh)
	}
	return reason
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
