// Package location owns a Bead Graph's location record: the small file in its Dolt
// database's own .dolt/ dir that names the real path of the database dir and the
// Device that owns the graph's backup and sync remotes. It travels with the
// remotes it guards, so a copy that can push holds the original's record; a push
// path asks Check and only an Owned graph pushes. The human alone writes the
// record, through Own.
package location

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"jayulabs.org/mugicrew/bd"
)

// File is the record's name, beside repo_state.json in the database's .dolt/.
const File = "mugicrew-location.json"

// Kind is the answer Check gives.
type Kind string

const (
	Owned   Kind = "owned"   // the record names this path and this Device
	Unowned Kind = "unowned" // no record, or one that cannot be read or parsed
	Moved   Kind = "moved"   // the recorded path is not the current one
	Foreign Kind = "foreign" // the recorded Device is not this one (or this one has none)
)

// Verdict is Check's answer. Recorded* are empty when there is no usable record;
// Current* are always set when Check returns no error.
type Verdict struct {
	Kind           Kind
	RecordedPath   string
	RecordedDevice string
	CurrentPath    string
	CurrentDevice  string
}

// Owned reports whether the graph may push to its remotes.
func (v Verdict) Owned() bool { return v.Kind == Owned }

// OwnHint is the fix every refusal names: the one human act that owns the remotes.
const OwnHint = "run `mugicrew remotes own` to push from here"

// Reason is the refusal's one-line cause, for messages and events.
func (v Verdict) Reason() string {
	switch v.Kind {
	case Owned:
		return "owned here"
	case Moved:
		return "moved from " + v.RecordedPath
	case Foreign:
		return "owned by Device " + v.RecordedDevice
	}
	return "no location record"
}

type record struct {
	Path    string `json:"path"`
	Device  string `json:"device"`
	OwnedAt string `json:"owned_at"`
}

// noDeviceErr is the refusal for a Bead actor with no @<device>.
func noDeviceErr(name string) error {
	return fmt.Errorf("location: this Device's Bead actor %q carries no @<device> (or bd could not be read); add `actor: <user>@<device>` to ~/.config/bd/config.yaml", name)
}

// dbDir is the real path of the graph's Dolt database dir.
func dbDir(beadsDir string) (string, error) {
	name, err := bd.DoltDatabase(beadsDir)
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(filepath.Join(beadsDir, "dolt", name))
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

func recordPath(db string) string { return filepath.Join(db, ".dolt", File) }

// Check compares the graph's record with where it is now and which Device runs
// it. A read or parse error on the record is Unowned (fail closed); an error is
// returned only when the current location cannot be worked out.
func Check(beadsDir string) (Verdict, error) {
	db, err := dbDir(beadsDir)
	if err != nil {
		return Verdict{}, err
	}
	name, degraded := bd.Actor()
	v := Verdict{CurrentPath: db, CurrentDevice: bd.DeviceNameOf(name, degraded)}
	raw, err := os.ReadFile(recordPath(db))
	var rec record
	if err != nil || json.Unmarshal(raw, &rec) != nil || rec.Path == "" || rec.Device == "" {
		v.Kind = Unowned
		return v, nil
	}
	v.RecordedPath, v.RecordedDevice = rec.Path, rec.Device
	switch {
	case rec.Path != db:
		v.Kind = Moved
	case rec.Device != v.CurrentDevice || v.CurrentDevice == bd.NoDevice:
		v.Kind = Foreign
	default:
		v.Kind = Owned
	}
	return v, nil
}

// Own writes the record for the current path and Device. An actor with no
// @<device> cannot own.
func Own(beadsDir string) error {
	db, err := dbDir(beadsDir)
	if err != nil {
		return err
	}
	name, degraded := bd.Actor()
	dev := bd.DeviceNameOf(name, degraded)
	if dev == bd.NoDevice {
		return noDeviceErr(name)
	}
	raw, err := json.Marshal(record{Path: db, Device: dev, OwnedAt: time.Now().UTC().Format(time.RFC3339)})
	if err != nil {
		return err
	}
	return writeAtomic(recordPath(db), raw)
}

// Carry copies an existing record from one store dir to another, for the history
// swap that replaces a database dir at the same path. A missing record stays missing.
func Carry(fromDB, toDB string) error {
	raw, err := os.ReadFile(recordPath(fromDB))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return writeAtomic(recordPath(toDB), raw)
}

func writeAtomic(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), File+".tmp-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp.Name(), 0o644)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}
