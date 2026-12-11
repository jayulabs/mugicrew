package git

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// pushDeadline kills a push 30 s after it starts, half the land lock's timeout
// (ADR 0452 §3). A var so a test can shorten it.
var pushDeadline = 30 * time.Second

// PushRefused is the push leg's outcome for a remote that answered and refused: a
// hook, a protected branch, no write permission. Reason is the porcelain ref status
// line's summary and Stderr git's, both verbatim and never parsed. Nothing landed.
type PushRefused struct {
	Remote, Reason, Stderr string
}

func (e *PushRefused) Error() string {
	return fmt.Sprintf("git: remote %s refused the push: %s", e.Remote, e.Reason)
}

// PushUnknown is the push leg's outcome for a push killed at its deadline: the
// remote may or may not hold the commit, so the caller fetches before it pushes again.
type PushUnknown struct {
	Remote, Stderr string
	Deadline       time.Duration
}

func (e *PushUnknown) Error() string {
	return fmt.Sprintf("git: push to %s killed after %s; outcome unknown", e.Remote, e.Deadline)
}

// LandPush is the push strategy's write leg for a Compose result. Under the land
// lock it re-checks main clean, the container at pin and mainline at base (as
// LandSameBase does), pushes composed to the remote's main with no force and no
// lease, and fast-forwards local main only once the remote accepted. Outcomes, from
// git's exit code and the porcelain status flag only (ADR 0452 §1): landed is
// (composed, nil); *BaseMoved, *PushRefused, *RemoteNoAnswer (StagePush) and
// *PushUnknown otherwise, with local main unmoved.
func LandPush(composed, base, pin string) LandStrategy { return Repo("").LandPush(composed, base, pin) }

// LandPush is the package LandPush on the child's trunk, remote and main checkout.
func (r Repo) LandPush(composed, base, pin string) LandStrategy {
	return func(branch, _ string) (string, error) {
		if err := r.mainClean(); err != nil {
			return "", err
		}
		if cur, err := r.run("rev-parse", "refs/heads/"+branch); err != nil || cur != pin {
			return "", cmp.Or(err, error(&PinMoved{Branch: branch, Pin: pin, Now: cur}))
		}
		if cur, err := r.run("rev-parse", r.mainline()); err != nil || cur != base {
			return "", cmp.Or(err, error(&BaseMoved{Base: base, Now: cur}))
		}
		remote := r.ForgeRemote()
		if err := r.pushMain(remote, composed, base); err != nil {
			return "", err
		}
		if err := r.ffMainline(composed, base); err != nil {
			return "", err
		}
		return composed, nil
	}
}

// landPush is the push strategy as a (branch, trailer) leg: fetch the remote's main
// into local main (the lock is already held by Land), Compose on that tip, then LandPush.
// The Landing tick drives the gated sequence itself; this is the name-to-leg seam's value.
func (r Repo) landPush(subject, body string) LandStrategy {
	return func(branch, trailer string) (string, error) {
		if _, err := r.fetchFFFor(r.ForgeRemote(), LandStrategyPush); err != nil {
			return "", err
		}
		composed, base, pin, err := r.Compose(branch, trailer, body, subject)
		if err != nil {
			return "", err
		}
		return r.LandPush(composed, base, pin)(branch, trailer)
	}
}

// pushMain pushes sha to the remote's main and maps the outcome to nil (landed) or
// a typed error. Exit 0 alone reads as landed: git exits 0 for a --porcelain push only
// when every ref's flag is ' ' (pushed) or '=' (up to date), and a rejected ref ('!')
// makes it exit 1, so the flag adds nothing a lone ref could disagree with. An exit 1
// is told moved base from refused by fetching and comparing the remote's main with
// base, never by the reason text; that fetch spends what is left of the push's own
// deadline, so the pair holds the land lock for pushDeadline at most.
func (r Repo) pushMain(remote, sha, base string) error {
	started := time.Now()
	args := []string{"push", "--porcelain", remote, sha + ":refs/heads/" + r.mainline()}
	if r != "" {
		args = append([]string{"-C", string(r)}, args...)
	}
	stdout, errText, killed, err := execGit(pushDeadline, helperFreeEnv, args)
	if killed {
		return &PushUnknown{Remote: remote, Stderr: errText, Deadline: pushDeadline}
	}
	if err == nil {
		return nil
	}
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	switch ee.ExitCode() {
	case 128:
		return &RemoteNoAnswer{Remote: remote, Stage: StagePush, Stderr: errText, Err: err}
	case 1:
		left := max(pushDeadline-time.Since(started), minRefetch)
		tracking, ferr := r.fetchTrackingWithin(remote, LandStrategyPush, left)
		if ferr != nil {
			return ferr
		}
		now, rerr := r.run("rev-parse", tracking)
		if rerr != nil {
			return rerr
		}
		if now != base {
			return &BaseMoved{Base: base, Now: now}
		}
		return &PushRefused{Remote: remote, Reason: refusedReason(stdout), Stderr: errText}
	}
	return fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, errText)
}

