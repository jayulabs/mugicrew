package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"

	"jayulabs.org/mugicrew/backup"
	"jayulabs.org/mugicrew/location"
)

const remotesUsage = "usage: mugicrew remotes own"

// runRemotes is `mugicrew remotes own`: the one human act that writes the Bead
// Graph's location record, declaring that this path and Device own its backup
// and sync remotes. It shows what it would push to and the recorded beside the
// current location, asks y/N, and never pushes. Nothing to own and already owned
// exit 0; anything but y/yes, EOF included, changes nothing and exits 1.
func runRemotes(argv []string, in io.Reader, w, errw io.Writer) int {
	if len(argv) != 1 || argv[0] != "own" {
		fmt.Fprintln(errw, remotesUsage)
		return 1
	}
	beadsDir := os.Getenv("BEADS_DIR")
	type remote struct{ name, url string }
	var remotes []remote
	for _, name := range []string{backup.RemoteName, backup.SyncRemoteName} {
		url, ok, err := backup.RemoteByName(beadsDir, name)
		if err != nil {
			fmt.Fprintln(errw, "remotes:", err)
			return 1
		}
		if ok {
			remotes = append(remotes, remote{name, backup.RedactURL(url)})
		}
	}
	if len(remotes) == 0 {
		fmt.Fprintln(w, "nothing to own: this Bead Graph has no backup or sync remote")
		return 0
	}
	v, err := location.Check(beadsDir)
	if err != nil {
		fmt.Fprintln(errw, "remotes:", err)
		return 1
	}
	if v.Owned() {
		fmt.Fprintf(w, "already owned here (%s, Device %s)\n", v.CurrentPath, v.CurrentDevice)
		return 0
	}
	fmt.Fprintln(w, "This Bead Graph would push to:")
	for _, r := range remotes {
		fmt.Fprintf(w, "  %s  %s\n", r.name, r.url)
	}
	if v.RecordedPath == "" {
		fmt.Fprintln(w, "recorded: no record")
	} else {
		fmt.Fprintf(w, "recorded: %s, Device %s\n", v.RecordedPath, v.RecordedDevice)
	}
	fmt.Fprintf(w, "current:  %s, Device %s\n", v.CurrentPath, v.CurrentDevice)
	fmt.Fprint(w, "Own these remotes from here? [y/N] ")
	line, _ := bufio.NewReader(in).ReadString('\n')
	if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
		fmt.Fprintln(w, "\nnot owned; nothing changed")
		return 1
	}
	if err := location.Own(beadsDir); err != nil {
		fmt.Fprintln(errw, err)
		return 1
	}
	fmt.Fprintf(w, "owned: %s, Device %s\n", v.CurrentPath, v.CurrentDevice)
	return 0
}
