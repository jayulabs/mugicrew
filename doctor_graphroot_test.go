package main

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bdserver"
)

const testRoot = "0123456789abcdefghijklmnopqrstuv"
const otherRoot = "vutsrqponmlkjihgfedcba9876543210"

func graphRootRowOf(t *testing.T) result {
	t.Helper()
	for _, r := range doctorRows() {
		if r.name == graphRootRow {
			return r
		}
	}
	t.Fatal("no Bead Graph root row")
	return result{}
}

func graphRootWS(t *testing.T) {
	t.Helper()
	root := doctorWS(t)
	serverMeta(t, filepath.Join(root, ".beads"), serverJSON)
	doctorHolderProbe = func(string) bdserver.Verdict {
		return bdserver.Verdict{Grade: bdserver.Healthy, Holder: 7, FilePort: "4000"}
	}
	old, oldRoot := doctorGraphRootCheck, doctorGraphRoot
	t.Cleanup(func() { doctorGraphRootCheck, doctorGraphRoot = old, oldRoot })
}

func TestDoctorGraphRootRow(t *testing.T) {
	cases := []struct {
		name   string
		root   string
		st     bd.RowState
		err    error
		status status
		detail string
		safe   bool
	}{
		{"confirmed", testRoot, bd.RowConfirmed, nil, stOK, "01234567", false},
		{"shallow trusted", testRoot, bd.RowShallow, nil, stOK, "shallow store, trusted", false},
		{"absent, root present", "", bd.RowAbsent, nil, stWarn, "no Graph id row; the first land", true},
		{"absent on a bounded copy", "", bd.RowAbsentBounded, nil, stWarn, "no Graph id row on a bounded copy", false},
		{"mismatch", testRoot, bd.RowMismatch, nil, stFail, "not this graph's root commit " + shortHash(otherRoot), false},
		{"check failed", "", bd.RowAbsent, errors.New("boom\nmore"), stFail, "check failed: boom", false},
		{"check timed out", "", bd.RowAbsent, bd.ErrTimeout, stFail, "bd did not answer in", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			graphRootWS(t)
			doctorGraphRootCheck = func(string) (string, bd.RowState, error) { return c.root, c.st, c.err }
			doctorGraphRoot = func(string) (string, error) { return otherRoot, nil }
			r := graphRootRowOf(t)
			if r.status != c.status || !strings.Contains(r.detail, c.detail) {
				t.Errorf("row = %v %q", r.status, r.detail)
			}
			if got := r.fix.safe != nil; got != c.safe {
				t.Errorf("safe fix = %v, want %v", r.fix.safe, c.safe)
			}
			if c.safe && strings.Join(r.fix.safe, " ") != "/bin/mugicrew bdroot fill" {
				t.Errorf("safe = %v", r.fix.safe)
			}
		})
	}
}

func TestDoctorGraphRootRowSkips(t *testing.T) {
	check := func(t *testing.T) {
		doctorGraphRootCheck = func(string) (string, bd.RowState, error) {
			t.Error("bd was asked")
			return "", bd.RowAbsent, nil
		}
	}
	t.Run("server stopped", func(t *testing.T) {
		graphRootWS(t)
		check(t)
		doctorHolderProbe = func(string) bdserver.Verdict { return bdserver.Verdict{Grade: bdserver.Stopped} }
		if r := graphRootRowOf(t); r.status != stSkip {
			t.Errorf("status = %v", r.status)
		}
	})
	t.Run("bd missing", func(t *testing.T) {
		graphRootWS(t)
		check(t)
		lookPath = func(string) (string, error) { return "", errors.New("missing") }
		if r := graphRootRowOf(t); r.status != stSkip {
			t.Errorf("status = %v", r.status)
		}
	})
	t.Run("sql-server mismatch", func(t *testing.T) {
		graphRootWS(t)
		check(t)
		doctorHolderProbe = func(string) bdserver.Verdict { return bdserver.Verdict{Grade: bdserver.Fail} }
		if r := graphRootRowOf(t); r.status != stSkip || r.detail != bdMismatchDetail {
			t.Errorf("row = %v %q", r.status, r.detail)
		}
	})
}