// minRefetch is the least the exit-1 re-fetch gets when the push used up its deadline.
const minRefetch = 2 * time.Second

// refusedReason is the porcelain rejected ref's status line (flag "!"), verbatim
// but for the line's leading flag and tab; "" when git printed none.
func refusedReason(porcelain string) string {
	for _, l := range strings.Split(porcelain, "\n") {
		if strings.HasPrefix(l, "!\t") {
			return strings.TrimSpace(strings.TrimPrefix(l, "!\t"))
		}
	}
	return ""
}

// fetchFailedWarned makes mainline.fetch_failed once per loop run (one process).
var fetchFailedWarned atomic.Bool

// ResetFetchFailedWarning re-arms the once-per-run mainline.fetch_failed warning.
// The loop's own process starts armed; tests call it between cases.
func ResetFetchFailedWarning() { fetchFailedWarned.Store(false) }

// lastNoAnswer is, per repo, the *RemoteNoAnswer its latest FetchMainlineAt got; absent
// once a later fetch gets any other outcome (ADR 0456 section 4.4's dispatch hold reads it).
var lastNoAnswer sync.Map

func (r Repo) noteFetch(err error) {
	var na *RemoteNoAnswer
	switch {
	case errors.As(err, &na):
		lastNoAnswer.Store(r, na)
	default: // the latest fetch answered, well or badly: an earlier no-answer is stale
		lastNoAnswer.Delete(r)
	}
}

// LastFetchNoAnswer is the no-answer the repo's latest mainline fetch got, nil when that
// fetch succeeded or none has run in this process.
func (r Repo) LastFetchNoAnswer() *RemoteNoAnswer {
	v, _ := lastNoAnswer.Load(r)
	na, _ := v.(*RemoteNoAnswer)
	return na
}

// FetchMainlineAt is the one fetch every non-Landing site calls, by land strategy:
// gitlab fetches with glab's helper and refuses on any failure (as FetchMainline);
// push fetches helper-free and, when the remote gives no answer, proceeds on local
// main and logs mainline.fetch_failed (warn) once per loop run, never once per site;
// local fetches nothing. Main ahead or diverged is an error under both fetching
// strategies. The returned sha is the mainline tip the site should read.
func (r Repo) FetchMainlineAt(strategy string) (string, error) {
	switch strategy {
	case LandStrategyGitlab:
		tip, err := r.FetchMainline()
		r.noteFetch(err)
		return tip, err
	case LandStrategyPush:
		tip, err := r.FetchMainlineFor(LandStrategyPush)
		r.noteFetch(err)
		var na *RemoteNoAnswer
		if !errors.As(err, &na) {
			return tip, err
		}
		if !fetchFailedWarned.Swap(true) {
			slog.Warn("mainline.fetch_failed", "remote", na.Remote, "stderr", na.Stderr, "err", err.Error())
		}
		return r.ResolveProbeBase()
	}
	return r.ResolveProbeBase()
}

