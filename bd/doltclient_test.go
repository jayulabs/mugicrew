package bd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoltSQLKeepsExecErrorWhenDoltPrintsNothing(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "dolt-server.port"), []byte("3307\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "metadata.json"), []byte(`{"dolt_database":"db"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	_, err := DoltSQL(dir, "select 1")
	if err == nil || strings.TrimSpace(err.Error()) == "" {
		t.Fatalf("want a non-empty error, got %v", err)
	}
	if !strings.Contains(err.Error(), "dolt") {
		t.Fatalf("error should name the exec failure, got %q", err)
	}
}
