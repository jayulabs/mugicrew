package main

import (
	"fmt"
	"io"

	"jayulabs.org/mugicrew/bd"
)

const pauseUsage = "usage: mugicrew pause <bead>"
const unpauseUsage = "usage: mugicrew unpause <bead>"

// pauseSeams are the verbs' reads and writes, vars so tests can fail them.
var (
	pauseShow  = bd.Show
	pauseWrite = bd.Pause
	pauseLift  = bd.Unpause
)

// runPause is `mugicrew pause <bead>` and runUnpause `mugicrew unpause <bead>`: the TUI's p
// key split into two explicit verbs, through the shared pause decision. They touch only
// paused:manual, and are idempotent: a bead already so is reported and nothing is written.
func runPause(argv []string, stdout, stderr io.Writer) int {
	return runPauseDir("pause", bd.PausePause, pauseUsage, argv, stdout, stderr)
}

func runUnpause(argv []string, stdout, stderr io.Writer) int {
	return runPauseDir("unpause", bd.PauseUnpause, unpauseUsage, argv, stdout, stderr)
}

func runPauseDir(verb string, dir bd.PauseDir, usageLine string, argv []string, stdout, stderr io.Writer) int {
	if refuseCrewmate(verb, verb+" beads", verb+"d", stderr) { // before the arguments are read
		return 1
	}
	if len(argv) != 1 || argv[0] == "" || argv[0][0] == '-' {
		fmt.Fprintln(stderr, usageLine)
		return 1
	}
	id := argv[0]
	inheritGraph()
	b, err := pauseShow(id)
	if err != nil {
		fmt.Fprintf(stderr, "%s: %s: %v — not %sd\n", id, verb, err, verb)
		return 1
	}
	anc := ""
	if dir == bd.PauseUnpause && bd.PausedBy(b, bd.PausedManual) {
		if anc, err = bd.PausedAncestor(b, pauseShow); err != nil {
			fmt.Fprintf(stderr, "%s: %s: %v — not %sd\n", id, verb, err, verb)
			return 1
		}
	}
	d := bd.DecidePause(b, anc, dir)
	switch {
	case d.Refused != "":
		fmt.Fprintln(stderr, d.Refused)
		return 1
	case d.Noop && d.Unpause:
		fmt.Fprintf(stdout, "%s is not paused:manual — already unpaused, nothing written\n", id)
		return 0
	case d.Noop:
		fmt.Fprintf(stdout, "%s is already paused:manual — nothing written\n", id)
		return 0
	}
	write, done := pauseWrite, "paused "
	if d.Unpause {
		write, done = pauseLift, "unpaused "
	}
	if err := write(id, bd.PausedManual); err != nil {
		fmt.Fprintf(stderr, "%s: %s: %v — not %sd\n", id, verb, err, verb)
		return 1
	}
	fmt.Fprintln(stdout, done+id+d.Suffix)
	return 0
}
