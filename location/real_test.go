package location

import (
	"jayulabs.org/mugicrew/internal/reap"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

func sh(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", name, args, err, out)
	}
	return string(out)
}

// A record planted in <db>/.dolt/ is a file in the database's own repo dir. It
// survives what mugicrew and bd do to the store: a server restart, DOLT_REMOTE
// add/remove, bd migrate, DOLT_GC and a push (real tier, MUGICREW_BD_TEST=1).
func TestRealRecordSurvivesTheStoreLifecycle(t *testing.T) {
	bdtest.RealBd(t)
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("no dolt on PATH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	sh(t, home, nil, "git", "config", "--global", "user.name", "t")
	sh(t, home, nil, "git", "config", "--global", "user.email", "t@t")
	sh(t, home, nil, "dolt", "config", "--global", "--add", "user.name", "t")
	sh(t, home, nil, "dolt", "config", "--global", "--add", "user.email", "t@t")

	ws := t.TempDir()
	reap.Reap(t, ws)
	beads := filepath.Join(ws, ".beads")
	sh(t, ws, nil, "git", "init", "-q", ".")
	sh(t, ws, nil, "git", "config", "beads.role", "maintainer")
	env := []string{"BEADS_DIR=" + beads, "BEADS_ACTOR=me@devA"}
	// bd lays the store out as <BEADS_DIR>/dolt/<dolt_database> and runs its server there.
	sh(t, ws, env, "bd", "init", "--server", "--prefix", "rt", "--non-interactive", "-q", "--skip-agents", "--skip-hooks")
	t.Cleanup(func() { exec.Command("bd", "dolt", "stop").Run() })

	as(t, "me@devA")
	if err := Own(beads); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(recordPath(mustDB(t, beads)))
	if err != nil {
		t.Fatal(err)
	}
	same := func(step string) {
		t.Helper()
		got, err := os.ReadFile(recordPath(mustDB(t, beads)))
		if err != nil || string(got) != string(want) {
			t.Fatalf("after %s: record %q, %v; want %q", step, got, err, want)
		}
		if v := kind(t, beads); !v.Owned() {
			t.Fatalf("after %s: %+v", step, v)
		}
	}
	dsql := func(q string) {
		t.Helper()
		db, _ := bd.DoltDatabase(beads)
		port, err := os.ReadFile(filepath.Join(beads, "dolt-server.port"))
		if err != nil {
			t.Fatal(err)
		}
		sh(t, ws, nil, "dolt", "--host", "127.0.0.1", "--port", strings.TrimSpace(string(port)), "--no-tls", "-u", "root", "-p", "",
			"--use-db", db, "sql", "-q", q)
	}

	sh(t, ws, env, "bd", "dolt", "stop")
	sh(t, ws, env, "bd", "dolt", "start")
	same("a server restart")

	remote := "file://" + t.TempDir()
	dsql("CALL DOLT_REMOTE('add', 'backup', '" + remote + "')")
	dsql("CALL DOLT_REMOTE('remove', 'backup')")
	same("DOLT_REMOTE add and remove")

	sh(t, ws, append(env, "BD_ALLOW_REMOTE_MIGRATE=1"), "bd", "migrate", "--yes")
	same("bd migrate")

	dsql("CALL DOLT_COMMIT('-A', '--skip-empty', '-m', 'x')")
	dsql("CALL DOLT_GC()")
	same("DOLT_GC")

	dsql("CALL DOLT_REMOTE('add', 'backup', '" + remote + "')")
	dsql("CALL DOLT_PUSH('backup', 'main')")
	same("a push")
}

func mustDB(t *testing.T, beads string) string {
	t.Helper()
	db, err := dbDir(beads)
	if err != nil {
		t.Fatal(err)
	}
	return db
}
