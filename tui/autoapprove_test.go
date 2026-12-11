package tui

import (
	"github.com/charmbracelet/x/ansi"
	"slices"
	"strings"
	"testing"

	"jayulabs.org/mugicrew/approvalmode"
	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/loop"
	"jayulabs.org/mugicrew/registry"
)

// autoApproveOn stamps the mode snapshot with auto-approve on over beads, as a refresh does.
func autoApproveOn(t *testing.T, beads ...bd.Bead) {
	t.Helper()
	o := loop.ReadAutoApprove
	t.Cleanup(func() { loop.ReadAutoApprove = o; registry.ResetModeSnapshots() })
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{On: true, Source: "local"} }
	loop.StampModeSnapshots(beads)
}

func actionableIDs(g graphData) []string {
	var ids []string
	for _, r := range g.actionable() {
		ids = append(ids, r.b.ID)
	}
	return ids
}

func TestActionableDropsAFKApprovalButKeepsMarkedOne(t *testing.T) {
	beads := append(execFixture(),
		dbead("mk", contract.KindApproval, "open", "cpA", 2, labeled(registry.AutoApproveFailedLabel)))
	g := graphData{beads: beads, sessions: execSessions()}

	if ids := actionableIDs(g); !slices.Contains(ids, "ap") || !slices.Contains(ids, "mk") {
		t.Fatalf("setting off: actionable = %v, want ap and mk listed", ids)
	}

	autoApproveOn(t, beads...)
	ids := actionableIDs(g)
	if slices.Contains(ids, "ap") {
		t.Errorf("setting on: waiting AFK Approval ap still in actionable %v", ids)
	}
	if !slices.Contains(ids, "mk") {
		t.Errorf("setting on: marked Approval mk missing from actionable %v", ids)
	}
	if !slices.Contains(ids, "sg") { // Surgery is unchanged
		t.Errorf("setting on: Surgery sg missing from actionable %v", ids)
	}
}

func TestIsHITLReadsApprovalMode(t *testing.T) {
	plain := dbead("ap", contract.KindApproval, "open", "cp", 1)
	marked := dbead("mk", contract.KindApproval, "open", "cp", 1, labeled(registry.AutoApproveFailedLabel))
	if !isHITL(&plain) {
		t.Error("setting off: Approval is not HITL")
	}
	autoApproveOn(t, plain, marked)
	if isHITL(&plain) {
		t.Error("setting on: Approval is HITL")
	}
	if !isHITL(&marked) {
		t.Error("setting on: marked Approval is not HITL")
	}
}

func TestMarkedApprovalShowsQualifierInActionable(t *testing.T) {
	beads := append(execFixture(),
		dbead("mk", contract.KindApproval, "open", "cpA", 2, labeled(registry.AutoApproveFailedLabel)))
	autoApproveOn(t, beads...)
	tab := execTab{g: graphData{beads: beads, sessions: execSessions()}}
	tab.flip = tab.expanded()
	var marked, plain string
	for _, r := range tab.g.actionable() {
		l, _ := tab.line(r, 10, nil, "")
		switch r.b.ID {
		case "mk":
			marked = ansi.Strip(l)
		case "sg":
			plain = ansi.Strip(l)
		}
	}
	if !strings.Contains(marked, "auto-approve failed") {
		t.Errorf("marked Approval row lacks the qualifier: %q", marked)
	}
	if strings.Contains(plain, "auto-approve failed") {
		t.Errorf("unmarked row carries the qualifier: %q", plain)
	}
}

func TestKindlessBeadIsNotHITL(t *testing.T) {
	kindless := bd.Bead{ID: "k"}
	if isHITL(&kindless) {
		t.Error("kindless bead is HITL")
	}
	if (graphData{}).launches(&kindless) {
		t.Error("kindless bead is a launchable leaf")
	}
}

// A refresh stamps the mode snapshots through a seam TestMain stubs, so a
// machine-local auto_approve never leaks into the tests that follow.
func TestRefreshDoesNotStampTheRealAutoApprove(t *testing.T) {
	o := loop.ReadAutoApprove
	t.Cleanup(func() { loop.ReadAutoApprove = o; registry.ResetModeSnapshots() })
	loop.ReadAutoApprove = func() loop.AutoApprove { return loop.AutoApprove{On: true} }
	registry.ResetModeSnapshots()

	New(nil, nil).load()()

	if !isHITL(&bd.Bead{Kind: contract.KindApproval}) {
		t.Fatal("a refresh stamped the real auto_approve: an Approval reads AFK")
	}
}

