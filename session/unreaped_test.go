package session

import (
	"errors"
	"testing"
)

// A dead agent pane with no status and no signal is unreaped; a read one, a live one,
// and a pane that is gone are not.
func TestUnreaped(t *testing.T) {
	row := func(dead, status, sig string) string {
		return "b\ts\tw\t" + dead + "\t" + status + "\t" + sig + "\t\t\t\t\t%1\n"
	}
	for _, tc := range []struct {
		name string
		out  string
		want bool
	}{
		{"dead, no status", row("1", "", ""), true},
		{"dead, status", row("1", "4", ""), false},
		{"dead, signal", row("1", "", "9"), false},
		{"alive", row("0", "", ""), false},
		{"pane gone", row("", "", ""), false},
		{"no output", "", false},
	} {
		if got := unreaped(tc.out); got != tc.want {
			t.Errorf("%s: unreaped = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// settled reads through a fake list/nudge pair: it returns what the read returns and how
// many nudges it sent.
func TestListSettled(t *testing.T) {
	row := func(dead, status string) string {
		return "b\ts\tw\t" + dead + "\t" + status + "\t\t\t\t\t\t%1\n"
	}
	run := func(listings []string, nudgeErr error) (string, int, int) {
		lists, nudges := 0, 0
		list := func() (string, error) {
			i := min(lists, len(listings)-1)
			lists++
			return listings[i], nil
		}
		nudge := func() error { nudges++; return nudgeErr }
		out, err := listSettled(list, nudge, 0)
		if err != nil {
			t.Fatal(err)
		}
		return out, lists, nudges
	}
	t.Run("settled first", func(t *testing.T) {
		out, lists, nudges := run([]string{row("1", "3")}, nil)
		if out != row("1", "3") || lists != 1 || nudges != 0 {
			t.Errorf("out, lists, nudges = %q, %d, %d", out, lists, nudges)
		}
	})
	t.Run("unreaped once", func(t *testing.T) {
		out, lists, nudges := run([]string{row("1", ""), row("1", "3")}, nil)
		if out != row("1", "3") || lists != 2 || nudges != 1 {
			t.Errorf("out, lists, nudges = %q, %d, %d", out, lists, nudges)
		}
	})
	t.Run("never reaped", func(t *testing.T) {
		out, lists, nudges := run([]string{row("1", "")}, nil)
		if nudges != nudgeBound || lists != nudgeBound+1 {
			t.Errorf("lists, nudges = %d, %d, want %d nudges", lists, nudges, nudgeBound)
		}
		if i := parseList(out)["b"]; i.State != Exited || i.RC != 0 {
			t.Errorf("last listing = %+v, want Exited RC 0", i)
		}
	})
	t.Run("nudge fails", func(t *testing.T) {
		out, lists, nudges := run([]string{row("1", ""), row("1", "3")}, errors.New("boom"))
		if out != row("1", "") || lists != 1 || nudges != 1 {
			t.Errorf("out, lists, nudges = %q, %d, %d", out, lists, nudges)
		}
	})
}
