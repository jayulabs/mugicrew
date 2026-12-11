package bd

import (
	"maps"
	"slices"
	"testing"
)

func TestSpecFRs(t *testing.T) {
	for name, c := range map[string]struct {
		body string
		want []int
	}{
		"plain":    {"## Functional Requirements\n1. a\n2. b\n", []int{1, 2}},
		"nested":   {"## Functional Requirements\n1. a\n   1. sub\n   - x\n2. b\n  3. indented\n", []int{1, 2}},
		"missing":  {"## Goals\n1. a\n", nil},
		"boundary": {"## Goals\n1. no\n## Functional Requirements\n4. a\n### Sub\n5. b\n## Other\n6. no\n", []int{4, 5}},
		"after":    {"## Functional Requirements\n1. a\n##  Functional Requirements\n7. again\n", []int{1, 7}},
		"not item": {"## Functional Requirements\n1.5 x\n10. ten\n", []int{10}},
	} {
		if got := SpecFRs(c.body); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", name, got, c.want)
		}
	}
}

func TestDroppedFRs(t *testing.T) {
	cs := []Comment{
		{Text: DropAmendment("b1", 3, "why")},
		{Text: "AMENDMENT (pv): FR 4 — decision — rejected: x"},
		{Text: "AMENDMENT (b2): FR 3 — dropped: later"},
		{Text: "note: AMENDMENT (b9): FR 5 — dropped: x"},
		{Text: DropAmendment("b2", 6, "w")},
	}
	want := map[int]string{3: "b1", 6: "b2"}
	if got := DroppedFRs(cs); !maps.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestNamesDroppedFR(t *testing.T) {
	for _, c := range []struct {
		desc string
		drop []int
		want bool
	}{
		{"x\nFR: 3\ny", []int{3}, true},
		{"FR 3.", []int{3}, true},
		{"FR: 3 — missing", []int{3}, true},
		{"FR 3: missing", []int{3}, true},
		{"intro\nFR: 3", []int{1, 3}, true},
		{"FR: 30 — other", []int{3}, false},
		{"FR: 13", []int{3}, false},
		{"mentions FR: 3 mid-line", []int{3}, false},
		{"no fr line", []int{3}, false},
	} {
		if got := NamesDroppedFR(c.desc, c.drop); got != c.want {
			t.Errorf("NamesDroppedFR(%q, %v) = %v, want %v", c.desc, c.drop, got, c.want)
		}
	}
}

func TestSpecFRItems(t *testing.T) {
	body := "## Goals\n1. no\n## Functional Requirements\n1. As a human, I want a.\n   continued line\n2.   b  \n3.\n  4. indented\n## Other\n5. no\n"
	want := []FRItem{{1, "As a human, I want a."}, {2, "b"}, {3, ""}}
	if got := SpecFRItems(body); !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
