package bddirect

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-sql-driver/mysql"
)

func scratch(t *testing.T, meta string) string {
	t.Helper()
	dir := t.TempDir()
	if meta != "" {
		write(t, dir, "metadata.json", meta)
	}
	return dir
}

func write(t *testing.T, dir, rel, body string) {
	t.Helper()
	p := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPortResolvesInBdsOrderOnEveryCall(t *testing.T) {
	dir := scratch(t, "")
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	if _, err := ResolvePort(dir); err == nil {
		t.Fatal("no source: want an error")
	}
	write(t, dir, "dolt/config.yaml", "log_level: info\nlistener:\n  host: 127.0.0.1\n  port: 3333\n")
	if p, _ := ResolvePort(dir); p != 3333 {
		t.Errorf("config.yaml = %d", p)
	}
	write(t, dir, "dolt-server.port", "4444\n")
	if p, _ := ResolvePort(dir); p != 4444 {
		t.Errorf("port file beats config.yaml: %d", p)
	}
	t.Setenv("BEADS_DOLT_SERVER_PORT", "5555")
	if p, _ := ResolvePort(dir); p != 5555 {
		t.Errorf("env beats the port file: %d", p)
	}
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	write(t, dir, "dolt-server.port", "6666")
	if p, _ := ResolvePort(dir); p != 6666 {
		t.Errorf("port file is re-read: %d", p)
	}
}

func TestConnectorRedialsThroughTheCurrentPort(t *testing.T) {
	dir := scratch(t, `{"dolt_mode":"server","dolt_database":"bdct"}`)
	t.Setenv("BEADS_DOLT_SERVER_PORT", "")
	var seen []int
	c, err := newConnector(dir, func(p int) { seen = append(seen, p) })
	if err != nil {
		t.Fatal(err)
	}
	for _, port := range []int{1, 2} { // nothing listens there: the dial fails, the port is what we read
		write(t, dir, "dolt-server.port", fmt.Sprint(port))
		if _, err := c.Connect(t.Context()); err == nil {
			t.Fatal("dial to a dead port succeeded")
		}
	}
	if len(seen) != 2 || seen[0] != 1 || seen[1] != 2 {
		t.Errorf("dialed ports = %v, want [1 2]", seen)
	}
	os.Remove(filepath.Join(dir, "dolt-server.port"))
	if _, err := c.Connect(t.Context()); err == nil || len(seen) != 2 {
		t.Errorf("no port source must fail the dial without dialing: %v %v", err, seen)
	}
}

func TestDSNCarriesTheContractedOptions(t *testing.T) {
	t.Setenv("BEADS_DOLT_PASSWORD", "pw")
	dsn := dsn(3307, "bdct")
	for _, want := range []string{"parseTime=true", "loc=UTC", "timeout=500ms", "readTimeout=5s"} {
		if !strings.Contains(dsn, want) {
			t.Errorf("dsn %q lacks %s", dsn, want)
		}
	}
	got, err := mysql.ParseDSN(dsn)
	if err != nil {
		t.Fatal(err)
	}
	if got.User != "root" || got.Passwd != "pw" || got.Net != "tcp" || got.Addr != "127.0.0.1:3307" || got.DBName != "bdct" || got.TLSConfig != "false" {
		t.Errorf("cfg = %+v", got)
	}
	if got.Loc != time.UTC || !got.ParseTime {
		t.Errorf("loc %v parseTime %v", got.Loc, got.ParseTime)
	}
}

func TestNonServerModeHasNoDirectPath(t *testing.T) {
	for _, meta := range []string{
		`{"dolt_mode":"embedded","dolt_database":"x"}`,
		`{"dolt_database":"x"}`,
		`{"dolt_mode":"server"}`,
		`not json`,
		"",
	} {
		dir := scratch(t, meta)
		write(t, dir, "dolt-server.port", "3307")
		db, err := Open(dir)
		if err == nil {
			db.Close()
			t.Errorf("Open(%q) gave a connection, want ErrNoDirect", meta)
		} else if !errors.Is(err, ErrNoDirect) {
			t.Errorf("Open(%q) = %v, want ErrNoDirect", meta, err)
		}
	}
}

func TestOpenInServerModeIsLazyAndSingle(t *testing.T) {
	dir := scratch(t, `{"dolt_mode":"server","dolt_database":"bdct"}`)
	db, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if s := db.Stats(); s.MaxOpenConnections != 1 {
		t.Errorf("MaxOpenConnections = %d", s.MaxOpenConnections)
	}
}

func TestVersionGuard(t *testing.T) {
	ok := fmt.Sprintf("bd version %s (dev)\n", PinnedBD)
	if err := CheckVersion(ok, PinnedSchema); err != nil {
		t.Errorf("pinned pair: %v", err)
	}
	if err := CheckVersion("bd version 1.3.5 (dev)\n", PinnedSchema); err == nil || !strings.Contains(err.Error(), "1.3.5") {
		t.Errorf("other bd: %v", err)
	}
	if err := CheckVersion("bd version 1.3.40 (dev)\n", PinnedSchema); err == nil {
		t.Error("exact match, not a prefix")
	}
	if err := CheckVersion(ok, PinnedSchema+1); err == nil || !strings.Contains(err.Error(), "schema") {
		t.Errorf("other schema: %v", err)
	}
	if err := CheckVersion("garbage", PinnedSchema); err == nil {
		t.Error("unparseable version")
	}
}