// The test binary's stamp reads fixed modes, never the machine's auto_approve or
// land_strategy: a plain Approval stays HITL after a stamp.
func TestStampReadsFixedModesNotTheMachinesConfig(t *testing.T) {
	t.Cleanup(registry.ResetModeSnapshots)
	loop.StampModeSnapshots([]bd.Bead{{ID: "ap", Kind: contract.KindApproval, Status: "open"}})
	if got := registry.ModeOf("ap", contract.KindApproval, nil); got != registry.HITL {
		t.Errorf("plain Approval after a stamp = %v, want HITL", got)
	}
}

// stampDecision stamps one Approval's Decision snapshot, as a refresh would.
func stampDecision(t *testing.T, id string, d approvalmode.Decision) {
	t.Helper()
	t.Cleanup(func() { approvalmode.ResetDecisions(); registry.ResetModeSnapshots() })
	registry.SetApprovalModes(map[string]registry.Mode{id: d.Mode})
	approvalmode.SetDecisions(map[string]approvalmode.Decision{id: d})
}

func TestApprovalRowAndDrawerNameTheDecidingReason(t *testing.T) {
	long := "**/*.rs,**/*.toml,docs/**/*.md" // longer than a row keeps
	cases := []struct {
		name      string
		d         approvalmode.Decision
		row       string // "" = no qualifier on the row
		drawer    string // the title's mode word
		modeBy    string
		rowAbsent string
	}{
		{"rule", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Rule, Index: 2, Layer: "local", Label: "**/*.rs"},
			"HITL · rule 2 local (**/*.rs)", "HITL · rule 2 local (**/*.rs)", "rule 2 local (**/*.rs)", ""},
		{"afk rule", approvalmode.Decision{Mode: registry.AFK, Reason: approvalmode.Rule, Index: 1, Layer: "config.toml", Label: "context mugicrew"},
			"", "AFK · rule 1 config.toml (context mugicrew)", "rule 1 config.toml (context mugicrew)", ""},
		{"long label", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Rule, Index: 1, Layer: "local", Label: long},
			"HITL · rule 1 local (" + approvalmode.Truncate(long, rowQualifierMax) + ")", "HITL · rule 1 local (" + long + ")", "rule 1 local (" + long + ")", ""},
		{"fallthrough on", approvalmode.Decision{Mode: registry.AFK, Reason: approvalmode.Fallthrough, Source: "local"},
			"", "AFK", "auto-approve on (local)", "rule"},
		{"fallthrough off", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Fallthrough, Source: "config.toml"},
			"", "HITL", "auto-approve off (config.toml)", "rule"},
		{"unusable", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Unusable, Err: "x"},
			"HITL · rules unusable", "HITL · rules unusable", "rules unusable", ""},
		{"failed", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.Failed},
			"auto-approve failed", "HITL", "auto-approve failed", ""},
		{"paths", approvalmode.Decision{Mode: registry.HITL, Reason: approvalmode.PathsUnreadable, Err: "bad pin"},
			"HITL · paths unreadable", "HITL · paths unreadable", "paths unreadable (bad pin)", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			beads := append(execFixture(), dbead("mk", contract.KindApproval, "open", "cpA", 2))
			if c.d.Reason == approvalmode.Failed {
				beads[len(beads)-1].Labels = []string{registry.AutoApproveFailedLabel}
			}
			stampDecision(t, "mk", c.d)
			tab := execTab{g: graphData{beads: beads, sessions: execSessions()}}
			tab.flip = tab.expanded()
			var row string
			for _, r := range tab.g.actionable() {
				if r.b.ID == "mk" {
					l, _ := tab.line(r, 10, nil, "")
					row = ansi.Strip(l)
				}
			}
			if c.row != "" && !strings.Contains(row, c.row) {
				t.Errorf("row %q lacks %q", row, c.row)
			}
			if c.row == "" && strings.Contains(row, "rule ") {
				t.Errorf("row %q carries a qualifier", row)
			}
			b := beads[len(beads)-1]
			g := graphData{beads: beads, sessions: execSessions()}
			body := ansi.Strip(graphTab{graphData: g, sel: b.ID}.detailBody())
			if !strings.Contains(body, "mode by") || !strings.Contains(body, c.modeBy) {
				t.Errorf("drawer lacks mode by %q:\n%s", c.modeBy, body)
			}
			if !strings.Contains(strings.SplitN(body, "\n", 2)[0], c.drawer) {
				t.Errorf("drawer title lacks %q:\n%s", c.drawer, body)
			}
		})
	}
}
