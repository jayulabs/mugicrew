package main

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/git"
)

// doctorPushDeadline is the credential probe's and fetch's deadline (ADR 0456 §6); a var so
// a test can shorten it.
var doctorPushDeadline = 30 * time.Second

// pushGate is whether land_strategy is push.
func pushGate(string) bool {
	s, err := git.LandStrategyName()
	return err == nil && s == git.LandStrategyPush
}

// pushTarget is one repo the push group reads: the Workspace's (context "") or a declared one.
type pushTarget struct {
	label string
	repo  git.Repo
}

// doctorPushOpenLandings lists the open Landings as bd JSON; a var so tests stub it.
var doctorPushOpenLandings = func(root string) (string, error) {
	return doctorBD(root, "list", "--label", "kind:landing", "-n", "0", "--json")
}

// gitDeadline runs git args in dir with prompts disabled under doctorPushDeadline, returning
// stdout and, on failure, an error whose text is git's stderr verbatim.
func gitDeadline(dir string, args ...string) (string, error) {
	return git.RunDeadline(dir, doctorPushDeadline, args...)
}

// checkPush is doctor's read-only push group, under land_strategy=push only: a resolvable
// remote per repo, one credential probe per distinct remote, local main ahead of or diverged
// from the remote's, and the Landings waiting on a remote. It may fetch the tracking ref but
// never moves main, and offers no fix that pushes.
func checkPush(root string) []result {
	if root == "" || !pushGate(root) {
		return nil
	}
	targets := []pushTarget{{"Workspace", git.Repo("")}}
	repos := git.DeclaredRepos()
	for _, name := range slices.Sorted(maps.Keys(repos)) {
		targets = append(targets, pushTarget{"repo " + name, git.Repo(filepath.Join(root, repos[name]))})
	}
	var out []result
	probed := map[string]error{} // URL -> probe result
	var order []string
	probeOf := map[string]pushTarget{}
	type resolved struct {
		t           pushTarget
		remote, url string
	}
	var good []resolved
	for _, t := range targets {
		remote := t.repo.ForgeRemote()
		dir := string(t.repo)
		if dir == "" {
			dir = root
		}
		url, err := gitDeadline(dir, "config", "--get", "remote."+remote+".url")
		if err != nil || url == "" {
			out = append(out, problem(stFail, "push remote "+t.label, "no remote "+remote+" is configured", "the "+t.label+" has a resolvable git remote",
				manual("", "add the remote: git remote add "+remote+" <url>")))
			continue
		}
		good = append(good, resolved{t, remote, url})
		if _, seen := probeOf[url]; !seen {
			probeOf[url] = t
			order = append(order, url)
		}
	}
	for _, url := range order {
		t := probeOf[url]
		dir := string(t.repo)
		if dir == "" {
			dir = root
		}
		remote := t.repo.ForgeRemote()
		_, err := gitDeadline(dir, "ls-remote", remote, "refs/heads/"+mainOf(t.repo))
		probed[url] = err
		name := "push credential " + url
		if err != nil {
			out = append(out, problem(stFail, name, err.Error(), "git reaches and reads the remote without a prompt",
				manual("", "fix the remote URL or its credential, then re-run doctor")))
			continue
		}
		out = append(out, quiet(stOK, name, "remote answers; write permission is not probed"))
	}
	for _, g := range good {
		if probed[g.url] != nil {
			continue
		}
		out = append(out, pushAhead(root, g.t, g.remote)...)
	}
	return append(out, pushWaiting(root)...)
}

func mainOf(r git.Repo) string {
	if r == "" {
		return git.Mainline()
	}
	return r.Mainline()
}

// pushAhead fetches the remote's main into its tracking ref (never main itself) and compares.
func pushAhead(root string, t pushTarget, remote string) []result {
	dir := string(t.repo)
	if dir == "" {
		dir = root
	}
	main := mainOf(t.repo)
	tracking := "refs/remotes/" + remote + "/" + main
	name := "push main " + t.label
	if _, err := gitDeadline(dir, "fetch", "--quiet", remote, "+refs/heads/"+main+":"+tracking); err != nil {
		return []result{problem(stFail, name, err.Error(), "the remote's "+main+" can be fetched", manual("", "fix the remote, then re-run doctor"))}
	}
	local, err1 := gitDeadline(dir, "rev-parse", "refs/heads/"+main)
	remoteSha, err2 := gitDeadline(dir, "rev-parse", tracking+"^{commit}")
	if err1 != nil || err2 != nil {
		return []result{quiet(stSkip, name, "cannot read local or remote "+main)}
	}
	const pre = "local main is level with or behind the remote's"
	switch {
	case local == remoteSha:
	case t.repo.IsAncestor(local, remoteSha): // behind: the next land fast-forwards it
	case t.repo.IsAncestor(remoteSha, local):
		return []result{problem(stFail, name, "local "+main+" is ahead of "+remote+"/"+main, pre,
			manual("", "push the unpushed commits by hand: git push "+remote+" "+main))}
	default:
		return []result{problem(stFail, name, "local "+main+" has diverged from "+remote+"/"+main, pre,
			manual("", "reconcile by hand; nothing here moves main"))}
	}
	return []result{quiet(stOK, name, "not ahead of or diverged from "+remote+"/"+main)}
}

// pushWaiting is one WARN per open Landing whose body carries the No answer: logged line.
func pushWaiting(root string) []result {
	if bdServerMismatch {
		return bdMismatchSkip("push landings")
	}
	out, err := doctorPushOpenLandings(root)
	var ls []struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if isBDTimeout(err) {
		return []result{bdTimeoutRow("push landings")}
	}
	if err != nil || json.Unmarshal([]byte(out), &ls) != nil {
		return []result{quiet(stSkip, "push landings", "cannot list open Landings")}
	}
	var rows []result
	for _, l := range ls {
		if bd.HasBodyLine(l.Description, bd.NoAnswerLine) {
			rows = append(rows, problem(stWarn, "landing waiting "+l.Title, "its remote gives no answer", "no open Landing waits on a remote",
				manual("", "fix the remote or its credential; the Landing retries every tick")))
		}
	}
	return rows
}
