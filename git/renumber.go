package git

import (
	"errors"
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strings"
)

// The rule points of ADR 0397's renumber-only check, as a reject names them;
// PointSplit is ADR 0436's, for a split number's token that resolves to no one file.
const (
	PointPair     = "pair"
	PointReplay   = "replay"
	PointCompare  = "compare"
	PointOwnLines = "own-lines"
	PointSweep    = "sweep"
	PointSplit    = "split"
)

// Renamed is one numbered file the new head carries under a new number: its
// path in the new head, its path in the approved pin, and the padded old and new
// numbers (0394, 0395).
type Renamed struct {
	Path, OldPath, Old, New string
}

// RenumberVerdict is VerifyRenumber's answer. Accept lists the renames made. A
// reject names the failed Point and the first differing File, with Detail saying
// how. A git failure is never a verdict: VerifyRenumber returns it as an error.
type RenumberVerdict struct {
	Accept  bool
	Renames []Renamed
	Point   string
	File    string
	Detail  string
}

func rejectRenumber(point, file, format string, a ...any) RenumberVerdict {
	return RenumberVerdict{Point: point, File: file, Detail: fmt.Sprintf(format, a...)}
}

// VerifyRenumber judges whether newHead is oldPin, the approved squash, replayed
// onto a new base modulo its own renumber (ADR 0397 points 1–6, amended for a split
// number by ADR 0436): the check both the Jinbe and Nami hooks call. Each side's base is merge-base(mainline, tip). The
// replay needs git >= 2.40 (merge-tree --write-tree with --merge-base, like
// Revert's). Every git failure is an error, so the caller retries next tick.
func (r Repo) VerifyRenumber(rules []Rule, oldPin, newHead, mainline string) (RenumberVerdict, error) {
	ob, err := r.run("merge-base", mainline, oldPin)
	if err != nil {
		return RenumberVerdict{}, err
	}
	nb, err := r.run("merge-base", mainline, newHead)
	if err != nil {
		return RenumberVerdict{}, err
	}

	// pair
	oldAdded, err := r.addedPaths(ob, oldPin)
	if err != nil {
		return RenumberVerdict{}, err
	}
	newAdded, err := r.addedPaths(nb, newHead)
	if err != nil {
		return RenumberVerdict{}, err
	}
	renames, mapping, split, bad := pairRenumbered(rules, oldAdded, newAdded)
	if bad != nil {
		return *bad, nil
	}
	if len(mapping) == 0 && len(split) == 0 {
		return rejectRenumber(PointPair, "", "no numbered file changes its number: not a renumber lap"), nil
	}

	// replay
	out, err := r.runOut("merge-tree", "--write-tree", "--name-only", "--merge-base="+ob, nb, oldPin)
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && ee.ExitCode() == 1 { // exit 1 is a conflict; any other code is a git failure
			file := ""
			if lines := strings.Split(out, "\n"); len(lines) > 1 {
				file = lines[1]
			}
			return rejectRenumber(PointReplay, file, "the approved squash does not replay cleanly onto the new base"), nil
		}
		return RenumberVerdict{}, err
	}
	tree, _, _ := strings.Cut(out, "\n")

	// compare, own-lines, sweep, split
	oldPaths := map[string]string{} // new path -> old path
	for _, rn := range renames {
		oldPaths[rn.Path] = rn.OldPath
	}
	oldSide := map[string]bool{}
	for _, rn := range renames {
		oldSide[rn.OldPath] = true
	}
	added, err := r.addedLines(ob, oldPin)
	if err != nil {
		return RenumberVerdict{}, err
	}
	diffed, err := r.run("diff", "--no-renames", "--name-only", "-z", tree, newHead)
	if err != nil {
		return RenumberVerdict{}, err
	}
	var files []string // new-head paths to check, in a stable order
	for _, p := range strings.Split(diffed, "\x00") {
		if p != "" && !(oldSide[p] && oldPaths[p] == "") { // a renamed file's old path is judged under its new one
			files = append(files, p)
		}
	}
	for old := range added { // a sweep miss hides in a file the replay left identical
		p := old
		for np, op := range oldPaths {
			if op == old {
				p = np
			}
		}
		files = append(files, p)
	}
	slices.Sort(files)
	files = slices.Compact(files)

	for _, p := range files {
		op := p
		if o, ok := oldPaths[p]; ok {
			op = o
		}
		tl, tok, err := r.blobLines(tree, op)
		if err != nil {
			return RenumberVerdict{}, err
		}
		nl, nok, err := r.blobLines(newHead, p)
		if err != nil {
			return RenumberVerdict{}, err
		}
		if !tok && !nok {
			continue
		}
		if tok != nok {
			return rejectRenumber(PointCompare, p, "file is %s in the new head only", map[bool]string{true: "dropped", false: "added"}[tok]), nil
		}
		if len(tl) != len(nl) {
			return rejectRenumber(PointCompare, p, "line count %d vs %d", len(tl), len(nl)), nil
		}
		own := added[op]
		for i, t := range tl {
			n := nl[i]
			if t == n && !own[t] {
				continue
			}
			want, why := substituteLine(tl, i, op, mapping, split)
			if t == n {
				if why != "" {
					return rejectRenumber(PointSplit, p, "line %d: %s: %q", i+1, why, t), nil
				}
				if want != t {
					return rejectRenumber(PointSweep, p, "line %d keeps its old number: %q", i+1, t), nil
				}
				continue
			}
			if !own[t] {
				return rejectRenumber(PointOwnLines, p, "line %d changes a line the approved squash did not add: %q", i+1, t), nil
			}
			if why != "" {
				return rejectRenumber(PointSplit, p, "line %d: %s: %q", i+1, why, t), nil
			}
			if want != n {
				return rejectRenumber(PointCompare, p, "line %d is not its renumbered substitution: %q → %q", i+1, t, n), nil
			}
		}
	}
	return RenumberVerdict{Accept: true, Renames: renames}, nil
}

