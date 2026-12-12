package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"jayulabs.org/mugicrew/tui"
)

// actionableRead is the verb's read, a var as ps's are, so its tests pin the Report.
var actionableRead = tui.Actionable

const actionableUsage = "usage: mugicrew actionable [--json]"

// runActionable is `mugicrew actionable [--json]`: the Actionable rows of the Ideate, Defog
// and Execute tabs, read afresh through the tabs' own band functions (Spec mc-gufqi.11). It
// writes nothing and prints nothing on a failed read.
func runActionable(argv []string, w io.Writer) error {
	asJSON := len(argv) == 1 && argv[0] == "--json"
	if len(argv) > 0 && !asJSON {
		return errors.New(actionableUsage)
	}
	inheritGraph()
	rep, err := actionableRead()
	if err != nil {
		return fmt.Errorf("actionable: %w", err)
	}
	if asJSON {
		enc := json.NewEncoder(w)
		enc.SetIndent("", "  ")
		return enc.Encode(rep)
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "actor: %s\n", rep.Actor)
	fmt.Fprintf(&sb, "\nIdeate (%d)\n", len(rep.Ideate))
	for _, r := range rep.Ideate {
		actionableLine(&sb, r.Row)
	}
	fmt.Fprintf(&sb, "\nDefog (%d)\n", len(rep.Defog))
	for _, r := range rep.Defog {
		actionableLine(&sb, r)
	}
	fmt.Fprintf(&sb, "\nExecute (%d)\n", len(rep.Execute))
	for _, r := range rep.Execute {
		actionableLine(&sb, r.Row, r.Relation)
	}
	switch {
	case rep.LandError != nil:
		fmt.Fprintf(&sb, "\nMerge Requests\n  land strategy unusable: %s\n", *rep.LandError)
	case rep.LandStrategy != nil && *rep.LandStrategy == "gitlab":
		fmt.Fprintf(&sb, "\nMerge Requests (%d)\n", len(rep.MergeRequests))
		for _, r := range rep.MergeRequests {
			fmt.Fprintf(&sb, "  %s  %s", r.ID, r.Title)
			if r.MR != nil {
				fmt.Fprintf(&sb, "  %s", *r.MR)
			}
			if r.Status != nil {
				fmt.Fprintf(&sb, "  %s", *r.Status)
				if r.Due != nil {
					fmt.Fprintf(&sb, " · %d due · %d failing", *r.Due, *r.Failing)
				}
			}
			fmt.Fprintf(&sb, "  [%s %s: %s]", r.Container.Kind, r.Container.ID, r.Container.Title)
			if r.URL != nil {
				fmt.Fprintf(&sb, "  %s", *r.URL)
			}
			sb.WriteString("\n")
		}
	}
	_, err = io.WriteString(w, sb.String())
	return err
}

// actionableLine is one text row: band, state, id, title, then the session and container
// where present.
func actionableLine(sb *strings.Builder, r tui.Row, rel ...*string) {
	fmt.Fprintf(sb, "  %-7s %-17s %s  %s", r.Band, r.State, r.ID, r.Title)
	if r.Session != nil {
		fmt.Fprintf(sb, "  [session %s]", *r.Session)
	}
	if c := r.Container; c != nil {
		fmt.Fprintf(sb, "  [%s %s: %s", c.Kind, c.ID, c.Title)
		if len(rel) > 0 && rel[0] != nil {
			fmt.Fprintf(sb, " — %s", *rel[0])
		}
		sb.WriteString("]")
	}
	sb.WriteString("\n")
}
