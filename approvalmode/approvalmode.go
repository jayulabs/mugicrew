// Package approvalmode resolves one Approval's mode (AFK or HITL) from its
// auto-approve:failed marker, the Approval rules and the layered auto_approve bool
// (Spec D2). It is pure: registry does not import it and it does not import loop,
// so the loop, the TUI, Luffy and the one-shot verbs can all call it.
package approvalmode

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"

	"github.com/bmatcuk/doublestar/v4"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/registry"
)

// Reason is why a Decision has its mode.
type Reason int

const (
	Rule            Reason = iota // a rule matched
	Fallthrough                   // no rule matched: the auto_approve bool decided
	Unusable                      // a rule in some layer is unusable: all HITL
	Failed                        // the auto-approve:failed marker: HITL
	PathsUnreadable               // a container or paths fact was reached and unreadable: HITL
)

// Layer names a rule's source, as a Decision and the Settings list show it.
const (
	LayerLocal  = "local"
	LayerShared = "config.toml"
)

// Decision is one Approval's resolved mode and the reason for it.
type Decision struct {
	Mode   registry.Mode
	Reason Reason
	Index  int    // Rule: 1-based within its layer
	Layer  string // Rule: "local" | "config.toml"
	Label  string // Rule: canonical match text
	Source string // Fallthrough: the bool's layer ("local" | "config.toml" | "default")
	Err    string // Unusable / PathsUnreadable: the error
}

// ApprovalRule is one validated [[approvals.rule]] entry. An empty list is an absent
// field; at least one match field is non-empty (the reader enforces it).
type ApprovalRule struct {
	Context   []string
	Priority  []string // P0–P4
	Container []string // chart | checkpoint
	Paths     []string // doublestar globs, repo-root relative
	Mode      registry.Mode
}

// Rules is the layered Approval rule list: each layer in file order, local checked
// first. Unusable, "<file>: <error>", is set when any rule in either layer failed
// validation; it poisons every Decision to HITL.
type Rules struct {
	Local, Shared []ApprovalRule
	Unusable      string
}

// AutoApprove is the layered auto_approve bool the fallthrough follows, and its source.
type AutoApprove struct {
	On     bool
	Source string
}

// Label is the rule's whole match in canonical order, paths · context · priority ·
// container, each field written v1,v2. A paths-only rule shows its globs bare.
func (r ApprovalRule) Label() string {
	if len(r.Paths) > 0 && len(r.Context)+len(r.Priority)+len(r.Container) == 0 {
		return strings.Join(r.Paths, ",")
	}
	var parts []string
	if len(r.Paths) > 0 {
		parts = append(parts, "paths "+strings.Join(r.Paths, ","))
	}
	for _, f := range []struct {
		name string
		vals []string
	}{{"context", r.Context}, {"priority", r.Priority}, {"container", r.Container}} {
		if len(f.vals) > 0 {
			parts = append(parts, f.name+" "+strings.Join(f.vals, ","))
		}
	}
	return strings.Join(parts, " · ")
}

// Truncate cuts a Label to at most max runes, ending in … when it cut.
func Truncate(label string, max int) string {
	r := []rune(label)
	if len(r) <= max {
		return label
	}
	if max < 1 {
		return ""
	}
	return string(r[:max-1]) + "…"
}

// Resolve decides one Approval. paths is called lazily, at most once, and only when a
// paths field is evaluated. A container with no ID is one missing from the stamp
// source: a rule needing a container field then reads HITL, PathsUnreadable.
func Resolve(approval, container bd.Bead, paths func() ([]string, error), rules Rules, auto AutoApprove) Decision {
	if slices.Contains(approval.Labels, registry.AutoApproveFailedLabel) {
		return Decision{Mode: registry.HITL, Reason: Failed}
	}
	if rules.Unusable != "" {
		return Decision{Mode: registry.HITL, Reason: Unusable, Err: rules.Unusable}
	}
	var (
		got     []string
		gotErr  error
		fetched bool
	)
	readPaths := func() ([]string, error) {
		if !fetched {
			fetched = true
			got, gotErr = paths()
		}
		return got, gotErr
	}
	for _, layer := range []struct {
		name  string
		rules []ApprovalRule
	}{{LayerLocal, rules.Local}, {LayerShared, rules.Shared}} {
		for i, r := range layer.rules {
			ok, err := r.matches(container, approval.Parent, readPaths)
			if err != nil {
				return Decision{Mode: registry.HITL, Reason: PathsUnreadable, Err: err.Error()}
			}
			if ok {
				return Decision{Mode: r.Mode, Reason: Rule, Index: i + 1, Layer: layer.name, Label: r.Label()}
			}
		}
	}
	mode := registry.HITL
	if auto.On {
		mode = registry.AFK
	}
	return Decision{Mode: mode, Reason: Fallthrough, Source: auto.Source}
}

