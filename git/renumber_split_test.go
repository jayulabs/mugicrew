package git

import (
	"strings"
	"testing"
)

// The split-number fixture: a branch adds two (or three) ADRs under 0428 plus
// files that cite them; the pin is the approved squash, the head replays it onto
// a moved mainline and moves the mover(s) off 0428 (ADR 0436).

const (
	splitKeeper = "docs/adr/0428-sib-keeper.md"
	splitMover  = "docs/adr/0428-sib-mover.md"
	splitExtra  = "docs/adr/0428-sib-extra.md"
	splitMoverH = "docs/adr/0430-sib-mover.md"
	splitExtraH = "docs/adr/0431-sib-extra.md"
)

// A template's @M is the mover's number (0428 in the pin, 0430 in the head) and
// @N the second mover's (0431 in the head).
const (
	keeperT = "# ADR 0428: the keeper\n\nSelf: ADR 0428 (sib-keeper).\nSibling: ADR @M (sib-mover).\n"
	// the keeper's slug wrapped onto the next line
	keeperWrapT = keeperT + "Wrapped: ADR 0428\n(sib-keeper) here.\n"
	moverT      = "# ADR @M: the mover\n\nOwn: ADR @M (sib-mover).\nLater: ADR @M §1.\nKept: ADR 0428 (sib-keeper).\n"
	notesT      = "Cites ADR 0428 (sib-keeper).\nCites ADR @M (sib-mover).\n"
	notesPathT  = notesT + "Path: docs/adr/@M-sib-mover.md\nPath: docs/adr/0428-sib-keeper.md\n"
)

type splitSpec struct {
	files map[string]string // pin path -> template
	moves map[string]string // pin path -> head path
	nums  map[string]string // placeholder -> number in the head
}

func twoFiles(keeper, notes string) splitSpec {
	return splitSpec{
		files: map[string]string{splitKeeper: keeper, splitMover: moverT, "notes.md": notes},
		moves: map[string]string{splitMover: splitMoverH},
		nums:  map[string]string{"@M": "0430"},
	}
}

func (s splitSpec) with(path, body string) splitSpec {
	f := map[string]string{}
	for k, v := range s.files {
		f[k] = v
	}
	f[path] = body
	s.files = f
	return s
}

// build makes the repo, the pin and the head; mut runs on the head's tree.
func (s splitSpec) build(t *testing.T, mut func()) (pin, head string) {
	t.Helper()
	newRepo(t)
	writeAll(t, map[string]string{"docs/adr/0001-x.md": "# ADR 0001\n", "mainline.txt": "one\n"})
	commitAll(t, "base")
	mustGit(t, "checkout", "-q", "-b", "feature")
	pinFiles, headFiles := map[string]string{}, map[string]string{}
	for p, tmpl := range s.files {
		pinFiles[p] = tmpl
		headFiles[p] = tmpl
		for ph, n := range s.nums {
			pinFiles[p] = strings.ReplaceAll(pinFiles[p], ph, "0428")
			headFiles[p] = strings.ReplaceAll(headFiles[p], ph, n)
		}
	}
	// paths carry their own placeholder-free numbers; the head path comes from moves
	writeAll(t, pinFiles)
	pin = commitAll(t, "feature")
	mustGit(t, "checkout", "-q", "main")
	writeAll(t, map[string]string{"mainline.txt": "one\ntwo\n"})
	commitAll(t, "mainline moves on")
	mustGit(t, "checkout", "-q", "--detach", "main")
	mustGit(t, "cherry-pick", "--no-commit", pin)
	for from, to := range s.moves {
		mustGit(t, "mv", from, to)
	}
	for p, body := range headFiles {
		if to, ok := s.moves[p]; ok {
			p = to
		}
		writeAll(t, map[string]string{p: body})
	}
	if mut != nil {
		mut()
	}
	head = commitAll(t, "head")
	mustGit(t, "checkout", "-q", "main")
	return pin, head
}

