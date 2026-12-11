package bd

import (
	"encoding/json"
	"errors"
	"sync"
	"time"

	"jayulabs.org/mugicrew/registry"
)

// SyncRemote is whether this graph has a Dolt remote named sync. The refusal of work on
// another Device's container branch (Spec mc-wuaek.10 D9) applies only when it is true, so
// a single-Device graph never refuses. Wired by main; the default reads false.
var SyncRemote = func() bool { return false }

// CachedSyncRemote wraps a probe so a surface that asks every frame reads it once per ttl.
func CachedSyncRemote(probe func() bool, ttl time.Duration) func() bool {
	var (
		mu   sync.Mutex
		at   time.Time
		last bool
	)
	return func() bool {
		mu.Lock()
		defer mu.Unlock()
		if at.IsZero() || time.Since(at) > ttl {
			last, at = probe(), time.Now()
		}
		return last
	}
}

// PinSyncRemote makes SyncRemote answer on for a test outside the package; it returns the restore.
func PinSyncRemote(on bool) (restore func()) {
	old := SyncRemote
	SyncRemote = func() bool { return on }
	return func() { SyncRemote = old }
}

// BranchResolver reads the beads a branch owner needs. Get is a parent or related read; a
// failure is returned, never read as "no owner". Gates names the Checkpoint a Pivot blocks;
// nil falls back to the raise_checkpoint metadata.
type BranchResolver struct {
	Get   func(id string) (Bead, error)
	Gates func(pivot Bead) (string, error)
}

// BranchOwner is the Device whose stamp bars this Device from b's work: the device:<x> of
// the container b's kind says decides, when SyncRemote holds, x is stamped and differs from
// device. "" means no refusal. It reads only through r, never writes, never labels.
func BranchOwner(b Bead, device string, r BranchResolver) (string, error) {
	if !SyncRemote() {
		return "", nil
	}
	return BranchOwnerOn(b, device, r)
}

// BranchOwnerOn is BranchOwner for a caller that already knows the graph has a sync
// remote: it never probes SyncRemote, so a render path runs no SQL (ADR 0101).
func BranchOwnerOn(b Bead, device string, r BranchResolver) (string, error) {
	var id string
	rule := registry.BranchOf(b.Kind)
	switch rule {
	case registry.BranchNone:
		return "", nil
	case registry.BranchSelf:
		return foreignStamp(b, device), nil
	case registry.BranchParent:
		id = b.Parent
	case registry.BranchStranded:
		id = b.Parent
		if id == "" && len(b.Related) > 0 {
			id = b.Related[0]
		}
	case registry.BranchHost:
		if r.Gates != nil {
			var err error
			if id, err = r.Gates(b); err != nil {
				return "", err
			}
		}
		if id == "" {
			var h string
			if raw, ok := b.Metadata["raise_checkpoint"]; ok && json.Unmarshal(raw, &h) == nil {
				id = h
			}
		}
	}
	if id == "" {
		return "", nil
	}
	c, err := r.Get(id)
	if err != nil {
		return "", err
	}
	return foreignStamp(c, device), nil
}

// foreignStamp is c's Device stamp when it names a Device other than device, else "".
func foreignStamp(c Bead, device string) string {
	if s := DeviceStampOf(c); s != "" && s != device {
		return s
	}
	return ""
}

// BranchOnLine is the one reason line every surface shows for a refusal.
func BranchOnLine(device string) string { return "branch on Device " + device }

// ForeignBranch is the Device whose stamp bars this Device from the container branch b's
// work needs, "" when none does, resolved against the live graph. It is the one guard the
// verbs that file under a container, or move its branch by name, call before they write
// (Spec mc-wuaek.10 D11): they refuse with BranchOnLine(owner). It writes nothing.
func ForeignBranch(b Bead) (string, error) {
	return BranchOwner(b, DeviceName(), BranchResolver{
		Get: Show,
		Gates: func(p Bead) (string, error) {
			id, _, err := PivotCheckpoint(p.ID)
			return id, err
		},
	})
}

// RefuseForeignBranch is ForeignBranch as an error: BranchOnLine's reason, nil when b may be acted on.
func RefuseForeignBranch(b Bead) error {
	owner, err := ForeignBranch(b)
	if err != nil {
		return err
	}
	if owner != "" {
		return errors.New(BranchOnLine(owner))
	}
	return nil
}
