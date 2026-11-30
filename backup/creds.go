package backup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Creds is the credential one push uses.
type Creds struct{ User, Password string }

// credsRel is the credential file under the user's home. XDG_CONFIG_HOME is
// deliberately not consulted: the path is the one install.md names.
var credsRel = filepath.Join(".config", "mugicrew", "backup.env")

// ReadCreds reads the credential for one push, never cached. If
// ~/.config/mugicrew/backup.env exists both values come from it (a key absent
// from it is empty; the environment is ignored); if it is missing both come
// from DOLT_REMOTE_* in the process environment. An unreadable or unparseable
// file is an error naming the path (and line), never any content, with no
// fallback to the environment. The file's mode is not checked.
func ReadCreds() (Creds, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return Creds{}, fmt.Errorf("backup: credential file: %w", err)
	}
	path := filepath.Join(home, credsRel)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Creds{User: os.Getenv(userEnv), Password: os.Getenv(passwordEnv)}, nil
	}
	if err != nil {
		return Creds{}, fmt.Errorf("backup: cannot read %s", path)
	}
	vals, bad := parseEnvFile(string(raw))
	if bad > 0 {
		return Creds{}, fmt.Errorf("backup: %s line %d is not KEY=VALUE", path, bad)
	}
	return Creds{User: vals[userEnv], Password: vals[passwordEnv]}, nil
}

// parseEnvFile parses the strict shell subset: KEY=VALUE lines, blank lines,
// # comments, an optional export prefix, an optional matching quote pair round
// the value. Nothing is executed or expanded. bad is the 1-based number of the
// first malformed line, 0 when none.
func parseEnvFile(s string) (vals map[string]string, bad int) {
	vals = map[string]string{}
	for i, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "export"); ok && rest != "" && (rest[0] == ' ' || rest[0] == '\t') {
			line = strings.TrimSpace(rest)
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok || !validKey(k) {
			return nil, i + 1
		}
		if n := len(v); n >= 2 && (v[0] == '"' || v[0] == '\'') && v[n-1] == v[0] {
			v = v[1 : n-1]
		}
		vals[k] = v
	}
	return vals, 0
}

func validKey(k string) bool {
	if k == "" {
		return false
	}
	for i, r := range k {
		if r == '_' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || i > 0 && r >= '0' && r <= '9' {
			continue
		}
		return false
	}
	return true
}

// WideCredsFile reports whether ~/.config/mugicrew/backup.env exists with a
// mode wider than 0600, and its path. It stats the file only and never reads
// it; a missing or unstattable file is not wide.
func WideCredsFile() (path string, wide bool) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", false
	}
	path = filepath.Join(home, credsRel)
	fi, err := os.Stat(path)
	if err != nil {
		return path, false
	}
	return path, fi.Mode().Perm()&^0o600 != 0
}