func (s splitSpec) verdict(t *testing.T, mut func()) RenumberVerdict {
	t.Helper()
	pin, head := s.build(t, mut)
	return verify(t, pin, head, "main")
}

func wantAccept(t *testing.T, v RenumberVerdict, renames int) {
	t.Helper()
	if !v.Accept || len(v.Renames) != renames {
		t.Fatalf("verdict = %+v, want accept with %d renames", v, renames)
	}
}

func TestVerifyRenumberCarriesASplitNumber(t *testing.T) {
	t.Run("one mover, one keeper, four token shapes", func(t *testing.T) {
		v := twoFiles(keeperT, notesT).verdict(t, nil)
		wantAccept(t, v, 1)
		want := Renamed{Path: splitMoverH, OldPath: splitMover, Old: "0428", New: "0430"}
		if v.Renames[0] != want {
			t.Errorf("rename = %+v, want %+v", v.Renames[0], want)
		}
	})
	t.Run("the keeper's slug wrapped onto the next line", func(t *testing.T) {
		wantAccept(t, twoFiles(keeperWrapT, notesT).verdict(t, nil), 1)
	})
	t.Run("a path-form reference to the mover in a third file", func(t *testing.T) {
		wantAccept(t, twoFiles(keeperT, notesPathT).verdict(t, nil), 1)
	})
	t.Run("one keeper and two movers to different numbers", func(t *testing.T) {
		s := threeFiles()
		wantAccept(t, s.verdict(t, nil), 2)
	})
	// The accepted residual risk (Spec, Further Notes): a file cites one sibling
	// with its slug, then names another bare for the first time. The bare token
	// reads as the first sibling, so a head that leaves it carries.
	t.Run("a bare first mention after another file's slug follows that slug", func(t *testing.T) {
		notes := "Cites ADR 0428 (sib-keeper).\nThen ADR 0428 for the mover.\nCites ADR @M (sib-mover).\n"
		wantAccept(t, twoFiles(keeperT, notes).verdict(t, nil), 1)
	})
}

func threeFiles() splitSpec {
	extra := "# ADR @N: the extra\n\nOwn: ADR @N (sib-extra).\n"
	notes := "Cites ADR 0428 (sib-keeper).\nCites ADR @M (sib-mover).\nCites ADR @N (sib-extra).\n"
	return splitSpec{
		files: map[string]string{splitKeeper: keeperT, splitMover: moverT, splitExtra: extra, "notes.md": notes},
		moves: map[string]string{splitMover: splitMoverH, splitExtra: splitExtraH},
		nums:  map[string]string{"@M": "0430", "@N": "0431"},
	}
}

