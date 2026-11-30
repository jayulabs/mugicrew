package main

import (
	"errors"
	"fmt"
	"io"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/luffy"
)

// runTriageMember is `mugicrew triage member <signal>` (ADR 0431): prints the member
// section a launch of the Signal's triage would append, read fresh so a Signal adopted
// mid-session gets the ADR 0255 placement rules. Read-only.
func runTriageMember(argv []string, w io.Writer) error {
	if len(argv) != 1 {
		return errors.New("usage: mugicrew triage member <signal>")
	}
	sig, err := bd.Show(argv[0])
	if err != nil {
		return err
	}
	section := luffy.MemberSection(sig)
	if section == "" {
		return fmt.Errorf("triage member: %s has no open Initiative parent", sig.ID)
	}
	_, err = io.WriteString(w, section)
	return err
}
