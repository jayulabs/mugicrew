package bdserver

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func fakeLsof(t *testing.T, script string) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "lsof")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig, origDolt := lsofPath, lsofIsDolt
	lsofPath = p
	lsofIsDolt = func(int) bool { return true }
	t.Cleanup(func() { lsofPath, lsofIsDolt = orig, origDolt })
}

func TestLsofHolderAndLoopbackPorts(t *testing.T) {
	fakeLsof(t, `case "$*" in
*LOCK*) printf 'p4242\n' ;;
*-iTCP*) printf 'p4242\nn127.0.0.1:3307\nn*:9999\nn[::1]:3308\n' ;;
*cwd*) printf 'p4242\nfcwd\nn/ws/.beads/dolt\n' ;;
esac
exit 1`)
	owners, err := lsofLockOwners("/x/LOCK")
	if err != nil || !slices.Equal(owners, []int{4242}) {
		t.Fatalf("owners %v %v", owners, err)
	}
	ls, err := lsofListeners(4242)
	want := []Listener{{"127.0.0.1", 3307}, {"*", 9999}, {"[::1]", 3308}}
	if err != nil || !slices.Equal(ls, want) {
		t.Fatalf("listeners %v %v", ls, err)
	}
	if cwd, err := lsofCwd(4242); err != nil || cwd != "/ws/.beads/dolt" {
		t.Fatalf("cwd %q %v", cwd, err)
	}
}

func TestLsofMissingIsUnsupported(t *testing.T) {
	orig := lsofPath
	lsofPath = filepath.Join(t.TempDir(), "no-lsof")
	t.Cleanup(func() { lsofPath = orig })
	if _, err := lsofLockOwners("/x/LOCK"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
	if ErrUnsupported.Error() != "cannot inspect processes" {
		t.Errorf("reason %q", ErrUnsupported)
	}
}

func TestLsofSeveralHoldersAreAllReturned(t *testing.T) {
	fakeLsof(t, `printf 'p10\np11\np10\n'`)
	owners, err := lsofLockOwners("/x/LOCK")
	if err != nil || !slices.Equal(owners, []int{10, 11}) {
		t.Fatalf("owners %v %v", owners, err)
	}
}

func TestParseProcArgs(t *testing.T) {
	raw := append([]byte{3, 0, 0, 0}, "/bin/dolt\x00\x00dolt\x00sql-server\x00--config\x00ENV=1\x00"...)
	if got := parseProcArgs(raw); !slices.Equal(got, []string{"dolt", "sql-server", "--config"}) {
		t.Errorf("got %q", got)
	}
}

func TestLsofLockOwnersIgnoresNonDoltOpeners(t *testing.T) {
	fakeLsof(t, `printf 'p10\np11\n'`)
	lsofIsDolt = func(pid int) bool { return pid == 11 }
	owners, err := lsofLockOwners("/x/LOCK")
	if err != nil || !slices.Equal(owners, []int{11}) {
		t.Fatalf("owners %v %v", owners, err)
	}
}