func TestVerifyRenumberRejectsASplitLap(t *testing.T) {
	full := twoFiles(keeperWrapT, notesPathT)
	cases := []struct {
		name, point, file string
		mut               func(t *testing.T)
	}{
		{"sweep: a slug-qualified mover reference left", PointSweep, "notes.md", func(t *testing.T) {
			edit(t, "notes.md", replaceOnce("Cites ADR 0430 (sib-mover)", "Cites ADR 0428 (sib-mover)"))
		}},
		{"sweep: the mover's title left", PointSweep, splitMoverH, func(t *testing.T) {
			edit(t, splitMoverH, replaceOnce("# ADR 0430", "# ADR 0428"))
		}},
		{"sweep: a resolved bare mover reference left", PointSweep, splitMoverH, func(t *testing.T) {
			edit(t, splitMoverH, replaceOnce("Later: ADR 0430", "Later: ADR 0428"))
		}},
		{"sweep: a path-form mover reference left", PointSweep, "notes.md", func(t *testing.T) {
			edit(t, "notes.md", replaceOnce("docs/adr/0430-sib-mover.md", "docs/adr/0428-sib-mover.md"))
		}},
		{"compare: a slug-qualified keeper reference swept", PointCompare, "notes.md", func(t *testing.T) {
			edit(t, "notes.md", replaceOnce("Cites ADR 0428 (sib-keeper)", "Cites ADR 0430 (sib-keeper)"))
		}},
		{"compare: the keeper's title swept", PointCompare, splitKeeper, func(t *testing.T) {
			edit(t, splitKeeper, replaceOnce("# ADR 0428", "# ADR 0430"))
		}},
		{"compare: a wrapped keeper reference swept", PointCompare, splitKeeper, func(t *testing.T) {
			edit(t, splitKeeper, replaceOnce("Wrapped: ADR 0428", "Wrapped: ADR 0430"))
		}},
		{"compare: a path-form keeper reference swept", PointCompare, "notes.md", func(t *testing.T) {
			edit(t, "notes.md", replaceOnce("docs/adr/0428-sib-keeper.md", "docs/adr/0430-sib-keeper.md"))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			wantReject(t, full.verdict(t, func() { c.mut(t) }), c.point, c.file)
		})
	}

	t.Run("compare: a reference swept to another mover's number", func(t *testing.T) {
		v := threeFiles().verdict(t, func() {
			edit(t, "notes.md", replaceOnce("ADR 0430 (sib-mover)", "ADR 0431 (sib-mover)"))
		})
		wantReject(t, v, PointCompare, "notes.md")
	})

	t.Run("pair: no keeper, both files leave to different numbers", func(t *testing.T) {
		s := threeFiles()
		delete(s.files, splitKeeper)
		s.files["notes.md"] = "Cites ADR @M (sib-mover).\nCites ADR @N (sib-extra).\n"
		wantReject(t, s.verdict(t, nil), PointPair, splitMoverH)
	})

	// each of these tokens resolves to no one file, once swept and once left
	splits := []struct {
		name, file string
		spec       func(tok string) splitSpec // tok is the bare token's template
	}{
		{"a bare token in a third file with no reference above it", "bare.md", func(tok string) splitSpec {
			return twoFiles(keeperT, notesT).with("bare.md", "Bare: ADR "+tok+" alone.\n")
		}},
		{"a bare token below references to both files", "notes.md", func(tok string) splitSpec {
			return twoFiles(keeperT, notesT+"Bare: ADR "+tok+" here.\n")
		}},
		{"a slug cut so short it prefixes both files", "notes.md", func(tok string) splitSpec {
			return twoFiles(keeperT, notesT+"Short: ADR "+tok+" (sib).\n")
		}},
		{"a slug that prefixes neither file", "notes.md", func(tok string) splitSpec {
			return twoFiles(keeperT, notesT+"Neither: ADR "+tok+" (keeper).\n")
		}},
		{"a bare token in a mover's body below its title", splitMoverH, func(tok string) splitSpec {
			return twoFiles(keeperT, notesT).with(splitMover, "# ADR @M: the mover\n\nBody: ADR "+tok+" plainly.\n")
		}},
	}
	for _, c := range splits {
		for _, swept := range []bool{true, false} {
			name := c.name + " (left)"
			tok := "0428"
			if swept {
				name, tok = c.name+" (swept)", "@M"
			}
			t.Run("split: "+name, func(t *testing.T) {
				v := c.spec(tok).verdict(t, nil)
				wantReject(t, v, PointSplit, c.file)
				if !strings.Contains(v.Detail, "line ") {
					t.Errorf("detail %q names no line", v.Detail)
				}
			})
		}
	}

	t.Run("split detail names why: references to two files", func(t *testing.T) {
		v := twoFiles(keeperT, notesT+"Bare: ADR @M here.\n").verdict(t, nil)
		if !strings.Contains(v.Detail, "two files") {
			t.Errorf("detail = %q", v.Detail)
		}
	})

	t.Run("own-lines still wins over split on a mainline line", func(t *testing.T) {
		// the replay keeps mainline.txt; a sweep of it is a line the squash didn't add
		v := twoFiles(keeperT, notesT).verdict(t, func() {
			edit(t, "mainline.txt", replaceOnce("two", "ADR 0428"))
		})
		wantReject(t, v, PointOwnLines, "mainline.txt")
	})
}

