package main

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bddirect"
)

// installPins matches a Core line "- `tool` (pinned P; doctor FAILs below F and WARNs on W or later)".
func installPins(doc, tool string) (pin, floor, warn string, ok bool) {
	re := regexp.MustCompile("(?m)^- `" + regexp.QuoteMeta(tool) + "` \\(pinned ([0-9.]+); doctor FAILs below ([0-9.]+) and WARNs on ([0-9.]+) or later\\)")
	m := re.FindStringSubmatch(doc)
	if m == nil {
		return "", "", "", false
	}
	return m[1], m[2], m[3], true
}

// checkInstallPins returns one message per disagreement between doc's Core
// lines and the prerequisite table for bd and dolt.
func checkInstallPins(doc string) []string {
	var bad []string
	for _, tool := range []string{"bd", "dolt"} {
		var row *prereq
		for i := range prereqs {
			if prereqs[i].name == tool {
				row = &prereqs[i]
			}
		}
		if row == nil {
			bad = append(bad, tool+": no row in doctor's prerequisite table")
			continue
		}
		pin, floor, warn, ok := installPins(doc, tool)
		if !ok {
			bad = append(bad, tool+": install.md Core line does not state pin, floor and WARN threshold")
			continue
		}
		if tool == "bd" && !strings.Contains(doc, "`npm install -g @beads/bd@"+row.pin+"`") {
			bad = append(bad, "bd: install.md install command does not use @beads/bd@"+row.pin)
		}
		for _, c := range []struct{ what, doc, table string }{
			{"pin", pin, row.pin}, {"floor", floor, row.floor}, {"WARN threshold", warn, row.warnFrom},
		} {
			if c.doc != c.table {
				bad = append(bad, fmt.Sprintf("%s: install.md %s %s, doctor's table %s", tool, c.what, c.doc, c.table))
			}
		}
	}
	return bad
}

func TestInstallDocPinsMatchDoctorTable(t *testing.T) {
	b, err := os.ReadFile("docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range checkInstallPins(string(b)) {
		t.Error(m)
	}
}

func TestInstallDocBdInstallCommandDriftFails(t *testing.T) {
	b, err := os.ReadFile("docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	mut := strings.Replace(string(b), "@beads/bd@1.3.4", "@beads/bd@1.3.3", 1)
	if got := checkInstallPins(mut); len(got) != 1 || got[0] != "bd: install.md install command does not use @beads/bd@1.3.4" {
		t.Errorf("got %q", got)
	}
}

func TestInstallDocPinMismatchNamesToolAndValues(t *testing.T) {
	b, err := os.ReadFile("docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	doc := string(b)
	for _, c := range []struct{ old, new, want string }{
		{"pinned 1.3.4;", "pinned 1.3.5;", "bd: install.md pin 1.3.5, doctor's table 1.3.4"},
		{"FAILs below 1.3.0", "FAILs below 1.2.0", "bd: install.md floor 1.2.0, doctor's table 1.3.0"},
		{"WARNs on 1.4.0", "WARNs on 1.5.0", "bd: install.md WARN threshold 1.5.0, doctor's table 1.4.0"},
		{"pinned 2.5.0;", "pinned 2.5.1;", "dolt: install.md pin 2.5.1, doctor's table 2.5.0"},
		{"FAILs below 2.3.0", "FAILs below 2.2.0", "dolt: install.md floor 2.2.0, doctor's table 2.3.0"},
		{"WARNs on 2.6.0", "WARNs on 2.7.0", "dolt: install.md WARN threshold 2.7.0, doctor's table 2.6.0"},
	} {
		mut := regexp.MustCompile(regexp.QuoteMeta(c.old)).ReplaceAllString(doc, c.new)
		if mut == doc {
			t.Fatalf("doc lacks %q", c.old)
		}
		got := checkInstallPins(mut)
		if len(got) != 1 || got[0] != c.want {
			t.Errorf("mutating %q: got %q, want [%q]", c.old, got, c.want)
		}
	}
}

// A row's install hint renders its own pin, so a pin bump is one table edit.
func TestPrereqInstallHintBuiltFromPin(t *testing.T) {
	old := doctorOS
	defer func() { doctorOS = old }()
	p := prereq{pin: "9.9.9", linux: "npm install -g x@{pin}", macos: "tarball {pin}"}
	doctorOS = "linux"
	if got := p.install(); got != "npm install -g x@9.9.9" {
		t.Errorf("linux hint = %q", got)
	}
	doctorOS = "darwin"
	if got := p.install(); got != "tarball 9.9.9" {
		t.Errorf("macos hint = %q", got)
	}
}

// The direct read path is pinned to the bd version the Workspace pins: doctor's
// table, the install doc and bddirect.PinnedBD move together.
func TestDirectPathPinnedBdVersionMatchesDoctorPin(t *testing.T) {
	for _, p := range prereqs {
		if p.name == "bd" && p.pin != bddirect.PinnedBD {
			t.Errorf("bddirect.PinnedBD %s, doctor's bd pin %s", bddirect.PinnedBD, p.pin)
		}
	}
	b, err := os.ReadFile("docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	if pin, _, _, ok := installPins(string(b), "bd"); !ok || pin != bddirect.PinnedBD {
		t.Errorf("install.md bd pin %q, bddirect.PinnedBD %s", pin, bddirect.PinnedBD)
	}
}
