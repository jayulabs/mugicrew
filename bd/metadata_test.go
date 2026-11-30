package bd_test

import (
	"errors"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
)

func metaBead() (bd.Bead, bd.Bead) {
	holder := bdtest.Claimed(bd.Bead{ID: "t-holder", Kind: contract.KindSignal, Status: "open"})
	target := bd.Bead{ID: "t-b", Kind: contract.KindSpec, Status: "open", Description: "body",
		Metadata: bd.Meta{"a": []byte(`"x"`), "b": []byte(`2`)}}
	return holder, target
}

func TestSetMetadataUnderKeepsOtherKeys(t *testing.T) {
	h, b := metaBead()
	f := bdtest.New(t, h, b)
	if err := bd.SetMetadataUnder("t-b", "c", []string{"p"}, bd.UnderClaim("t-holder")); err != nil {
		t.Fatal(err)
	}
	m := f.Bead("t-b").Metadata
	if len(m) != 3 || string(m["a"]) != `"x"` || string(m["b"]) != `2` || string(m["c"]) != `["p"]` {
		t.Errorf("metadata = %v", m)
	}
}

func TestClearMetadataUnderDropsOnlyThatKey(t *testing.T) {
	h, b := metaBead()
	f := bdtest.New(t, h, b)
	if err := bd.ClearMetadataUnder("t-b", "a", bd.UnderClaim("t-holder")); err != nil {
		t.Fatal(err)
	}
	m := f.Bead("t-b").Metadata
	if _, ok := m["a"]; ok || len(m) != 1 || string(m["b"]) != `2` {
		t.Errorf("metadata = %v", m)
	}
}

func TestClearMetadataUnderAbsentKeyWritesNothing(t *testing.T) {
	h, b := metaBead()
	f := bdtest.New(t, h, b)
	if err := bd.ClearMetadataUnder("t-b", "nope", bd.UnderClaim("t-holder")); err != nil {
		t.Fatal(err)
	}
	for _, c := range f.Calls() {
		if strings.HasPrefix(c, "SetField") {
			t.Errorf("wrote %q for an absent key", c)
		}
	}
}

func TestMetadataUnderRefusedWithoutItsClaim(t *testing.T) {
	ft := &fakeT{TB: t}
	_, b := metaBead()
	f := bdtest.New(ft, bd.Bead{ID: "t-holder", Kind: contract.KindSignal, Status: "open"}, b) // holder not claimed
	if err := bd.SetMetadataUnder("t-b", "c", 1, bd.UnderClaim("t-holder")); err == nil || !ft.failed {
		t.Errorf("SetMetadataUnder = %v, failed %v; want a refusal", err, ft.failed)
	}
	if _, ok := f.Bead("t-b").Metadata["c"]; ok {
		t.Error("refused write landed")
	}
}

func TestEditBodyUnderReadsFreshAndWritesThroughTheCore(t *testing.T) {
	h, b := metaBead()
	f := bdtest.New(t, h, b)
	err := bd.EditBodyUnder("t-b", func(body string) string { return body + "\nmore" }, bd.UnderClaim("t-holder"))
	if err != nil || f.Bead("t-b").Description != "body\nmore" {
		t.Errorf("EditBodyUnder = %v, body %q", err, f.Bead("t-b").Description)
	}
	for _, c := range f.Calls() {
		if strings.Contains(c, "update") {
			t.Errorf("reached the CLI: %q", c)
		}
	}
}

func TestEditBodyUnderPropagatesAReadFailure(t *testing.T) {
	h, b := metaBead()
	f := bdtest.New(t, h, b)
	boom := errors.New("boom")
	f.FailOn("Show", "t-b", boom)
	if err := bd.EditBodyUnder("t-b", func(s string) string { return s }, bd.UnderClaim("t-holder")); !errors.Is(err, boom) {
		t.Errorf("err = %v", err)
	}
}
