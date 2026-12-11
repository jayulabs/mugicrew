package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/location"
)

// remotesWorld is a temp Bead Graph whose dolt_remotes reads are scripted.
func remotesWorld(t *testing.T, remotes map[string]string) string {
	t.Helper()
	ws := t.TempDir()
	b := filepath.Join(ws, ".beads")
	if err := os.MkdirAll(filepath.Join(b, "dolt", "db", ".dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(b, "metadata.json"), []byte(`{"dolt_database":"db"}`), 0o644)
	old := backup.SQL
	backup.SQL = func(_, q string) (string, error) {
		for name, url := range remotes {
			if strings.Contains(q, "'"+name+"'") {
				return "url\n" + url + "\n", nil
			}
		}
		return "url\n", nil
	}
	t.Cleanup(func() { backup.SQL = old })
	t.Setenv("BEADS_DIR", b)
	t.Cleanup(bd.PinActor("me@devA"))
	return b
}

func ownVerb(in string) (int, string, string) {
	var w, e bytes.Buffer
	code := runRemotes([]string{"own"}, strings.NewReader(in), &w, &e)
	return code, w.String(), e.String()
}

func recordFile(b string) string { return filepath.Join(b, "dolt", "db", ".dolt", location.File) }

func TestRemotesOwnNothingToOwn(t *testing.T) {
	b := remotesWorld(t, nil)
	code, out, _ := ownVerb("y\n")
	if code != 0 || !strings.Contains(out, "nothing to own: this Bead Graph has no backup or sync remote") {
		t.Fatalf("got %d %q", code, out)
	}
	if _, err := os.Stat(recordFile(b)); err == nil {
		t.Fatal("wrote a record with nothing to own")
	}
}

func TestRemotesOwnYesWritesAndThenIsAlreadyOwned(t *testing.T) {
	b := remotesWorld(t, map[string]string{"backup": "https://u:secret@host/db", "sync": "file:///x"})
	code, out, _ := ownVerb("y\n")
	if code != 0 || strings.Contains(out, "secret") || !strings.Contains(out, "https://***@host/db") ||
		!strings.Contains(out, "recorded: no record") || !strings.Contains(out, "Device devA") {
		t.Fatalf("got %d %q", code, out)
	}
	if _, err := os.Stat(recordFile(b)); err != nil {
		t.Fatalf("y did not write: %v", err)
	}
	code, out, _ = ownVerb("")
	if code != 0 || !strings.Contains(out, "already owned here (") || !strings.Contains(out, "Device devA)") {
		t.Fatalf("second run %d %q", code, out)
	}
}

func TestRemotesOwnDeclinedOrEOFChangesNothing(t *testing.T) {
	for _, in := range []string{"n\n", "\n", "", "maybe\n"} {
		b := remotesWorld(t, map[string]string{"sync": "file:///x"})
		code, out, _ := ownVerb(in)
		if code != 1 || !strings.Contains(out, "not owned; nothing changed") {
			t.Fatalf("input %q: %d %q", in, code, out)
		}
		if _, err := os.Stat(recordFile(b)); err == nil {
			t.Fatalf("input %q wrote a record", in)
		}
	}
}

func TestRemotesOwnShowsRecordedBesideCurrent(t *testing.T) {
	b := remotesWorld(t, map[string]string{"backup": "file:///x"})
	os.WriteFile(recordFile(b), []byte(`{"path":"/old/place","device":"devZ","owned_at":"x"}`), 0o644)
	code, out, _ := ownVerb("n\n")
	if code != 1 || !strings.Contains(out, "recorded: /old/place, Device devZ") || !strings.Contains(out, "current:  ") {
		t.Fatalf("got %d %q", code, out)
	}
}

func TestRemotesOwnUsage(t *testing.T) {
	var w, e bytes.Buffer
	if runRemotes([]string{"disown"}, strings.NewReader(""), &w, &e) != 1 || !strings.Contains(e.String(), "usage: mugicrew remotes own") {
		t.Fatal("want usage, exit 1")
	}
}