// matches ANDs the rule's fields, non-path fields first so a failing one skips the git
// read. An error is an unreadable fact reached during evaluation.
func (r ApprovalRule) matches(container bd.Bead, containerID string, paths func() ([]string, error)) (bool, error) {
	if len(r.Context)+len(r.Priority)+len(r.Container) > 0 && container.ID == "" {
		return false, fmt.Errorf("container %s not found", containerID)
	}
	if len(r.Context) > 0 && !slices.Contains(r.Context, bd.ContextOf(container)) {
		return false, nil // an unlabelled container reads "" and no listed name is empty
	}
	if len(r.Priority) > 0 && !slices.Contains(r.Priority, "P"+strconv.Itoa(container.Priority)) {
		return false, nil
	}
	if len(r.Container) > 0 && !slices.Contains(r.Container, containerWord(container.Kind)) {
		return false, nil
	}
	if len(r.Paths) == 0 {
		return true, nil
	}
	changed, err := paths()
	if err != nil {
		return false, err
	}
	for _, p := range changed {
		for _, g := range r.Paths {
			if ok, _ := doublestar.Match(g, p); ok {
				return true, nil
			}
		}
	}
	return false, nil
}

// containerWord is the container field's word for a container kind; "" for any other.
func containerWord(k contract.Kind) string {
	switch k {
	case contract.KindChart:
		return "chart"
	case contract.KindCheckpoint:
		return "checkpoint"
	}
	return ""
}

// decisions is the per-stamp Decision snapshot the TUI reads for its rows and drawer:
// bead ID → Decision, stamped beside the registry's mode snapshot from the same
// resolve. An Approval absent from it has no decision to show.
var decisions atomic.Pointer[map[string]Decision]

// SetDecisions swaps in the Decision snapshot, replacing the previous one whole.
func SetDecisions(m map[string]Decision) { decisions.Store(&m) }

// ResetDecisions clears the Decision snapshot; tests call it in Cleanup.
func ResetDecisions() { decisions.Store(nil) }

// DecisionOf is the stamped Decision for an Approval; false when none was stamped.
func DecisionOf(id string) (Decision, bool) {
	if m := decisions.Load(); m != nil {
		d, ok := (*m)[id]
		return d, ok
	}
	return Decision{}, false
}

func (d Decision) modeWord() string {
	if d.Mode == registry.AFK {
		return "AFK"
	}
	return "HITL"
}

func (d Decision) ruleText(label string) string {
	return fmt.Sprintf("rule %d %s (%s)", d.Index, d.Layer, label)
}

// Qualifier is the text after a row's or drawer title's mode, so the TUI and Luffy share
// one wording: "HITL · rule 2 local (**/*.rs)" for a Rule, "HITL · rules unusable",
// "HITL · paths unreadable". It is "" for a Fallthrough (bare AFK/HITL, as before) and
// for Failed (the auto-approve failed word stands alone). maxLabel > 0 cuts the rule's
// label with … (rows); 0 keeps it whole. Warn is whether the text is warn-styled.
func (d Decision) Qualifier(maxLabel int) (text string, warn bool) {
	switch d.Reason {
	case Rule:
		label := d.Label
		if maxLabel > 0 {
			label = Truncate(label, maxLabel)
		}
		return d.modeWord() + " · " + d.ruleText(label), false
	case Unusable:
		return "HITL · rules unusable", true
	case PathsUnreadable:
		return "HITL · paths unreadable", false
	}
	return "", false
}

// ModeBy is the Graph drawer's mode by field: what decided the mode, in full.
func (d Decision) ModeBy() string {
	switch d.Reason {
	case Rule:
		return d.ruleText(d.Label)
	case Unusable:
		return "rules unusable"
	case Failed:
		return "auto-approve failed"
	case PathsUnreadable:
		return "paths unreadable (" + d.Err + ")"
	}
	on := "off"
	if d.Mode == registry.AFK {
		on = "on"
	}
	return "auto-approve " + on + " (" + d.Source + ")"
}