// addedPaths is every file tip adds over base.
func (r Repo) addedPaths(base, tip string) ([]string, error) {
	out, err := r.run("diff", "--no-renames", "--name-only", "--diff-filter=A", "-z", base, tip)
	if err != nil {
		return nil, err
	}
	var ps []string
	for _, p := range strings.Split(out, "\x00") {
		if p != "" {
			ps = append(ps, p)
		}
	}
	return ps, nil
}

// splitFile is one paired file under a split number: its path in the pin, its name
// stem (base name without the number, the dash after it and the extension), its
// path and number in the new head (the old number for the keeper).
type splitFile struct {
	Path, Stem, NewPath, New string
}

// pairRenumbered pairs the numbered files the old squash adds with the new
// squash's, one to one by (rule, path minus its digits), and returns the renames,
// the old→new number map for a number every file leaves to one new number, and
// the split numbers (ADR 0436): an old number some paired file leaves and some
// keeps, with every paired file under it. A non-nil reject names the first path
// that does not pair.
func pairRenumbered(rules []Rule, oldAdded, newAdded []string) ([]Renamed, map[string]string, map[string][]splitFile, *RenumberVerdict) {
	type key struct {
		rule int
		slug string
	}
	index := func(paths []string) (map[key]string, *RenumberVerdict) {
		m := map[key]string{}
		for _, p := range paths {
			i, err := ruleOf(rules, p)
			if err != nil {
				v := rejectRenumber(PointPair, p, "%v", err)
				return nil, &v
			}
			if i < 0 {
				continue
			}
			k := key{i, seqSlug(rules[i], p)}
			if prev, dup := m[k]; dup {
				v := rejectRenumber(PointPair, p, "collides with %s", prev)
				return nil, &v
			}
			m[k] = p
		}
		return m, nil
	}
	om, bad := index(oldAdded)
	if bad != nil {
		return nil, nil, nil, bad
	}
	nm, bad := index(newAdded)
	if bad != nil {
		return nil, nil, nil, bad
	}
	var renames []Renamed
	groups := map[string][]splitFile{} // old number -> every paired file under it
	var order []string                 // old numbers, first seen first
	keys := make([]key, 0, len(om))
	for k := range om {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(a, b key) int { return strings.Compare(om[a], om[b]) })
	for _, k := range keys {
		op := om[k]
		np, ok := nm[k]
		if !ok {
			v := rejectRenumber(PointPair, op, "the approved squash adds this numbered file; the new head does not (dropped, or its slug or directory changed)")
			return nil, nil, nil, &v
		}
		delete(nm, k)
		_, _, od := seqParts(rules[k.rule], op)
		_, _, nd := seqParts(rules[k.rule], np)
		if _, seen := groups[od]; !seen {
			order = append(order, od)
		}
		groups[od] = append(groups[od], splitFile{Path: op, Stem: nameStem(rules[k.rule], op), NewPath: np, New: nd})
		if od != nd {
			renames = append(renames, Renamed{Path: np, OldPath: op, Old: od, New: nd})
		}
	}
	if len(nm) > 0 {
		var extra []string
		for _, p := range nm {
			extra = append(extra, p)
		}
		slices.Sort(extra)
		v := rejectRenumber(PointPair, extra[0], "the new head adds this numbered file; the approved squash does not")
		return nil, nil, nil, &v
	}
	mapping := map[string]string{}
	split := map[string][]splitFile{}
	for _, od := range order {
		var movers []splitFile
		for _, f := range groups[od] {
			if f.New != od {
				movers = append(movers, f)
			}
		}
		switch {
		case len(movers) == 0: // not part of the lap
		case len(movers) < len(groups[od]): // a keeper stays: a split number
			split[od] = groups[od]
		default:
			for _, m := range movers[1:] {
				if m.New != movers[0].New {
					v := rejectRenumber(PointPair, m.NewPath, "number %s maps to both %s and %s", od, movers[0].New, m.New)
					return nil, nil, nil, &v
				}
			}
			mapping[od] = movers[0].New
		}
	}
	return renames, mapping, split, nil
}

