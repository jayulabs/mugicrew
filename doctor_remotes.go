package main

import (
	"encoding/json"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/location"
)

const remotesOwnerRow = "remotes owner"

// The remotes-owner row's reads, vars so tests stub them like doctorBackupRemote.
var (
	doctorSyncRemoteURL = func(beadsDir string) (string, bool, error) {
		return backup.RemoteByName(beadsDir, backup.SyncRemoteName)
	}
	doctorLocationCheck = location.Check
)

// checkRemotesOwner is the remotes owner row: whether this Bead Graph's location
// record names this path and Device, so its backup and sync pushes are not refused.
// It skips on a graph with neither remote or one that cannot be resolved, and warns
// on Unowned, Moved or Foreign with a manual fix: mugicrew doctor --fix never owns a
// graph, since ownership is only ever a human's y/N.
func checkRemotesOwner(root string) []result {
	if root == "" {
		return []result{quiet(stSkip, remotesOwnerRow, "no git repo")}
	}
	if bdServerMismatch {
		return bdMismatchSkip(remotesOwnerRow)
	}
	var where struct {
		Path string `json:"path"`
	}
	out, err := doctorBD(root, "where", "--json")
	if isBDTimeout(err) {
		return []result{bdTimeoutRow(remotesOwnerRow)}
	}
	if err != nil || json.Unmarshal([]byte(out), &where) != nil || where.Path == "" {
		return []result{quiet(stSkip, remotesOwnerRow, "bead graph not resolvable")}
	}
	_, hasBackup, err := doctorBackupRemote(where.Path)
	if isBDTimeout(err) {
		return []result{bdTimeoutRow(remotesOwnerRow)}
	}
	if err != nil {
		return []result{quiet(stSkip, remotesOwnerRow, "remotes unreadable: "+firstLine(err.Error()))}
	}
	_, hasSync, err := doctorSyncRemoteURL(where.Path)
	if isBDTimeout(err) {
		return []result{bdTimeoutRow(remotesOwnerRow)}
	}
	if err != nil {
		return []result{quiet(stSkip, remotesOwnerRow, "remotes unreadable: "+firstLine(err.Error()))}
	}
	if !hasBackup && !hasSync {
		return []result{quiet(stSkip, remotesOwnerRow, "no backup or sync remote")}
	}
	v, err := doctorLocationCheck(where.Path)
	if err != nil {
		return []result{problem(stWarn, remotesOwnerRow, "pushes to the backup and sync remotes are refused: location unreadable: "+firstLine(err.Error()),
			"the location record names this path and Device",
			manual("", "run `mugicrew remotes own` in this Workspace if this graph should push to its remotes; leave a scratch copy as it is"))}
	}
	if v.Owned() {
		return []result{quiet(stOK, remotesOwnerRow, "owned: "+v.CurrentPath)}
	}
	detail := "pushes to the backup and sync remotes are refused: " + v.Reason()
	recorded := "none"
	if v.RecordedPath != "" {
		recorded = v.RecordedPath + ", Device " + v.RecordedDevice
	}
	detail += " (recorded: " + recorded + "; current " + v.CurrentPath + ", Device " + v.CurrentDevice + ")"
	return []result{problem(stWarn, remotesOwnerRow, detail,
		"the location record names this path and Device",
		manual("", "run `mugicrew remotes own` in this Workspace if this graph should push to its remotes; leave a scratch copy as it is"))}
}
