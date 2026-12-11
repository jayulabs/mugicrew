package location

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/bd"
)

// graph builds <ws>/.beads with metadata.json and the database's .dolt dir.
func graph(t *testing.T, ws string) string {
	t.Helper()
	b := filepath.Join(ws, ".beads")
	if err := os.MkdirAll(filepath.Join(b, "dolt", "db", ".dolt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(b, "metadata.json"), []byte(`{"dolt_database":"db"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return b
}

func as(t *testing.T, name string) {
	t.Helper()
	t.Cleanup(bd.PinActor(name))
}

func cp(t *testing.T, from, to string) {
	t.Helper()
	if out, err := exec.Command("cp", "-r", from, to).CombinedOutput(); err != nil {
		t.Fatalf("cp: %v %s", err, out)
	}
}

func kind(t *testing.T, b string) Verdict {
	t.Helper()
	v, err := Check(b)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestCheck(t *testing.T) {
	root := t.TempDir()
	b := graph(t, filepath.Join(root, "ws"))
	as(t, "me@devA")

	v := kind(t, b)
	if v.Kind != Unowned || v.CurrentDevice != "devA" || v.CurrentPath == "" {
		t.Fatalf("no record = %+v, want Unowned carrying current", v)
	}
	if err := Own(b); err != nil {
		t.Fatal(err)
	}
	if v := kind(t, b); !v.Owned() || v.RecordedDevice != "devA" || v.RecordedPath != v.CurrentPath {
		t.Fatalf("after own = %+v", v)
	}

	t.Run("cp -r of the database dir is Moved", func(t *testing.T) {
		b2 := graph(t, filepath.Join(root, "other"))
		os.RemoveAll(filepath.Join(b2, "dolt", "db"))
		cp(t, filepath.Join(b, "dolt", "db"), filepath.Join(b2, "dolt", "db"))
		v := kind(t, b2)
		if v.Kind != Moved || v.RecordedPath == v.CurrentPath || !strings.Contains(v.Reason(), "moved from "+v.RecordedPath) {
			t.Fatalf("copied db = %+v", v)
		}
	})
	t.Run("cp -r of a whole Workspace is Moved", func(t *testing.T) {
		cp(t, filepath.Join(root, "ws"), filepath.Join(root, "ws2"))
		if v := kind(t, filepath.Join(root, "ws2", ".beads")); v.Kind != Moved {
			t.Fatalf("copied workspace = %+v", v)
		}
	})
	t.Run("another Device is Foreign", func(t *testing.T) {
		as(t, "me@devB")
		v := kind(t, b)
		if v.Kind != Foreign || v.RecordedDevice != "devA" || v.CurrentDevice != "devB" || v.Reason() != "owned by Device devA" {
			t.Fatalf("other device = %+v", v)
		}
	})
	t.Run("an actor with no device is Foreign", func(t *testing.T) {
		as(t, "me")
		if v := kind(t, b); v.Kind != Foreign {
			t.Fatalf("bare actor = %+v", v)
		}
	})
	t.Run("a symlink to the Workspace is Owned", func(t *testing.T) {
		if err := os.Symlink(filepath.Join(root, "ws"), filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		if v := kind(t, filepath.Join(root, "link", ".beads")); !v.Owned() {
			t.Fatalf("symlinked = %+v", v)
		}
	})
	t.Run("corrupt JSON is Unowned", func(t *testing.T) {
		os.WriteFile(recordPath(filepath.Join(b, "dolt", "db")), []byte("{not json"), 0o644)
		if v := kind(t, b); v.Kind != Unowned {
			t.Fatalf("corrupt = %+v", v)
		}
	})
}

func TestOwnRefusesAnActorWithNoDevice(t *testing.T) {
	b := graph(t, t.TempDir())
	as(t, "me")
	err := Own(b)
	if err == nil || !strings.Contains(err.Error(), "actor: <user>@<device>") {
		t.Fatalf("Own = %v, want the actor-fix wording", err)
	}
	if _, err := os.Stat(recordPath(filepath.Join(b, "dolt", "db"))); err == nil {
		t.Fatal("a refused Own wrote a record")
	}
}

func TestCheckErrorsWithoutAGraph(t *testing.T) {
	as(t, "me@devA")
	if _, err := Check(t.TempDir()); err == nil {
		t.Fatal("no metadata.json: want an error")
	}
}

func TestCarry(t *testing.T) {
	root := t.TempDir()
	b := graph(t, filepath.Join(root, "ws"))
	as(t, "me@devA")
	from := filepath.Join(b, "dolt", "db")
	to := filepath.Join(root, "fresh")
	os.MkdirAll(filepath.Join(to, ".dolt"), 0o755)

	if err := Carry(from, to); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(recordPath(to)); err == nil {
		t.Fatal("a missing record must stay missing")
	}
	if err := Own(b); err != nil {
		t.Fatal(err)
	}
	if err := Carry(from, to); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(recordPath(from))
	got, err := os.ReadFile(recordPath(to))
	if err != nil || string(got) != string(want) {
		t.Fatalf("carried %q, %v; want %q", got, err, want)
	}
}
