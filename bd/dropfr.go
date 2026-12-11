package bd

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	frItem    = regexp.MustCompile(`^(\d+)\.(\s|$)`)
	frLine    = regexp.MustCompile(`(?m)^[ \t]*FR:? (\d+)(?:[.: \t\r—]|$)`)
	frDropped = regexp.MustCompile(`^AMENDMENT \(([^)\s]+)\): FR (\d+) — dropped:`)
)

// FRItem is one numbered Functional Requirement of a Spec: its number and the first line
// of its text, after the "<n>." marker.
type FRItem struct {
	N    int
	Text string
}

// SpecFRItems is a Spec body's numbered Functional Requirements: each line of the
// "## Functional Requirements" section that starts "<n>." at the section's top level (a
// nested or indented list item is not one). The section ends at the next "## " heading; a
// body with no such section has none.
func SpecFRItems(body string) []FRItem {
	var out []FRItem
	in := false
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.HasPrefix(l, "## ") || l == "##" {
			in = strings.TrimSpace(strings.TrimPrefix(l, "##")) == "Functional Requirements"
			continue
		}
		if !in {
			continue
		}
		if m := frItem.FindStringSubmatch(l); m != nil {
			n, _ := strconv.Atoi(m[1])
			out = append(out, FRItem{n, strings.TrimSpace(l[len(m[1])+1:])})
		}
	}
	return out
}

// SpecFRs is the numbers of SpecFRItems.
func SpecFRs(body string) []int {
	var out []int
	for _, it := range SpecFRItems(body) {
		out = append(out, it.N)
	}
	return out
}

// DroppedFRs maps each FR a Spec's comments drop to the Build that dropped it: the
// AMENDMENT (<build>): FR <n> — dropped: form. A pivot's Amendment is another form and
// is ignored. The first drop of an FR wins.
func DroppedFRs(comments []Comment) map[int]string {
	out := map[int]string{}
	for _, c := range comments {
		m := frDropped.FindStringSubmatch(c.Text)
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[2])
		if _, seen := out[n]; !seen {
			out[n] = m[1]
		}
	}
	return out
}

// DropAmendmentPrefix opens the drop Amendment of FR n by build; the comment-once key.
func DropAmendmentPrefix(build string, n int) string {
	return fmt.Sprintf("AMENDMENT (%s): FR %d —", build, n)
}

// DropAmendment is the Amendment comment a withdrawn build writes on its Spec for FR n.
func DropAmendment(build string, n int, why string) string {
	return DropAmendmentPrefix(build, n) + " dropped: " + strings.TrimSpace(why)
}

// NamesDroppedFR reports whether a Critique's description names one of the dropped FRs:
// a line "FR: <n>" (the colon optional, "FR <n>") followed by ".", ":", a space, an em
// dash or the line's end. FR: 30 names 30, not 3.
func NamesDroppedFR(desc string, dropped []int) bool {
	for _, m := range frLine.FindAllStringSubmatch(desc, -1) {
		n, _ := strconv.Atoi(m[1])
		for _, d := range dropped {
			if n == d {
				return true
			}
		}
	}
	return false
}