// nameStem is p's base name without the rule's number, the dash after it and the
// extension: what a slug after a token must prefix.
func nameStem(r Rule, p string) string {
	m := r.re.FindStringSubmatchIndex(p)
	if m == nil {
		return ""
	}
	return strings.TrimSuffix(strings.TrimPrefix(p[m[3]:], "-"), path.Ext(p))
}

// addedLines is, per file the squash base..tip touches, the set of lines it adds.
func (r Repo) addedLines(base, tip string) (map[string]map[string]bool, error) {
	out, err := r.runRaw("diff", "--no-ext-diff", "--no-textconv", "--no-color", "--no-renames", "-U0", base, tip)
	if err != nil {
		return nil, err
	}
	files := map[string]map[string]bool{}
	var cur map[string]bool
	inHunk := false
	for _, l := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(l, "diff --git "):
			inHunk, cur = false, nil
		case strings.HasPrefix(l, "+++ "):
			if !inHunk {
				if p, ok := strings.CutPrefix(l, "+++ b/"); ok {
					cur = map[string]bool{}
					files[p] = cur
				} else { // +++ /dev/null: a deletion adds no lines
					cur = nil
				}
			}
		case strings.HasPrefix(l, "@@"):
			inHunk = true
		case inHunk && cur != nil && strings.HasPrefix(l, "+"):
			cur[l[1:]] = true
		}
	}
	return files, nil
}

// blobLines is path's lines at rev, and whether it exists there.
func (r Repo) blobLines(rev, path string) ([]string, bool, error) {
	ls, err := r.run("ls-tree", rev, "--", path)
	if err != nil {
		return nil, false, err
	}
	if ls == "" {
		return nil, false, nil
	}
	out, err := r.runRaw("cat-file", "blob", rev+":"+path)
	if err != nil {
		return nil, false, err
	}
	return strings.Split(out, "\n"), true, nil
}

