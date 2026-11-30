package backup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/internal/isolate"
)

func writeCreds(t *testing.T, body string) string {
	t.Helper()
	home, _ := os.UserHomeDir()
	p := filepath.Join(home, ".config", "mugicrew", "backup.env")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestReadCredsGrammar(t *testing.T) {
	for _, c := range []struct {
		name, body string
		want       Creds
		badLine    int
	}{
		{"plain", "DOLT_REMOTE_USER=bob\nDOLT_REMOTE_PASSWORD=pw\n", Creds{"bob", "pw"}, 0},
		{"export", "export DOLT_REMOTE_USER=bob\nexport DOLT_REMOTE_PASSWORD=pw", Creds{"bob", "pw"}, 0},
		{"double quotes", `DOLT_REMOTE_PASSWORD="p w$x"`, Creds{"", "p w$x"}, 0},
		{"single quotes", "DOLT_REMOTE_USER='bob'", Creds{"bob", ""}, 0},
		{"mismatched quotes kept", `DOLT_REMOTE_USER="bob'`, Creds{`"bob'`, ""}, 0},
		{"comments and blanks", "# c\n\n  # indented\nDOLT_REMOTE_USER=bob\n\n", Creds{"bob", ""}, 0},
		{"unknown keys ignored", "OTHER=1\nDOLT_REMOTE_USER=bob\n", Creds{"bob", ""}, 0},
		{"malformed line", "DOLT_REMOTE_USER=bob\nsecret-text\n", Creds{}, 2},
		{"bad key", "A=1\n\n1BAD=x\n", Creds{}, 3},
		{"command not run", "$(touch x)\n", Creds{}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			isolate.Dirs(t)
			p := writeCreds(t, c.body)
			got, err := ReadCreds()
			if c.badLine > 0 {
				if err == nil || !strings.Contains(err.Error(), p) ||
					!strings.Contains(err.Error(), "line "+string(rune('0'+c.badLine))) {
					t.Fatalf("err = %v", err)
				}
				for _, leak := range []string{"secret-text", "touch", "BAD", "bob"} {
					if strings.Contains(err.Error(), leak) {
						t.Errorf("error leaks %q: %v", leak, err)
					}
				}
				return
			}
			if err != nil || got != c.want {
				t.Errorf("got %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}

func TestReadCredsPrecedence(t *testing.T) {
	t.Run("file wins as a whole", func(t *testing.T) {
		isolate.Dirs(t)
		t.Setenv(userEnv, "envuser")
		t.Setenv(passwordEnv, "envpw")
		writeCreds(t, "DOLT_REMOTE_USER=fileuser\n")
		got, err := ReadCreds()
		if err != nil || got != (Creds{User: "fileuser"}) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("missing file falls back to env", func(t *testing.T) {
		isolate.Dirs(t)
		t.Setenv(userEnv, "envuser")
		t.Setenv(passwordEnv, "envpw")
		got, err := ReadCreds()
		if err != nil || got != (Creds{"envuser", "envpw"}) {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("unreadable file fails without fallback", func(t *testing.T) {
		isolate.Dirs(t)
		t.Setenv(userEnv, "envuser")
		p := writeCreds(t, "x")
		os.Remove(p)
		if err := os.Mkdir(p, 0o755); err != nil { // a directory cannot be read as a file
			t.Fatal(err)
		}
		_, err := ReadCreds()
		if err == nil || !strings.Contains(err.Error(), p) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("mode is not a condition", func(t *testing.T) {
		isolate.Dirs(t)
		p := writeCreds(t, "DOLT_REMOTE_USER=bob\n")
		if err := os.Chmod(p, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, err := ReadCreds(); err != nil || got.User != "bob" {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("XDG_CONFIG_HOME ignored", func(t *testing.T) {
		xdg, _ := isolate.Dirs(t) // XDG_CONFIG_HOME is set, and differs from $HOME/.config
		if err := os.MkdirAll(filepath.Join(xdg, "mugicrew"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(xdg, "mugicrew", "backup.env"), []byte("DOLT_REMOTE_USER=xdg\n"), 0o600)
		t.Setenv(userEnv, "envuser")
		if got, _ := ReadCreds(); got.User != "envuser" {
			t.Errorf("read the XDG file: %+v", got)
		}
	})
}