// PreflightPush is `loop start`'s push check (Spec FR 49, 62, 68, 72): for the
// Workspace and each declared nested repo, a nested repo with no resolvable remote is
// refused naming its context, then mainline is fetched and local main fast-forwarded
// (no answer proceeds with the one warning), a local main ahead of the remote's is
// refused naming the by-hand git push, and the foreign scan runs. No Forge auth and no
// Forge project check: no glab call.
func PreflightPush() error {
	repos := DeclaredRepos()
	var root string
	type target struct {
		ctx  string
		repo Repo
	}
	targets := []target{{}}
	for _, name := range slices.Sorted(maps.Keys(repos)) {
		if root == "" {
			var err error
			if root, err = RepoRoot(); err != nil {
				return err
			}
		}
		child := Repo(filepath.Join(root, repos[name]))
		if !child.hasRemote(child.ForgeRemote()) {
			return fmt.Errorf("context %s: land_strategy push needs a git remote for its repo %s, and %s has none; add one (git remote add origin <url>) — a nested repo is never landed locally as a fallback",
				name, repos[name], child.ForgeRemote())
		}
		targets = append(targets, target{name, child})
	}
	for _, t := range targets {
		err := t.repo.preflightPushOne()
		if err != nil && t.ctx != "" {
			err = fmt.Errorf("context %s: %w", t.ctx, err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (r Repo) hasRemote(name string) bool {
	_, err := r.run("config", "--get", "remote."+name+".url")
	return err == nil
}

func (r Repo) preflightPushOne() error {
	if _, err := r.FetchMainlineAt(LandStrategyPush); err != nil {
		var ahead *MainAhead
		if errors.As(err, &ahead) {
			return fmt.Errorf("loop start refused: local %s holds %d commit(s) the remote's %s does not; mugicrew never pushes commits it did not compose, so run `git push %s %s` by hand, then start the loop again (%w)",
				ahead.Main, len(ahead.Commits), ahead.Main, ahead.Remote, ahead.Main, err)
		}
		return err
	}
	return r.foreignScan(r.mainline())
}

// RevertPush is Revert under the push strategy (ADR 0456 §1.2, Spec G): idempotent on
// trailer, and a write fetches main first, builds the one forward revert on the fetched
// tip, pushes it to the remote's main and fast-forwards local main only once the remote
// accepted. A moved base re-fetches and rebuilds, up to 3 attempts, then is *BaseMoved
// (the caller's next tick retries). *RemoteNoAnswer, *PushUnknown and *PushRefused are
// the push leg's, local main unmoved; a conflict is *RevertConflict. An unknown outcome
// needs no repair: the next call's fetch lands the remote's main and the trailer read
// finds the revert, so no second one is written.
func RevertPush(squash, trailer string) (string, error) { return Repo("").RevertPush(squash, trailer) }

// RevertPush is the package RevertPush on the child's trunk, remote and main checkout.
func (r Repo) RevertPush(squash, trailer string) (string, error) {
	return AnchorIfAbsent(trailer, r.landedBase, func(trailer string) (string, error) {
		var err error
		started := time.Now()
		for range 3 {
			var sha string
			if sha, err = r.revertPushOnce(squash, trailer); !errors.As(err, new(*BaseMoved)) {
				return sha, err
			}
			if time.Since(started) > pushDeadline {
				break // a slow remote: the caller's next tick retries, within the lock's timeout
			}
		}
		return "", err
	})
}

func (r Repo) revertPushOnce(squash, trailer string) (string, error) {
	remote := r.ForgeRemote()
	if _, err := r.fetchFFFor(remote, LandStrategyPush); err != nil {
		return "", err
	}
	if sha, err := r.landedBase(trailer); err == nil || !errors.Is(err, ErrNotLanded) {
		return sha, err // the fetch brought the revert in: a push killed earlier did land
	}
	if err := r.mainClean(); err != nil {
		return "", err
	}
	base, err := r.run("rev-parse", r.mainline())
	if err != nil {
		return "", err
	}
	sha, err := r.RevertOnto(base, squash, trailer)
	if err != nil {
		return "", err
	}
	if err := r.pushMain(remote, sha, base); err != nil {
		return "", err
	}
	if err := r.ffMainline(sha, base); err != nil {
		return "", err
	}
	return sha, nil
}

// FetchMainlineBeforeCut is what Signal accept, pivot escalate and Surgery call before
// they cut a branch: under push it fetches and fast-forwards local main (no answer
// proceeds on local main with the one mainline.fetch_failed warning; main ahead or
// diverged is an error, so nothing is cut). Under gitlab every failure is an error.
// Under local it does nothing.
func (r Repo) FetchMainlineBeforeCut() error {
	name, err := LandStrategyName()
	if err != nil || (name != LandStrategyPush && name != LandStrategyGitlab) {
		return err
	}
	_, err = r.FetchMainlineAt(name)
	return err
}

// NoteNoAnswerForTest sets (or, nil, clears) r's last fetch no-answer.
func NoteNoAnswerForTest(r Repo, na *RemoteNoAnswer) {
	if na == nil {
		lastNoAnswer.Delete(r)
		return
	}
	lastNoAnswer.Store(r, na)
}
