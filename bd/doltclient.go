package bd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// ErrDoltTimeout is what DoltSQL returns when the sql-server did not answer
// within DoltDeadline; the dolt client was killed.
var ErrDoltTimeout = errors.New("the bd sql-server did not answer in time")

// DoltDeadline bounds each dolt client call; zero, the default, is none. Only a
// short-lived verb such as mugicrew doctor sets it.
var DoltDeadline time.Duration

// DoltDatabase is the database name metadata.json in beadsDir gives the store.
func DoltDatabase(beadsDir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(beadsDir, "metadata.json"))
	if err != nil {
		return "", err
	}
	var meta struct {
		DoltDatabase string `json:"dolt_database"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || meta.DoltDatabase == "" {
		return "", fmt.Errorf("no dolt_database in %s/metadata.json", beadsDir)
	}
	return meta.DoltDatabase, nil
}

// DoltSQL runs q through the dolt CLI as a SQL client against the bd-managed
// sql-server named by beadsDir's port file and metadata.json database, and
// returns the raw CSV stdout. It is bd's second way out of the process, beside
// run: the backup, and the cold Graph-root scan's fallback, use it because bd's
// own client caps a call at about 10 s (ADR 0477).
func DoltSQL(beadsDir, q string) (string, error) {
	port, err := os.ReadFile(filepath.Join(beadsDir, "dolt-server.port"))
	if err != nil {
		return "", fmt.Errorf("backup: no bd sql-server port in %s (is the server running?): %w", beadsDir, err)
	}
	db, err := DoltDatabase(beadsDir)
	if err != nil {
		return "", fmt.Errorf("backup: %w", err)
	}
	ctx := context.Background()
	if DoltDeadline > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, DoltDeadline)
		defer cancel()
	}
	cmd := exec.CommandContext(ctx, "dolt", "--host", "127.0.0.1", "--port", strings.TrimSpace(string(port)),
		"--no-tls", "-u", "root", "-p", "", "--use-db", db, "sql", "-r", "csv", "-q", q)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", ErrDoltTimeout
		}
		if msg := strings.TrimSpace(stderr.String() + stdout.String()); msg != "" {
			return "", fmt.Errorf("%s", msg) // Dolt's own message, verbatim
		}
		return "", err // dolt printed nothing: not on PATH, not executable, or killed
	}
	return stdout.String(), nil // stdout only: a stderr warning must not corrupt the CSV
}