var alnumRun = regexp.MustCompile(`[0-9A-Za-z]+`)

var slugRun = regexp.MustCompile(`^[0-9A-Za-z-]+`)

// slugAfter is the slug that follows the token ending at column e of lines[i]: the
// path form NNNN-slug, or NNNN (slug…), the parenthesis on the next line when the
// number ends its own. "" is a bare token.
func slugAfter(lines []string, i, e int) string {
	rest := lines[i][e:]
	if strings.HasPrefix(rest, "-") {
		return slugRun.FindString(rest[1:])
	}
	trim := strings.TrimLeft(rest, " \t")
	if trim == "" && i+1 < len(lines) {
		trim = strings.TrimLeft(lines[i+1], " \t")
	}
	if strings.HasPrefix(trim, "(") {
		return slugRun.FindString(trim[1:])
	}
	return ""
}

// fileOfSlug is the one file whose stem the slug prefixes; nil, with why, when it
// prefixes none or several.
func fileOfSlug(files []splitFile, slug string) (*splitFile, string) {
	var hit *splitFile
	for k := range files {
		if strings.HasPrefix(files[k].Stem, slug) {
			if hit != nil {
				return nil, fmt.Sprintf("slug %q names several files", slug)
			}
			hit = &files[k]
		}
	}
	if hit == nil {
		return nil, fmt.Sprintf("slug %q names no file", slug)
	}
	return hit, ""
}

// resolveSplitToken is the file under a split number that the token of num at
// lines[i][s:e] (in the file at pin path fpath) means (ADR 0436 points 3–5): a
// slug-qualified token is the file its slug names; a bare one on the first line of
// one of the files is that file, else the one file every slug-qualified reference
// above it names. Nil, with why, when no one file. A pure function: no git call.
func resolveSplitToken(files []splitFile, num, fpath string, lines []string, i, s, e int) (*splitFile, string) {
	if slug := slugAfter(lines, i, e); slug != "" {
		return fileOfSlug(files, slug)
	}
	if i == 0 {
		for k := range files {
			if files[k].Path == fpath {
				return &files[k], ""
			}
		}
	}
	var hit *splitFile
	for j := 0; j <= i; j++ {
		for _, loc := range alnumRun.FindAllStringIndex(lines[j], -1) {
			if lines[j][loc[0]:loc[1]] != num || (j == i && loc[0] >= s) {
				continue
			}
			slug := slugAfter(lines, j, loc[1])
			if slug == "" {
				continue
			}
			f, why := fileOfSlug(files, slug)
			if f == nil {
				return nil, "a reference above it does not resolve: " + why
			}
			if hit != nil && hit != f {
				return nil, "references above it name two files"
			}
			hit = f
		}
	}
	if hit == nil {
		return nil, "no slug-qualified reference above it"
	}
	return hit, ""
}

// substituteLine is the expected form of lines[i] in the new head: a token of a
// split number becomes the new number of the file it resolves to, any other goes
// through mapping. why is non-empty when a split token resolved to no one file
// (that token is left as written).
func substituteLine(lines []string, i int, fpath string, mapping map[string]string, split map[string][]splitFile) (want, why string) {
	line := lines[i]
	var b strings.Builder
	at := 0
	for _, loc := range alnumRun.FindAllStringIndex(line, -1) {
		run := line[loc[0]:loc[1]]
		b.WriteString(line[at:loc[0]])
		at = loc[1]
		if files, isSplit := split[run]; isSplit {
			f, w := resolveSplitToken(files, run, fpath, lines, i, loc[0], loc[1])
			if f == nil {
				if why == "" {
					why = w
				}
			} else {
				run = f.New
			}
		} else if n, ok := mapping[run]; ok {
			run = n
		}
		b.WriteString(run)
	}
	b.WriteString(line[at:])
	return b.String(), why
}
