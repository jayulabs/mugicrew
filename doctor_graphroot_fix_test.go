package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
)

func TestRunGraphRootFillRunsWithoutDoctorDeadlines(t *testing.T) {
	root := doctorWS(t)
	beads := filepath.Join(root, ".beads")
	serverMeta(t, beads, serverJSON)
	armDeadlines() // as doctor's own process would
	old := graphRootSeed
	t.Cleanup(func() { graphRootSeed = old; bd.DoltDeadline = 0; bd.SetDeadline(0) })
	var gotDir string
	var gotDolt time.Duration
	graphRootSeed = func(dir string) (string, error) {
		gotDir, gotDolt = dir, bd.DoltDeadline
		return testRoot, nil
	}
	var b bytes.Buffer
	if err := runGraphRootFill([]string{"fill"}, &b); err != nil {
		t.Fatal(err)
	}
	if gotDir != beads || gotDolt != 0 {
		t.Errorf("fill dir = %q, dolt deadline = %v", gotDir, gotDolt)
	}
	if !strings.Contains(b.String(), "01234567") {
		t.Errorf("out = %q", b.String())
	}
	for _, bad := range [][]string{nil, {"x"}, {"fill", "y"}} {
		if err := runGraphRootFill(bad, &b); err == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}
