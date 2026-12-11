// Package bddirect is the one read-only connection a mugicrew process holds to
// the Bead Graph's dolt sql-server, and the change probe over it (Spec mc-f1ym4
// D1, D2). Writes and every non-polling read stay on bd (ADR 0070
// (mugicrew-one-bd-write-rule)). The connection finds the server from bd's own
// files and re-reads the port on every dial (ADR 0498
// (mugicrew-direct-read-connection-redials-through-the-port-file…)).
package bddirect

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// PinnedBD and PinnedSchema are the pair the contract test has passed against:
// the Workspace's bd pin and the MAX(version) of schema_migrations that bd
// leaves on it. The install-pins test keeps PinnedBD equal to doctor's pin.
const (
	PinnedBD     = "1.3.4"
	PinnedSchema = 66
)

// ErrNoDirect means the Bead Graph has no direct path: not a server-mode graph.
var ErrNoDirect = errors.New("bd graph is not in dolt server mode: no direct read path")

// ResolvePort is the sql-server's port in bd's order: BEADS_DOLT_SERVER_PORT,
// then beadsDir/dolt-server.port, then beadsDir/dolt/config.yaml listener.port.
// It reads the sources afresh on every call.
func ResolvePort(beadsDir string) (int, error) {
	if p, ok := portOf(os.Getenv("BEADS_DOLT_SERVER_PORT")); ok {
		return p, nil
	}
	if b, err := os.ReadFile(filepath.Join(beadsDir, "dolt-server.port")); err == nil {
		if p, ok := portOf(string(b)); ok {
			return p, nil
		}
	}
	if p := configPort(filepath.Join(beadsDir, "dolt", "config.yaml")); p > 0 {
		return p, nil
	}
	return 0, fmt.Errorf("no bd sql-server port in the environment or %s", beadsDir)
}

func portOf(s string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimSpace(s))
	return n, err == nil && n > 0 && n < 65536
}

// configPort is listener.port from a dolt config.yaml, 0 when absent.
func configPort(path string) int {
	raw, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	in := false
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if !strings.HasPrefix(line, " ") && !strings.HasPrefix(line, "\t") {
			in = trimmed == "listener:"
			continue
		}
		if in {
			if v, ok := strings.CutPrefix(trimmed, "port:"); ok {
				n, _ := portOf(strings.Trim(strings.TrimSpace(v), `"'`))
				return n
			}
		}
	}
	return 0
}

// dsn is bd's own DSN apart from the timeouts (ADR 0498 §2). Datetimes parse as
// UTC; SQL that compares to now uses UTC_TIMESTAMP(), never NOW(). FormatDSN
// omits loc when it is the UTC default, so the DSN states it explicitly.
func dsn(port int, database string) string {
	return dsnConfig(port, database).FormatDSN() + "&loc=UTC"
}

func dsnConfig(port int, database string) *mysql.Config {
	cfg := mysql.NewConfig()
	cfg.User = "root"
	cfg.Passwd = os.Getenv("BEADS_DOLT_PASSWORD")
	cfg.Net = "tcp"
	cfg.Addr = "127.0.0.1:" + strconv.Itoa(port)
	cfg.DBName = database
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.TLSConfig = "false"
	cfg.Timeout = 500 * time.Millisecond
	cfg.ReadTimeout = 5 * time.Second
	return cfg
}

type connector struct {
	beadsDir, database string
	onDial             func(port int) // test seam: the port a dial resolved
}

func newConnector(beadsDir string, onDial func(int)) (*connector, error) {
	raw, err := os.ReadFile(filepath.Join(beadsDir, "metadata.json"))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoDirect, err)
	}
	var meta struct {
		Mode     string `json:"dolt_mode"`
		Database string `json:"dolt_database"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil {
		return nil, fmt.Errorf("%w: metadata.json: %v", ErrNoDirect, err)
	}
	if meta.Mode != "server" || meta.Database == "" {
		return nil, ErrNoDirect
	}
	return &connector{beadsDir: beadsDir, database: meta.Database, onDial: onDial}, nil
}

// Connect resolves the port afresh, so a connection database/sql replaces goes
// wherever the server is now.
func (c *connector) Connect(ctx context.Context) (driver.Conn, error) {
	port, err := ResolvePort(c.beadsDir)
	if err != nil {
		return nil, err
	}
	if c.onDial != nil {
		c.onDial(port)
	}
	cfg, err := mysql.ParseDSN(dsn(port, c.database))
	if err != nil {
		return nil, err
	}
	inner, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return inner.Connect(ctx)
}

func (c *connector) Driver() driver.Driver { return mysql.MySQLDriver{} }

// Open is the process's one connection to beadsDir's sql-server: one pool,
// SetMaxOpenConns(1), no max lifetime. metadata.json is read here, once; the
// port is read on every dial. It dials nothing, so a stopped server is not an
// error here. A graph that is not in server mode yields ErrNoDirect.
func Open(beadsDir string) (*sql.DB, error) {
	c, err := newConnector(beadsDir, nil)
	if err != nil {
		return nil, err
	}
	db := sql.OpenDB(c)
	db.SetMaxOpenConns(1)
	db.SetConnMaxLifetime(0)
	return db, nil
}

// BDVersion is the version in `bd version`'s output, its third field (the field
// doctor's bd row reads).
func BDVersion(out string) string {
	f := strings.Fields(out)
	if len(f) < 3 {
		return ""
	}
	return f[2]
}

// CheckVersion is nil only when bdVersionOut names exactly PinnedBD and schema
// is PinnedSchema: a pair the contract test has passed against, not a floor.
func CheckVersion(bdVersionOut string, schema int) error {
	v := BDVersion(bdVersionOut)
	if v == "" {
		return fmt.Errorf("cannot read the bd version from %q", strings.TrimSpace(bdVersionOut))
	}
	if v != PinnedBD {
		return fmt.Errorf("bd %s, the direct reads are pinned to bd %s", v, PinnedBD)
	}
	if schema != PinnedSchema {
		return fmt.Errorf("bd graph schema version %d, the direct reads are pinned to schema %d", schema, PinnedSchema)
	}
	return nil
}

// Querier is *sql.DB or *sql.Tx.
type Querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Schema is the graph's schema version, COALESCE(MAX(version),0) FROM
// schema_migrations.
func Schema(ctx context.Context, q Querier) (int, error) {
	var n int
	err := q.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&n)
	return n, err
}

// probeSQL hashes the four tables the polled reads join. Not HEAD and not
// dolt_hashof_db(): a graph-sync liveness commit moves both and changes no
// polled row (FR5).
const probeSQL = `SELECT CONCAT_WS(':', DOLT_HASHOF_TABLE('issues'), DOLT_HASHOF_TABLE('labels'),
DOLT_HASHOF_TABLE('dependencies'), DOLT_HASHOF_TABLE('comments'))`

// Probe is the change probe: the four tables' hashes as one value.
func Probe(ctx context.Context, q Querier) (string, error) {
	var h string
	if err := q.QueryRowContext(ctx, probeSQL).Scan(&h); err != nil {
		return "", err
	}
	return h, nil
}