func TestResolveSplitToken(t *testing.T) {
	files := []splitFile{
		{Path: "docs/adr/0428-sib-keeper.md", Stem: "sib-keeper", New: "0428"},
		{Path: "docs/adr/0428-sib-mover.md", Stem: "sib-mover", New: "0430"},
	}
	cases := []struct {
		name     string
		path     string
		lines    []string
		line     int
		wantNew  string // "" resolves to no file
		wantWhy  string // a substring of why when unresolved
		tokenNth int    // which 0428 on the line, from 0
	}{
		{"slug in parens", "n.md", []string{"ADR 0428 (sib-mover)."}, 0, "0430", "", 0},
		{"slug in parens, keeper", "n.md", []string{"ADR 0428 (sib-keeper)."}, 0, "0428", "", 0},
		{"path form", "n.md", []string{"see docs/adr/0428-sib-mover.md"}, 0, "0430", "", 0},
		{"slug wrapped to the next line", "n.md", []string{"ADR 0428", "  (sib-keeper) x"}, 0, "0428", "", 0},
		{"slug prefix naming one file", "n.md", []string{"ADR 0428 (sib-m)"}, 0, "0430", "", 0},
		{"slug prefixing both", "n.md", []string{"ADR 0428 (sib)"}, 0, "", "several", 0},
		{"slug prefixing neither", "n.md", []string{"ADR 0428 (keeper)"}, 0, "", "no file", 0},
		{"bare with nothing above", "n.md", []string{"ADR 0428"}, 0, "", "no slug-qualified", 0},
		{"bare below one file's references", "n.md", []string{"ADR 0428 (sib-mover)", "again ADR 0428"}, 1, "0430", "", 0},
		{"bare below two files' references", "n.md", []string{"ADR 0428 (sib-mover)", "ADR 0428 (sib-keeper)", "ADR 0428"}, 2, "", "two files", 0},
		{"bare below an unresolvable reference", "n.md", []string{"ADR 0428 (sib)", "ADR 0428"}, 1, "", "several", 0},
		{"bare right of a slug-qualified one on its own line", "n.md", []string{"ADR 0428 (sib-mover) and ADR 0428 §1"}, 0, "0430", "", 1},
		{"bare reference below does not count", "n.md", []string{"ADR 0428", "ADR 0428 (sib-mover)"}, 0, "", "no slug-qualified", 0},
		{"first line of a file under the number", "docs/adr/0428-sib-mover.md", []string{"# ADR 0428: t", "ADR 0428 (sib-keeper)"}, 0, "0430", "", 0},
		{"second line of a file under the number follows the references", "docs/adr/0428-sib-mover.md", []string{"# ADR 0428: t", "ADR 0428"}, 1, "", "no slug-qualified", 0},
		{"first line of another file is no title", "n.md", []string{"ADR 0428"}, 0, "", "no slug-qualified", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			line := c.lines[c.line]
			s, e := -1, -1
			for n, at := 0, 0; ; n++ {
				i := strings.Index(line[at:], "0428")
				if i < 0 {
					t.Fatal("no token on the line")
				}
				if n == c.tokenNth {
					s = at + i
					e = s + 4
					break
				}
				at += i + 4
			}
			got, why := resolveSplitToken(files, "0428", c.path, c.lines, c.line, s, e)
			if c.wantNew == "" {
				if got != nil || !strings.Contains(why, c.wantWhy) {
					t.Fatalf("got %+v, %q; want no file, why containing %q", got, why, c.wantWhy)
				}
				return
			}
			if got == nil || got.New != c.wantNew {
				t.Fatalf("got %+v, %q; want new number %s", got, why, c.wantNew)
			}
		})
	}
}
