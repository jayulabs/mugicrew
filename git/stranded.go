package git

import (
	"slices"
	"strings"
)

// StrandedBead is one bead whose work integrated into a stranded range: the kind key a
// `<Kind>: <id>` trailer carries (lowercased) and its id.
type StrandedBead struct{ Kind, ID string }

// StrandedWork is what lies past a landed Tip on a container branch head: the beads whose
// trailers are there and the paths that differ. Known is false when either commit is gone,
// so a missing range never reads as nothing stranded.
type StrandedWork struct {
	Known bool
	Beads []StrandedBead
	Paths []string
}

// StrandedWork reads the range once. kinds are the lowercase kinds a trailer may name. When
// tip is an ancestor of head the range is Tip..head: its trailers and the paths that differ.
// A branch rewritten after its pin has no range, and rebasing it onto newer mainline puts
// mainline's own commits in head's history, so the stranded commits are those on head that
// are on neither tip nor mainline (the ref the exit reads) and carry no trailer tip's history
// carries; the beads are those commits' trailers and the paths are what they touch. A commit
// with no trailer is kept, so the lists err toward "absent". A mainline that does not
// resolve bounds nothing.
func (r Repo) StrandedWork(tip, head, mainline string, kinds []string) (StrandedWork, error) {
	if tip == "" || head == "" || !r.HasCommit(tip) || !r.HasCommit(head) {
		return StrandedWork{}, nil
	}
	if !r.IsAncestor(tip, head) {
		return r.rewrittenStranded(tip, head, mainline, kinds)
	}
	out, err := r.run("log", "--format=%B%x1e", head, "^"+tip)
	if err != nil {
		return StrandedWork{}, err
	}
	names, err := r.run("diff", "--name-only", tip, head)
	if err != nil {
		return StrandedWork{}, err
	}
	return StrandedWork{Known: true, Beads: trailerBeads(out, kinds), Paths: splitLines(names)}, nil
}

// rewrittenStranded is StrandedWork's arm for a head that does not descend from tip.
func (r Repo) rewrittenStranded(tip, head, mainline string, kinds []string) (StrandedWork, error) {
	old, err := r.run("log", "--format=%B%x1e", tip)
	if err != nil {
		return StrandedWork{}, err
	}
	on := map[StrandedBead]bool{}
	for _, b := range trailerBeads(old, kinds) {
		on[b] = true
	}
	args := []string{"log", "--format=%x1e%B%x1d", "--name-only", head, "^" + tip}
	if mainline != "" && r.HasCommit(mainline) {
		args = append(args, "^"+mainline)
	}
	out, err := r.run(args...)
	if err != nil {
		return StrandedWork{}, err
	}
	w := StrandedWork{Known: true}
	seenBead, seenPath := map[StrandedBead]bool{}, map[string]bool{}
	for _, c := range strings.Split(out, "\x1e") {
		msg, files, ok := strings.Cut(c, "\x1d")
		if !ok {
			continue
		}
		beads := trailerBeads(msg, kinds)
		if slices.ContainsFunc(beads, func(b StrandedBead) bool { return on[b] }) {
			continue
		}
		for _, b := range beads {
			if !seenBead[b] {
				seenBead[b] = true
				w.Beads = append(w.Beads, b)
			}
		}
		for _, p := range splitLines(files) {
			if !seenPath[p] {
				seenPath[p] = true
				w.Paths = append(w.Paths, p)
			}
		}
	}
	slices.Sort(w.Paths)
	return w, nil
}

func splitLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// trailerBeads are the distinct `<Kind>: <id>` trailer lines of log output, in first-seen order.
func trailerBeads(log string, kinds []string) []StrandedBead {
	var out []StrandedBead
	seen := map[StrandedBead]bool{}
	for _, l := range strings.Split(log, "\n") {
		key, id, ok := strings.Cut(strings.TrimRight(l, "\r"), ": ")
		if !ok || id == "" || strings.ContainsAny(id, " \t") || key == "" {
			continue
		}
		k := strings.ToLower(key)
		if key != strings.ToUpper(k[:1])+k[1:] {
			continue
		}
		found := false
		for _, kk := range kinds {
			if kk == k {
				found = true
			}
		}
		b := StrandedBead{k, id}
		if found && !seen[b] {
			seen[b] = true
			out = append(out, b)
		}
	}
	return out
}

// PrototypeRef is the side ref a Chart's prototype commits to (ADR 0009):
// refs/mugicrew/prototypes/<chart-id>, reachable for lineage and never merged.
func PrototypeRef(chartID string) string { return "refs/mugicrew/prototypes/" + chartID }

// CopyRefIfAbsent points dst at src's commit, create-only: a missing src copies nothing,
// and an existing dst is never overwritten, so a re-run adds nothing twice.
func (r Repo) CopyRefIfAbsent(src, dst string) error {
	sha, err := r.run("rev-parse", "--verify", "--quiet", src+"^{commit}")
	if err != nil {
		return nil // no such ref: nothing to copy
	}
	if _, err := r.run("rev-parse", "--verify", "--quiet", dst); err == nil {
		return nil
	}
	_, err = r.run("update-ref", dst, sha, strings.Repeat("0", len(sha)))
	return err
}
