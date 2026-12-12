package backup

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func doltIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("dolt", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("dolt %v: %v: %s", args, err, out)
	}
	return string(out)
}

// fetched pushes src to a file:// store, clones that (extra are dolt clone flags), adds a "dest"
// remote on the same store and fetches it. It returns the clone, so dest/main is the
// remote-tracking ref classifyDest reads.
func fetched(t *testing.T, src string, extra ...string) string {
	t.Helper()
	remote := t.TempDir()
	doltIn(t, src, "remote", "add", "r", "file://"+remote)
	doltIn(t, src, "push", "r", "main")
	clone := filepath.Join(t.TempDir(), "c")
	doltIn(t, filepath.Dir(clone), append([]string{"clone"}, append(extra, "file://"+remote, "c")...)...)
	doltIn(t, clone, "remote", "add", "dest", "file://"+remote)
	doltIn(t, clone, "fetch", "dest")
	return clone
}

func newDolt(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("dolt"); err != nil {
		t.Skip("no dolt on PATH")
	}
	home := t.TempDir()
	t.Setenv("HOME", home)
	doltIn(t, home, "config", "--global", "--add", "user.name", "t")
	doltIn(t, home, "config", "--global", "--add", "user.email", "t@t")
	dir := t.TempDir()
	doltIn(t, dir, "init")
	return dir
}

func TestEmptyRootHashIsAFreshInitsRoot(t *testing.T) {
	dir := newDolt(t)
	out := doltIn(t, dir, "sql", "-r", "csv", "-q", "select dolt_hashof_db('main')")
	if !strings.Contains(out, EmptyRootHash) {
		t.Errorf("fresh dolt init root is %q, not %s", out, EmptyRootHash)
	}
}

func TestDestMain(t *testing.T) {
	t.Run("absent", func(t *testing.T) {
		dir := newDolt(t)
		if st, _, err := classifyDest(dir, "dest/main"); st != destAbsent || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
	t.Run("fresh init is the empty starting commit, with its hash", func(t *testing.T) {
		src := newDolt(t)
		head := strings.TrimSpace(strings.Split(doltIn(t, src, "sql", "-r", "csv", "-q", "select hashof('main')"), "\n")[1])
		clone := fetched(t, src)
		st, hash, err := classifyDest(clone, "dest/main")
		if st != destEmpty || err != nil || hash != head {
			t.Errorf("= %v, %q, %v; want empty, %q", st, hash, err, head)
		}
	})
	t.Run("a commit holding a table", func(t *testing.T) {
		src := newDolt(t)
		doltIn(t, src, "sql", "-q", "create table t (id int primary key)")
		doltIn(t, src, "add", ".")
		doltIn(t, src, "commit", "-m", "t")
		if st, _, err := classifyDest(fetched(t, src), "dest/main"); st != destOther || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
	t.Run("a root holding only a dolt_ignore row", func(t *testing.T) {
		src := newDolt(t)
		doltIn(t, src, "sql", "-q", "insert into dolt_ignore values ('x%', true)")
		doltIn(t, src, "add", "dolt_ignore")
		doltIn(t, src, "commit", "-m", "ignore")
		if st, _, err := classifyDest(fetched(t, src), "dest/main"); st != destOther || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
	t.Run("multi-commit main in a depth 1 clone", func(t *testing.T) {
		src := newDolt(t)
		for _, n := range []string{"a", "b", "c"} {
			doltIn(t, src, "sql", "-q", "create table "+n+" (id int primary key)")
			doltIn(t, src, "add", ".")
			doltIn(t, src, "commit", "-m", n)
		}
		if st, _, err := classifyDest(fetched(t, src, "--depth", "1"), "dest/main"); st != destOther || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
	// A real history whose head root is empty (table created then dropped) reads as the empty
	// root; only the no-parent check tells it from the empty starting commit.
	emptyRootHistory := func(t *testing.T) string {
		src := newDolt(t)
		doltIn(t, src, "sql", "-q", "create table a (id int primary key)")
		doltIn(t, src, "add", ".")
		doltIn(t, src, "commit", "-m", "create a")
		doltIn(t, src, "sql", "-q", "drop table a")
		doltIn(t, src, "add", ".")
		doltIn(t, src, "commit", "-m", "drop a")
		return src
	}
	t.Run("multi-commit main with an empty head root in a depth 1 clone", func(t *testing.T) {
		if st, _, err := classifyDest(fetched(t, emptyRootHistory(t), "--depth", "1"), "dest/main"); st != destOther || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
	t.Run("multi-commit main with an empty head root in a whole clone", func(t *testing.T) {
		if st, _, err := classifyDest(fetched(t, emptyRootHistory(t)), "dest/main"); st != destOther || err != nil {
			t.Errorf("= %v, %v", st, err)
		}
	})
}
