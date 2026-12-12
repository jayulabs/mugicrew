package main

import (
	"flag"
	"fmt"
	"io"
	"strings"

	"jayulabs.org/mugicrew/bd"
)

const signalRejectUsage = "usage: mugicrew signal reject <signal> [--reason R]"

// signalRejectSeams are the verb's read and write, vars so tests can fail them.
var (
	signalRejectShow  = bd.Show
	signalRejectClose = bd.Close
)

// runSignalReject is `mugicrew signal reject <signal> [--reason R]`: the TUI's z key,
// through the shared rejectable check and close reason. It reads the Signal fresh and
// closes only an open, unclaimed one. No launch lock: a claimed Signal is refused.
func runSignalReject(argv []string, stdout, stderr io.Writer) int {
	if refuseCrewmate("signal reject", "reject Signals", "rejected", stderr) { // before the arguments are read
		return 1
	}
	fs := flag.NewFlagSet("signal reject", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	reason := fs.String("reason", "", "")
	id, err := parseIDAndFlags(fs, argv)
	if err != nil || strings.HasPrefix(id, "-") {
		fmt.Fprintln(stderr, signalRejectUsage)
		return 1
	}
	inheritGraph()
	b, err := signalRejectShow(id)
	if err != nil {
		fmt.Fprintf(stderr, "%s: reject: %v — not rejected\n", id, err)
		return 1
	}
	if !bd.Rejectable(b) {
		fmt.Fprintf(stderr, "%s not rejected: not an open, unclaimed Signal\n", id)
		return 1
	}
	if err := signalRejectClose(id, bd.RejectReason(*reason)); err != nil {
		fmt.Fprintf(stderr, "%s: reject: %v — not rejected\n", id, err)
		return 1
	}
	fmt.Fprintln(stdout, "rejected "+id)
	return 0
}
