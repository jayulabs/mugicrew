// Package nami holds Nami, the charting crewmate. She owns grilling/research
// (and chart-conflict) and stewards the chart (GLOSSARY.md): she maps the fog
// toward a Destination Luffy's triage settled (ADR 0129), and reconcile is the
// idempotent graph-driver behind a drained Chart (spec §8). A charting session
// ends one of five ways: keep the Chart with its fog seeded, finish it in place
// (no fog, ADR 0357), hand it back, reject it, or mark it a duplicate.
package nami

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"slices"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contexts"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/eventlog"
	"jayulabs.org/mugicrew/forge"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/selfexe"
	"jayulabs.org/mugicrew/strand"
)

// Nami is the concrete charting crewmate. It carries no state; bd access and the
// harness arrive on the ctx (spec §4).
type Nami struct{}

// Nami satisfies the crewmate contract.
var _ contract.Crewmate = Nami{}

// Run is the AFK path the loop dispatches. It branches on kind: a kind:research
// bead takes the agentic, harness-driven path (runResearch, spec §5)
// — a categorically different mechanism from the pure graph-driving every other
// kind falls through to. For those, the loop hands only ID+Kind, so Run re-reads
// the bead's current graph neighborhood, then reconciles it (spec §8.4 —
// Nami.Run(chart) IS reconcile(chart), §8.2).
func (Nami) Run(ctx contract.Ctx, bead contract.Bead) error {
	switch bead.Kind {
	case contract.KindResearch:
		return runResearch(ctx, bead)
	case contract.KindChartConflict:
		return runChartConflict(ctx, bead)
	}
	b, err := bd.Show(bead.ID)
	if err != nil {
		return err
	}
	return Nami{}.Reconcile(ctx, b)
}

// runResearch is Nami's agentic AFK path for a kind:research defog bead (spec §5).
// Unlike Reconcile's pure graph-driving, it reaches the harness:
// it composes a bead-anchored Invocation whose prompt inlines the whole research
// workflow (primary-sources discipline + the <docs-root>/docs/research/
// landing convention — no packaged-skill selector, no allowedTools change),
// runs it headless via ctx.Harness().Run, then closes the bead itself with the
// agent's pointer line as the reason (ADR 0001/0003 — mutate the graph yourself).
// Idempotent roll-forward, mirroring reconcileChart: an errored Run leaves the bead
// open for the next tick; the close is Open()-guarded so a re-run after a completed
// run is a no-op; and the prompt tells the agent to reuse an existing doc so a crash
// between the agent's Write and this close converges on re-dispatch (no duplicate
// doc, no double close).
func runResearch(ctx contract.Ctx, bead contract.Bead) error {
	inv, err := contract.NewInvocation(bead.ID, contexts.FocusUnder(researchPrompt(bead.ID), bead.ID, bd.Show))
	if err != nil {
		return err
	}
	_, reason, _, open, err := bd.RunSession(ctx, inv, bd.Show)
	if err != nil || !open {
		return err // errored Run leaves the bead open for the next tick; closed (swept, or by a prior run): done
	}
	// The agent ends its run with the pointer line "Wrote <path>: <summary>", <path>
	// being docs/research/<slug>.md or <context dir>/docs/research/<slug>.md (see
	// bd.IsResearchedReason); that IS the close reason. Only the pointer means a
	// doc landed to close against: an exit-0 run that printed some other final line (or none)
	// must NOT false-close the bead, and is a failed effort: the error leaves the
	// bead open and counts toward the failure pause (ADR 0078).
	if !bd.IsResearchedReason(reason) {
		if chartLanded(bead.ID) {
			// integrate was refused exit 3 and the agent stopped: the Chart landed past the
			// finding, so it is a clean, unclosed finish and the backstop's landed arm
			// carries the bead onto the Chart's Remnant (ADR 0434).
			return nil
		}
		return fmt.Errorf("research %s: final line is not a %q pointer: %q", bead.ID, researchDocPointer, reason)
	}
	return bd.Close(bead.ID, reason)
}

// chartLanded says the Chart parenting bead has landed on mainline (its trailer is
// there). A failed read or an unparented bead reads as not landed: the effort then
// fails as any other non-pointer finish does.
func chartLanded(beadID string) bool {
	b, err := bd.Show(beadID)
	if err != nil || b.Parent == "" {
		return false
	}
	_, err = landedBase(git.TrailerFor(string(contract.KindChart), b.Parent))
	return err == nil
}

// resolvedOutcome prefixes the chart-conflict agent's success line, "Resolved:
// <summary>" (ADR 0080 §1). Go closes the bead "resolved: <summary>" (ADR 0400 §1),
// so the agent's protocol stays as it is and the outcome word is Go's.
const resolvedOutcome = "Resolved:"

// resolvedReason is the outcome word of a resolved Chart-conflict's close reason, in
// the <outcome>[: <detail>] shape of ADR 0396 §5.
const resolvedReason = "resolved"

// resolvedCloseReason is the close reason for the agent's summary: "resolved: <summary>",
// or bare "resolved" when the summary is empty or blank. The summary keeps its case.
func resolvedCloseReason(summary string) string {
	if summary = strings.TrimSpace(summary); summary != "" {
		return resolvedReason + ": " + summary
	}
	return resolvedReason
}

// runChartConflict is Nami's AFK arm for a chart-conflict (ADR 0080; hybrid, ADR
// 0019): the headless agent resolves and commits on its effort branch in this
// worktree, Go checks, publishes and does the graph. It reads the Base:/Tip: pins
// (no base is an error), records the session-start HEAD, and runs the session.
// Only a last non-empty line of "Resolved: <summary>" closes (Go writes the reason
// "resolved: <summary>", ADR 0400 §1), and only once the
// post-resolve check passes against the carried base and Go's mugicrew integrate
// then publishes the rewrite (Spec FR 13–14); a failed check restores the
// session-start tip and fails the effort, publishing nothing. A Chart has no
// review gate, so the close alone re-drains it — no Review. "Escalate: <title>"
// files a grilling (escalateChartConflict, ADR 0079) and runs no check, so
// finished-rebase progress stays, except for a gate-failed one, which restores the
// session-start tip first and so keeps no rebase and no doc commit (ADR 0443 §12). Any other final line (empty, prose) is an
// error, so a confused agent counts toward ADR 0078's failure pause. No "already
// resolved" fast path (ADR 0080 §6): the prompt's roll-forward makes a
// re-dispatch one cheap session.
//
// It runs under the chart-conflict's claim, which its dispatcher takes: the
// grilling spawn is serialized by bd.UnderClaim(chart-conflict). A hand-run
// mugicrew reconcile <chart-conflict> holds no claim and is outside that
// contract (ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-ref-race…) §1).
func runChartConflict(ctx contract.Ctx, bead contract.Bead) error {
	b, err := bd.Show(bead.ID)
	if err != nil {
		return err
	}
	base, tip, err := chartConflictPins(b)
	if err != nil {
		return err
	}
	// A nested Chart's branch lives in the child tree <tree>/<dir>: head, check and
	// restore all run there, against the child's base (Spec FR 30).
	// The handle is the effort tree's <cwd>/<dir>, not RepoOfID's main checkout of
	// the child: restore must never reset a human's checkout.
	repo, err := childTreeOfID(b.Parent)
	if err != nil {
		return err
	}
	start, err := headIn(repo, "HEAD")
	if err != nil {
		return err
	}
	inv, err := contract.NewInvocation(bead.ID, contexts.FocusByID(chartConflictPrompt(bead.ID), b.Parent, bd.Show))
	if err != nil {
		return err
	}
	_, line, res, open, err := bd.RunSession(ctx, inv, bd.Show)
	if err != nil || !open {
		return err // errored Run: the bead stays open; closed (swept, or by a prior run): done, no check, no integrate
	}
	if title, ok := strings.CutPrefix(line, escalateOutcome); ok {
		// A gate-failed escalation publishes nothing (ADR 0443 §12): the backstop's integrate
		// would otherwise move the Chart branch with the session's rebase and doc commits, and
		// the later Moot: or Resolved: run, cut at the old Tip:, could not undo or build on it.
		if BodyVariant(b.Description) == ConflictGateFailed {
			if err := restoreResolved(repo, start); err != nil {
				return err
			}
		}
		return escalateChartConflict(ctx, b, strings.TrimSpace(title), res.Output)
	}
	if why, ok := strings.CutPrefix(line, mootOutcome); ok {
		return mootChartConflict(ctx, b, repo, start, strings.TrimSpace(why))
	}
	summary, ok := strings.CutPrefix(line, resolvedOutcome)
	if !ok {
		return fmt.Errorf("chart-conflict %s: final line %q is not a %s outcome", bead.ID, line, resolvedOutcome)
	}
	if err := checkChartConflict(repo, b, base, tip, start); err != nil {
		return errors.Join(err, restoreResolved(repo, start))
	}
	// Publish only a checked rewrite, and check it before the replay of commits
	// integrated onto the Chart since Tip, which check 3 would flag as stray.
	var out strings.Builder
	switch rc := integrate(&out); rc {
	case 0:
	case 2: // logged integrate.conflict; with no agent left to resolve it, the backstop's re-run pauses it integrate-conflict (ADR 0102 §6)
		return nil
	case 4: // no cut point survived a rewrite: non-transient, the backstop's re-run pauses it integrate-conflict naming no-cut-point
		return nil
	case 5: // refused off its pinned tip: the backstop's re-run closes it moot, re-pins it once, or pauses it
		return nil
	default:
		return fmt.Errorf("chart-conflict %s: mugicrew integrate exited %d; nothing was closed: %s", bead.ID, rc, strings.TrimSpace(out.String()))
	}
	if b, err = bd.Show(bead.ID); err != nil {
		return err
	}
	if b.Open() {
		return bd.CloseOnPublish(ctx, bead.ID, resolvedCloseReason(summary), nil)
	}
	return nil // already closed by a prior run: no double close
}

// mootOutcome prefixes the chart-conflict agent's "Moot: <one-line why>" line, the door ADR 0443 §11
// gives item 5's moot: close.
const mootOutcome = "Moot:"

// mootChartConflict is the Go half of Moot: a gate-failed chart-conflict whose closed answered:
// grilling blocker says the fix is someone else's. It runs no check and no integrate, restores the
// effort tree to its start (the Chart branch never moves, so its Approval stands) and closes the bead
// moot: <why> on publish. Any other variant, or no answered grilling, is a failed run like any
// unknown ending: the bead stays open.
func mootChartConflict(ctx contract.Ctx, b bd.Bead, repo git.Repo, start, why string) error {
	if BodyVariant(b.Description) != ConflictGateFailed {
		return fmt.Errorf("chart-conflict %s: %s is only for a %s chart-conflict, not %q", b.ID, mootOutcome, ConflictGateFailed, BodyVariant(b.Description))
	}
	if why == "" {
		return fmt.Errorf("chart-conflict %s: %s needs a one-line why", b.ID, mootOutcome)
	}
	gs, err := bd.BlockersOfKind(b.ID, contract.KindGrilling)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(gs, func(g bd.Bead) bool {
		return g.Status == "closed" && strings.HasPrefix(g.CloseReason, bd.AnsweredReason)
	}) {
		return fmt.Errorf("chart-conflict %s: %s needs a closed %s grilling blocker whose answer says so", b.ID, mootOutcome, bd.AnsweredReason)
	}
	if err := restoreResolved(repo, start); err != nil {
		return err
	}
	return bd.CloseOnPublish(ctx, b.ID, "moot: "+why, nil)
}

// escalateOutcome prefixes the chart-conflict agent's escalation line, "Escalate:
// <title>", which ends its payload block; payloadStart opens that block (ADR 0079 (mugicrew-afk-chart-conflict-escalates…)).
const (
	escalateOutcome = "Escalate:"
	payloadStart    = "Blocks:"
)

// escalateChartConflict is the Go half of an escalation (ADR 0079 §4–6, Spec
// D6). An open grilling blocker already on the conflict files nothing, so a re-run
// can't stack escalations. Otherwise it files a grilling Draft child of the Chart,
// drafted-by and discovered-from the conflict (FR4), titled from the Escalate: line; its body is the payload
// (the last Blocks: line up to the Escalate: line) plus how to answer. It hands
// conflict blocks→grilling to the publish, so the grilling and its gate appear in
// one batch and the conflict leaves bd ready until a human closes the grilling.
// No Blocks: payload or an empty title is a failed effort, not an empty question.
func escalateChartConflict(ctx contract.Ctx, conflict bd.Bead, title, output string) error {
	open, err := bd.OpenBlockersOfKind(conflict.ID, contract.KindGrilling)
	if err != nil || len(open) > 0 {
		return err
	}
	payload := escalationPayload(output)
	if title == "" || payload == "" {
		return fmt.Errorf("chart-conflict %s: %q needs a title and a Blocks: payload", conflict.ID, escalateOutcome+" "+title)
	}
	body := payload + fmt.Sprintf("\n\nAnswer each numbered question in this bead's notes under the same number, "+
		"then open it with the TUI launch key: Nami records the answers and closes it %s. Do not close it by hand, commit to the Chart branch or close %s: the AFK resolve applies the answers (ADR 0079 (mugicrew-afk-chart-conflict-escalates…)).", bd.AnsweredReason, conflict.ID)
	id, err := bd.SpawnChild(conflict.Parent, bd.Successor{Kind: contract.KindGrilling, Title: title, Description: body, DraftedBy: conflict.ID, DiscoveredFrom: conflict.ID,
		Serializer: bd.UnderClaim(conflict.ID)})
	if err != nil {
		return err
	}
	// ponytail: a fresh id can't hold the edge yet; kept per D6 so the publish
	// never carries a line bd would reject (one bad line rolls the batch back).
	var edges []bd.Edge
	if held, err := bd.HasEdge(conflict.ID, id, "blocks"); err != nil {
		return err
	} else if !held {
		edges = append(edges, bd.Edge{From: conflict.ID, To: id, Type: "blocks"})
	}
	return bd.EdgesOnPublish(ctx, conflict.ID, edges)
}

// escalationPayload is the agent's payload block: from its last "Blocks:" line up
// to (not including) the final Escalate: line, trimmed; "" when there is none.
func escalationPayload(output string) string {
	lines := strings.Split(strings.TrimSpace(output), "\n")
	for i := len(lines) - 2; i >= 0; i-- {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), payloadStart) {
			return strings.TrimSpace(strings.Join(lines[i:len(lines)-1], "\n"))
		}
	}
	return ""
}

// Launch composes the HITL command a human opens (spec §9.3). A Grilling opens
// an agent-variety interview session, formatted by the harness; a Survey opens
// the charting session on its parent Chart (Spec mc-r832 D6). A Chart is a
// container, a Signal is Luffy's to triage (ADR 0129), and research and
// chart-conflict are AFK (loop-only, ADR 0080); none is launchable here.
func (Nami) Launch(ctx contract.Ctx, bead contract.Bead) (contract.LaunchCommand, error) {
	var prompt string
	switch bead.Kind {
	case contract.KindGrilling:
		prompt = grillingPrompt(bead.ID)
		if b, err := bd.Show(bead.ID); err == nil && hasSourceLine(b.Description) {
			prompt = sourceGrillingPrompt(bead.ID)
		}
		cc, open, err := bd.OpenChartConflict(bead.ID)
		if err != nil {
			return nil, err
		}
		if open {
			prompt = escalationGrillingPrompt(bead.ID, cc)
		}
		prompt = contexts.FocusUnder(prompt, bead.ID, bd.Show)
	case contract.KindSurvey:
		b, err := bd.Show(bead.ID)
		if err != nil {
			return nil, err
		}
		if b.Parent == "" {
			return nil, fmt.Errorf("nami.Launch: survey %s has no parent Chart", bead.ID)
		}
		prompt = contexts.FocusByID(chartingPrompt(bead.ID, b.Parent), b.Parent, bd.Show)
	case contract.KindRemnant:
		chart, ok, err := bd.RemnantLanded(bead.ID)
		if err != nil {
			return nil, fmt.Errorf("nami.Launch: %w", err)
		}
		if !ok {
			return nil, fmt.Errorf("nami.Launch: Remnant %s is a child of no landed Chart", bead.ID)
		}
		prompt = contexts.FocusByID(remnantPrompt(bead.ID, chart), chart, bd.Show)
	default:
		return nil, fmt.Errorf("nami.Launch: kind %q is not a launchable HITL kind", bead.Kind)
	}
	inv, err := contract.NewInvocation(bead.ID, prompt)
	if err != nil {
		return nil, err
	}
	return ctx.Harness().LaunchCommand(inv)
}

// remnantPrompt is the walk-through a launched Chart Remnant runs (ADR 0434 point 2):
// Zoro's Checkpoint walk-through over a landed Chart, with the same dry-run and
// recommended exit.
//
//go:embed prompts/remnant.md
var remnantTmpl string

func remnantPrompt(remnantID, chartID string) string {
	return fmt.Sprintf(remnantTmpl, remnantID, chartID)
}

// grillingPrompt is the interview workflow a Grilling defog bead's launched agent
// runs (spec §9.3: agent variety). It resolves the bead one way — close it once
// the question is answered and the answer recorded on the bead. Charting-quality
// interviewing is OOS; this fixes only the resolve contract. The session skeleton
// (claim, orient, capture as docs, tend, record and close, guardrail) is the
// defog-session Crew doc, shared with Sanji's prototype; the interview is the
// vendored grilling + domain-modeling Crew docs (ADR 0087, ADR 0088). Offshoot
// Signals are discovered-from the bead that found them (ADR 0006).
//
//go:embed prompts/grilling.md
var grillingTmpl string

func grillingPrompt(grillingID string) string {
	return grillingPromptClosing(grillingID, fmt.Sprintf("       bd close %s --reason \"answered: <one-line summary>\"", grillingID))
}

// grillingPromptClosing renders the grilling workflow with closeBlock as its
// one close instruction, so a framing that owns the close line (the Source
// variant) never leaves the plain one beside it.
func grillingPromptClosing(grillingID, closeBlock string) string {
	return fmt.Sprintf(grillingTmpl, grillingID, contract.DraftInstruction(grillingID), contract.IntegrateExits(), closeBlock, bd.ObsoleteReason, bd.SupersededReason)
}

// sourceCloseTmpl is the verdict-prefixed close block of a filed grilling (ADR 0339).
//
//go:embed prompts/grilling-source-close.md
var sourceCloseTmpl string

// sourceGrillingTmpl frames a Merge Request review thread's grilling: the
// reviewer left a question or ask on the Chart, so the session answers it in the
// close reason, closes it as not needed, or writes the change (ADR 0199).
//
//go:embed prompts/grilling-source.md
var sourceGrillingTmpl string

// sourceGrillingPrompt is the plain grilling prompt under the Source: framing, so the Draft instruction and the close contract carry over.
func sourceGrillingPrompt(grillingID string) string {
	return sourceGrillingTmpl + "\n" + grillingPromptClosing(grillingID, strings.TrimRight(fmt.Sprintf(sourceCloseTmpl, grillingID), "\n"))
}

// escalationCloseTmpl is the close block of a chart-conflict escalation grilling
// (ADR 0079 (mugicrew-afk-chart-conflict-escalates…)): answers in the notes, no Chart edits.
//
//go:embed prompts/grilling-escalation-close.md
var escalationCloseTmpl string

// escalationGrillingPrompt is the plain grilling prompt under the escalation close block: the
// open chart-conflict blocks on this grilling, and its next AFK resolve applies the answers.
func escalationGrillingPrompt(grillingID, conflictID string) string {
	return grillingPromptClosing(grillingID, strings.TrimRight(fmt.Sprintf(escalationCloseTmpl, grillingID, conflictID, bd.AnsweredReason), "\n"))
}

// hasSourceLine reports a "Source:" key line in a grilling body; a quoted
// "> Source:" does not start a line with the key, so it never matches.
func hasSourceLine(body string) bool {
	_, ok := git.ParseLine(body, "Source:")
	return ok
}

// researchDocPointer is the form of the pointer line the research agent emits as
// its final line — the line Nami takes as the close reason. Named once so the
// guard's error and the prompt's emit line (%[2]s) derive from the same string and
// can't drift (mirrors wayfinderMapFields); bd.IsResearchedReason is the matcher.
const researchDocPointer = bd.ResearchedReason + "<path>: <one-line summary of the finding>"

// researchPrompt is the research workflow an AFK kind:research bead's agent runs
// (spec §5.3: the prompt carries the workflow, embedded in-repo, not
// the packaged skill). It reproduces the research skill's primary-sources discipline
// and the <docs-root>/docs/research/ landing convention (the focused context's
// docs tree, else the root's) verbatim, tells the agent to reuse an existing doc for this bead so crash-recovery converges, and
// hands the close back to Nami: the agent ends with the pointer line, Nami runs the
// bd close. Pure — asserted through the Nami.Run seam test.
//
//go:embed prompts/research.md
var researchTmpl string

func researchPrompt(researchID string) string {
	return fmt.Sprintf(researchTmpl, researchID, researchDocPointer, contract.IntegrateExits())
}

// chartConflictPrompt is the headless resolve workflow runChartConflict runs (ADR
// 0030 §3–5, ADR 0079, ADR 0080): one prompt for both variants — rebase onto the
// carried base, or renumber the Chart's clashing numbered files above mainline's max and
// sweep references only in what the Chart owns — committing on the Chart branch
// and ending in one outcome line for Go; the agent never closes the bead. The
// payload (branch, Base:, Tip:, variant) is the bead body. Rationale the prompt
// no longer cites (ADR 0088 §6): the conflict policy (ADR 0011), no re-review on
// re-land (ADR 0009), the dispatched worktree holds the Chart branch (ADR 0071).
// The renumber procedure is the sequence-renumber Crew doc, shared with Franky's
// conflict (ADR 0030).
//
//go:embed prompts/chart-conflict.md
var chartConflictTmpl string

// completedDefogReasons and skippedDefogReasons are the close reasons the readers
// of closed defog children filter on (Spec mc-3cnhf.74 D7): a child closed with a
// completed reason is a decision, one closed with a skipped reason is not, and
// any other reason is legacy and read as before (ADR 0399 §4).
const (
	completedDefogReasons = bd.AnsweredReason + ", " + bd.ResearchedReason + "<…>docs/research/<slug>.md or " + bd.PrototypedReason
	skippedDefogReasons   = bd.ObsoleteReason + ", " + bd.SupersededReason + " or " + bd.WithdrawnReason
)

func chartConflictPrompt(conflictID string) string {
	return fmt.Sprintf(chartConflictTmpl, conflictID, bd.AnsweredReason)
}

// wayfinderMapFields aliases contract.WayfinderMapFields — the sections a Chart body
// carries (spec §8.1), now single-sourced in contract so nami's prompts and
// contract.ChartPlaceholderBody compose from one string and can't drift.
const wayfinderMapFields = contract.WayfinderMapFields

// chartingPrompt is the charting session a Survey's Launch opens (ADR 0129,
// Spec mc-r832 D7). It claims and drafts as the Survey, but works on the parent
// Chart: read the Destination and Notes Luffy wrote, map Notes /
// Not-yet-specified / Out-of-scope and seed the defog beads as Chart children,
// or push back (ADR 0130: narrow in place, split an offshoot Signal, hand back,
// finish in place on the human's assent to no fog, or reject/duplicate on the
// human's assent), closing only the Chart or, finishing in place, neither bead. The
// clean-exit publish, Survey close and claim release are hitl-run's, in Go.
// Section meanings and defog-create rules are the chart-body Crew doc.
//
//go:embed prompts/charting.md
var chartingTmpl string

func chartingPrompt(surveyID, chartID string) string {
	return fmt.Sprintf(chartingTmpl, surveyID, wayfinderMapFields, contract.DraftInstruction(surveyID), chartID, bd.ObsoleteReason, bd.SupersededReason)
}

// speccingPrompt is the fork-of-to-spec workflow the AFK speccing session runs
// over a defogged Chart: read the Chart body + every closed defog bead + the
// closed Survey's notes + prototype side-refs, then author the one
// already-spawned Spec's body via bd update (no new bead, no triage label).
// Mirrors chartingTmpl/grillingTmpl. Names the five Chart-body sections via the
// shared wayfinderMapFields so they can't drift.
// Its Spec-body write is serialized by the loop's one container step per container.
// The seven sections are the spec-template Crew doc, shared with charting, and
// the section meanings the chart-body Crew doc (ADR 0088).
//
//go:embed prompts/speccing.md
var speccingTmpl string

func speccingPrompt(chartID string) string { return speccingPromptWith(chartID, "") }

// speccingPromptWith is speccingPrompt followed by remnant, the paragraph a landed
// Chart's dropped or offshoot Remnant adds (remnantParagraph); "" leaves the prompt
// unchanged.
func speccingPromptWith(chartID, remnant string) string {
	return fmt.Sprintf(speccingTmpl, chartID, wayfinderMapFields, completedDefogReasons, skippedDefogReasons) + remnant
}

// remnantParagraph tells the speccing session what a Chart's closed Remnant says is
// absent (ADR 0434 point 4): its exit (rem's close reason), the Stranded: line, the
// stranded beads and paths and the carried children. signalTitle names an offshoot's
// Signal. Pure, "" for a Remnant that is not closed dropped or offshoot. A Remnant that
// recorded the list as unknown carries no list: every decision closed after the last
// Approval is absent.
func remnantParagraph(rem bd.Bead, signalTitle string) string {
	exit := rem.CloseReason
	switch {
	case exit == "dropped":
	case strings.HasPrefix(exit, "offshoot:"):
		if signalTitle != "" {
			exit += " (" + signalTitle + ")"
		}
	default:
		return ""
	}
	body := bd.ParseRemnantBody(rem.Description)
	var b strings.Builder
	b.WriteString("\n## What did not land\n\n")
	fmt.Fprintf(&b, "This Chart landed at an earlier pin than its branch head, and its Remnant closed %s. The work stranded after the pin is absent from mainline and from your tree, so it is not a decision for this Spec.\n\n", exit)
	if u := body.StrandedUnknown(); u != "" {
		fmt.Fprintf(&b, "The Remnant could not read what was stranded (%s). Treat every decision closed after the last Approval as absent: do not synthesize it into the Spec.\n", u)
		return b.String()
	}
	if l := body.StrandedLine(); l != "" {
		b.WriteString(l + "\n")
	}
	for _, x := range body.StrandedBeads() {
		b.WriteString("Stranded bead: " + x + "\n")
	}
	for _, x := range body.StrandedPaths() {
		b.WriteString("Stranded path: " + x + "\n")
	}
	for _, c := range body.Children() {
		b.WriteString("Child: " + c.Value + "\n")
	}
	b.WriteString("\nThe notes of those beads, and any Decisions-so-far line citing them, are not decisions for this Spec; skip them. Those paths are not on mainline, so do not ground the Spec in them.\n")
	return b.String()
}

// respinParagraph is the paragraph of a respin Chart, rendered from the Remnant it is
// caused-by (ADR 0434): the landed Chart's closed defog beads and Survey are the
// session's own, and nothing is absent. Pure.
func respinParagraph(landedID, landedTitle string) string {
	var b strings.Builder
	b.WriteString("\n## What landed before\n\n")
	fmt.Fprintf(&b, "This Chart respins %q, which landed at an earlier pin than its branch head. The landed Chart is %s, and its title is the one this Chart shares. Read that Chart's closed defog beads and Survey as your own: they are decisions for this Spec. Nothing is absent.\n\n    bd show %s\n    bd dep list %s --direction=up --json     # the landed Chart's children\n", landedTitle, landedID, landedID, landedID)
	return b.String()
}

// chartRemnantParagraph is the paragraph for chart's Remnant, "" when it has none. A
// respin Chart caused-by a Remnant gets respinParagraph, followed by its own Remnant's
// paragraph when it landed early itself.
func chartRemnantParagraph(chart bd.Bead) (string, error) {
	var out string
	remID, ok, err := bd.CausedBy(chart.ID, contract.KindRemnant)
	if err != nil {
		return "", err
	}
	if ok {
		landedID, ok, err := bd.RemnantLanded(remID)
		if err != nil {
			return "", err
		}
		if ok {
			landed, err := bd.Show(landedID)
			if err != nil {
				return "", err
			}
			if landed.Kind == contract.KindChart {
				out = respinParagraph(landed.ID, landed.Title)
			}
		}
	}
	rem, ok, err := bd.RemnantOf(chart.ID)
	if err != nil || !ok {
		return out, err
	}
	title := ""
	if sig, ok := strings.CutPrefix(rem.CloseReason, "offshoot: "); ok {
		if s, err := bd.Show(strings.Fields(sig + " ")[0]); err == nil {
			title = s.Title
		}
	}
	return out + remnantParagraph(rem, title), nil
}

// promoteOrStampPrompt is the AFK judge workflow reconcileChart dispatches over a
// drained-but-unstamped, charted Chart (ADR 0021/0022): read the Chart
// body AND its closed children (required — closed children are authoritative,
// Decisions-so-far advisory), bucket-sort every standing Not-yet-specified bullet,
// then PROMOTE remaining fog into fresh defog children, STAMP chart:defogged when
// nothing promotable stands, or ESCALATE one grilling child when a load-bearing
// bullet can't be classified — never blind-stamp. The agent mutates the graph
// itself; the handler is thin (no re-read, no close). The judge is not the only
// stamper: a Survey also stamps on a no-fog finish (ADR 0357) and skips the
// promote path. Mirrors speccingTmpl; names
// the five Chart-body sections via the shared wayfinderMapFields and the stamp via
// contract.LabelDefogged (the loop's dispatch gate), so neither can drift. The
// section meanings and defog-create rules are the chart-body Crew doc (ADR 0088).
//
//go:embed prompts/promote-or-stamp.md
var promoteOrStampTmpl string

func promoteOrStampPrompt(chartID string) string {
	return fmt.Sprintf(promoteOrStampTmpl, chartID, wayfinderMapFields, contract.DraftInstruction(chartID), contract.LabelDefogged, contract.IntegrateExits(), completedDefogReasons, skippedDefogReasons)
}

// Reconcile drives a bead to its conformant next state (spec §8.2), the single
// idempotent primitive behind both the accept path and (later) the
// drained-Chart Run. It takes the already-read bead (its graph neighborhood), so
// no caller reads twice.
func (Nami) Reconcile(ctx contract.Ctx, bead bd.Bead) error {
	switch bead.Kind {
	case contract.KindChart:
		return reconcileChart(ctx, bead)
	default:
		return fmt.Errorf("nami.Reconcile: kind %q has no reconcile handler", bead.Kind)
	}
}

// chartBranch is the git branch a Chart accrues on (ADR 0010 §3: chart/<id>),
// built via git/'s naming helper so the convention lives in one place. Pure, so
// the name reconcileChart lands is checkable without git.
func chartBranch(chartID string) string {
	return git.BranchName(string(contract.KindChart), chartID)
}

// chartTrailer is the land trailer a drained Chart stamps its squash commit with
// (ADR 0010 §2: "Chart: <id>"), built via git/'s trailer rule so LandedBase greps
// back the exact same string Zoro re-derives. Pure, so the trailer
// reconcileChart computes is checkable without git.
func chartTrailer(chartID string) string {
	return git.TrailerFor(string(contract.KindChart), chartID)
}

// carryOrdering carries pred's Ordering edges to succ outside the publish batch
// (ADR 0085), and records the carry. A carry error fails the reconcile, leaving
// pred open for the next reconcile to retry.
func carryOrdering(pred bd.Bead, succ string) error {
	moved, skipped, err := bd.Carry(pred.ID, succ)
	return eventlog.RecordCarry(pred, succ, moved, skipped, err)
}

// placeholderSpecBody is the seed body the emitted Spec carries until the speccing
// session authors the real one (§8.4): a visible marker that also IS the
// idempotency signal — reconcileChart runs the session only while the Spec body
// still equals this, and closes the Chart only once the session has replaced it.
const placeholderSpecBody = "Spec body — to be authored by the speccing session over the defogged Chart."

// specSuccessor is the one Spec a drained Chart spawns (§8.4): a leaf kind:spec
// bead seeded with the placeholder body, a Draft by the Chart. Pure, so the emitted shape (leaf, kind,
// placeholder marker) is checkable without a DB.
func specSuccessor(chart bd.Bead) bd.Successor {
	return bd.Successor{
		Kind:        contract.KindSpec,
		Container:   false,
		Title:       chart.Title,
		Description: placeholderSpecBody,
		DraftedBy:   chart.ID, // published with the Chart's close once the body is authored (Spec D6, FR 21)
		Context:     bd.ContextOf(chart),
		Repo:        bd.RepoStampOf(chart),
	}
}

// Seams over the git/forge/contexts/integrate legs reconcileChart and the
// chart-conflict arm drive, so the drained-Chart→Spec flow (land → spawn →
// speccing session → close) is testable with a fake harness and no live git.
// These alias the real package funcs (effortRefs wraps the git read bd.RefsAcross); the nami test swaps them — the same package-level var seam loop.go uses for worktreeRun.
var (
	landedBase = git.LandedBase
	// effortRefs is the git read of effort branches the drain check hands bd, a git
	// seam (not a bd one) so nami's tests run without a repo in the cwd.
	effortRefs = func() (*git.EffortSet, error) {
		refs, _, err := bd.RefsAcross()
		return refs, err
	}
	landedTip     = git.LandedTip
	branchHead    = git.Head
	isAncestor    = git.IsAncestor
	checkResolved = git.Repo.CheckResolved
	// checkReplayResolved and seedCommit are the replay chart-conflict's check and its
	// Remnant: trailer read, seams like checkResolved.
	checkReplayResolved = git.Repo.CheckReplayResolved
	// checkGateFailedResolved is the gate-failed chart-conflict's check: checkResolved with
	// assertion 3 relaxed to Markdown paths (ADR 0443). The handler runs no gate.
	checkGateFailedResolved = git.Repo.CheckGateFailedResolved
	seedCommit              = git.Repo.NewestByTrailerKey
	restoreResolved         = git.Repo.RestoreResolved
	integrate               = integrateVerb
	postLandClashes         = git.PostLandClashesAt
	commitEmpty             = git.IsEmptyCommit
	cutBranch               = git.CutBranch
	repoDirOf               = contexts.RepoDirOf
	forgeFindOpenMR         = forge.FindOpenMR
	forgeCloseMR            = forge.CloseMR
	fetchMainline           = git.Repo.FetchMainline
	probeBase               = git.Repo.ResolveProbeBase
	fetchPush               = func(r git.Repo) (string, error) { return r.FetchMainlineAt(git.LandStrategyPush) }
	chartPatchID            = git.ChartPatchID
	sequenceRules           = func(r git.Repo) ([]git.Rule, error) { return git.SequenceRules(r) }
	verifyRenumber          = git.Repo.VerifyRenumber
	approvedAtHead          = git.ApprovedAtHead
	forgeProject            = func(r git.Repo) (forge.Project, error) { return git.SameHostProject(r, git.Repo.ForgeProject) }
)

// childTreeOfID is the child tree <cwd>/<dir> of the repo = container id, "" when
// it names none (a no-context Workspace reads nothing about the Chart).
func childTreeOfID(id string) (git.Repo, error) {
	if contexts.RepoOfID(id, bd.Show) == "" {
		return "", nil
	}
	chart, err := bd.Show(id)
	if err != nil {
		return "", err
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return git.Repo(contexts.ChildTree(chart, cwd)), nil
}

// headIn is ref's tip in repo, the Workspace's (through branchHead) when repo is "".
func headIn(repo git.Repo, ref string) (string, error) {
	if repo == "" {
		return branchHead(ref)
	}
	return repo.Head(ref)
}

// integrateVerb runs `mugicrew integrate` in the cwd, the chart-conflict's effort
// tree, as its agent would (by: agent), and returns the verb's exit; one that
// never ran reads as transient. A child process, not session.Integrate: session's
// tests import nami.
func integrateVerb(out io.Writer) int {
	self, err := selfexe.Path()
	if err != nil {
		return 1
	}
	cmd := exec.Command(self, "integrate")
	cmd.Stdout, cmd.Stderr = out, out
	var exit *exec.ExitError
	if err := cmd.Run(); errors.As(err, &exit) {
		return exit.ExitCode()
	} else if err != nil {
		return 1
	}
	return 0
}

// reconcileChart is the drained-Chart handler (§8.4). It branches three ways on the
// drained Chart's body and label (ADR 0021/0022):
//
//   - body == the un-charted placeholder → return nil. The charting session hasn't
//     written the body (or spawned any defog children) yet, so there is nothing to
//     judge. A Draft Chart never reaches the loop (ADR 0059 §7); this guards a
//     published Chart whose session never wrote the body.
//   - charted but NOT chart:defogged → dispatch the promote-or-stamp judge, then
//     return. Thin dispatch-and-return: no post-dispatch re-read, no close. The
//     agent mutates the graph itself (PROMOTE spawns defog children, STAMP asserts
//     the label, ESCALATE spawns one grilling child) — the stamp-or-spawn IS the
//     state change, so there is nothing for the handler to verify after (ADR 0021).
//     Deliberately unlike the defogged branch below, whose close is gated on the
//     Spec body being authored and so must re-read.
//   - chart:defogged → spawn the Landing; once landed: spawn Spec + speccing session + gated close, below.
//
// The chart:defogged branch below lands only with no open children, and each leg is
// idempotent — git-native re-land is a no-op returning the SHA,
// SpawnSuccessorIfAbsent makes a re-run spawn a no-op, the placeholder-body check
// skips a second speccing session, and the open() guard a double close — so exactly
// one Spec is ever emitted and a post-crash roll-forward re-derives the landed base
// without a second commit. Landing runs before spawn so it stamps the "Chart: <id>"
// trailer Zoro re-derives via LandedBase.
//
// The speccing session (speccingPrompt) authors the Spec body via `bd update`;
// reconcileChart re-reads the Spec afterward and closes the Chart only when the
// body no longer equals the placeholder. The Spec is a Draft by the Chart, and the
// close is handed to the publish, so the Spec and the Chart's close become visible
// in one batch (ADR 0059, Spec D6). A session failure or a no-write fails the
// effort, whose tail deletes the Draft Spec; the Chart stays open and the loop
// re-dispatches — the close is gated on the artifact existing, not on the session
// merely having run.
//
// The Chart never lands (ADR 0145): drained and stamped, it spawns a Landing pinned
// at the chart/<id> head and returns; Jinbe's Landing lands it, or files the
// chart-conflict member (ADR 0011, ADR 0030) and closes obsolete. The post-land
// steps run only once the "Chart: <id>" trailer is on mainline, after any
// still-open Landing is closed landed: <sha>.
//
// It runs under the dispatched Chart's claim: every spawn and body write it makes (the Spec,
// the Landings, the Approvals, the renumber Checkpoint and its Build) is serialized by
// bd.UnderClaim(<the Chart>); the foreign-land hold Errand (through bd.HoldForeign), the
// stale-pin offshoot Signal and the Rate limited: marker take the land lock instead
// (ADR 0429, ADR 0450). A hand-run `mugicrew reconcile <chart>` holds no claim
// and is outside that contract (ADR 0423 (mugicrew-hand-run-verbs-and-the-initiative-
// ref-race…) §1); the code is unchanged for it.
func reconcileChart(ctx contract.Ctx, chart bd.Bead) error {
	if chart.Description == contract.ChartPlaceholderBody {
		return nil // un-charted gate: nothing to judge until the charting session writes the body (ADR 0021)
	}
	if !chart.HasLabel(contract.LabelDefogged) {
		// Drained but not stamped: dispatch the promote-or-stamp judge anchored to the
		// Chart and return. The agent stamps chart:defogged or spawns fog children
		// itself; the handler stays thin (no re-read, no close — ADR 0021). The Chart
		// stays open, so dispatch releases the caller's claim (ADR 0034) and the next
		// tick re-dispatches into the land branch (after STAMP) or a re-drain-check.
		inv, err := contract.NewInvocation(chart.ID, contexts.Focus(promoteOrStampPrompt(chart.ID), chart))
		if err != nil {
			return err
		}
		_, err = ctx.Harness().Run(ctx, inv)
		return err
	}
	open, err := openChildren(chart.ID)
	if err != nil {
		return err
	}
	if open > 0 {
		return nil // still draining; the loop pre-checks, but reconcile is self-contained
	}
	// The Chart never lands (ADR 0145): Jinbe's Landing does. The trailer on mainline
	// is the landed fact; until then a drained, stamped Chart only spawns its Landing.
	landings, err := bd.LandingsOf(chart.ID)
	if err != nil {
		return err
	}
	// An Anchor: pin on the Chart is the landed fact for a Chart that landed with
	// nothing ahead (ADR 0358); else the trailer on mainline.
	pinSha, pinned := git.ParseAnchor(chart.Description)
	sha, landed := pinSha, pinned
	if !pinned {
		var err error
		if sha, landed, err = contexts.Landed(chart, chartTrailer(chart.ID), landedBase); err != nil {
			if foreign := (*git.ForeignLanding)(nil); errors.As(err, &foreign) {
				return bd.HoldForeign(chart, foreign) // the hold exists even with no Landing (ADR 0187 §3)
			}
			return err
		}
	}
	if landed {
		name, err := git.LandStrategyName()
		if err != nil {
			return err
		}
		if name == git.LandStrategyGitlab && !pinned { // before the Landing closes (Spec FR 20); a pin-landed Chart added no commit to flag or renumber
			l, hasLanding := bd.NewestLanding(landings)
			evBead := chart // the event bead, as Jinbe's: the Landing, else the Chart
			r, dir := repoDirOf(chart)
			var nested []any // a nested Landing's attrs, as Jinbe's legs (Spec FR 30)
			if r != "" {
				nested = contexts.NestedAttrs(chart, r, dir)
			}
			if hasLanding {
				evBead = l
				// the late re-run of Jinbe's filer: a nested Chart keeps its stale-pin Signal (ADR 0434)
				if r != "" {
					if err := FlagStalePin(l, chart, chartBranch(chart.ID), sha,
						func(sha string) (string, bool) { return contexts.LandedTip(chart, sha, landedTip) },
						func(ref string) (string, error) { return contexts.Head(chart, ref, branchHead) },
						contexts.AncestorIn(contexts.RepoOf(chart), isAncestor),
						func(origin, title, body string) (string, bool, error) {
							return bd.SpawnOffshootSignalLocked(origin, title, body)
						}); err != nil {
						return err
					}
				}
			}
			err := closeLandedMR(evBead, chart.ID, r, nested) // before any bead closes, so a failure retries
			if herr := holdRateLimited(evBead, err, nested); err != nil {
				// a held 429 returns nil before anything closes; the next tick retries (ADR 0185 §8)
				return herr
			}
			if hasLanding && l.Open() { // CloseLandings below closes it; logged after the MR close so a retry doesn't re-log it
				eventlog.RecordLandOutcome(l, eventlog.LandLanded, git.RecordedMR(l.Description), append([]any{"sha", sha}, nested...)...)
			}
			if bd.RepoStampOf(chart) == "" { // a nested container skips the post-land renumber (out of scope: no child-scoped clash read)
				if err := mintRenumber(chart, sha); err != nil {
					return err
				}
			}
			if r == "" { // after the mint, so the Renumber exists before the Remnant can be taken (ADR 0408 point 1)
				if err := fileChartRemnant(chart, sha, l, hasLanding); err != nil {
					return err
				}
			}
		}
		if err := bd.CloseLandings(landings, sha, bd.Close); err != nil {
			return err
		}
		// A Remnant filed (or found) open this pass holds the Chart: the human's drop,
		// offshoot or respin decision comes before the Spec (ADR 0434 point 1); the next
		// tick's drained check keeps it.
		if rem, ok, err := bd.RemnantOf(chart.ID); err != nil {
			return err
		} else if ok && rem.Open() {
			return nil
		}
	} else {
		for _, l := range landings {
			if l.Open() {
				return nil // its Landing is landing it
			}
		}
		if held, err := bd.OpenBlockers(chart.ID); err != nil || len(held) > 0 {
			return err // any open blocker (a human's Errand, an offshoot Signal) freezes the Chart (ADR 0268)
		}
		return gateChart(chart)
	}
	succ := specSuccessor(chart)
	succ.Serializer = bd.UnderClaim(chart.ID) // the dispatched Chart's claim serializes the Spec spawn
	if succ.Parent, err = bd.InitiativeOf(chart); err != nil {
		return err
	}
	specID, _, err := bd.SpawnSuccessorIfAbsent(chart.ID, succ)
	if err != nil {
		return err
	}
	spec, err := bd.Show(specID)
	if err != nil {
		return err
	}
	if spec.Description == placeholderSpecBody {
		// Body not yet authored: run the speccing session over the Chart. It writes
		// the Spec body via `bd update` (speccing.md); on failure the Chart stays open.
		remnant, err := chartRemnantParagraph(chart)
		if err != nil {
			return err
		}
		inv, err := contract.NewInvocation(specID, contexts.Focus(speccingPromptWith(chart.ID, remnant), chart))
		if err != nil {
			return err
		}
		if _, err := ctx.Harness().Run(ctx, inv); err != nil {
			return err
		}
		if spec, err = bd.Show(specID); err != nil {
			return err
		}
	}
	if spec.Description == placeholderSpecBody {
		// A clean no-write must not publish a placeholder Spec for Zoro to slice: fail
		// the effort so its tail deletes the Draft and the loop re-dispatches (ADR 0059 §6).
		return fmt.Errorf("speccing session left Spec %s on its placeholder body", specID)
	}
	if chart.Open() {
		if err := carryOrdering(chart, specID); err != nil {
			return err
		}
		return bd.CloseOnPublish(ctx, chart.ID, bd.SpeccedReason+" "+specID, nil) // body authored: the Chart's terminal artifact exists, close it with the Spec's publish
	}
	return nil
}

// chartApprovalBody is the body of a Chart's Approval: the sentence, then the Commit:
// pin and the Patch-id: pin each on its own line.
func chartApprovalBody(head, patchID string) string {
	return "Approval of the defogged Chart at the pinned commit.\n" + git.CommitPin(head) + "\n" + git.PatchIDPin(patchID)
}

// gateChart is reconcileChart's land gate for a drained, stamped, unlanded Chart with
// no open Landing and no open blocker: the Landing directly when nothing is ahead of
// mainline (ADR 0358), the Landing caused by an approved Approval pinned at the head,
// else an Approval at the head (any off-head open one obsoleted first). No Usopp
// Review sits before it: defog and the Approval are the Chart's review.
func gateChart(chart bd.Bead) error {
	name, err := git.LandStrategyName()
	if err != nil {
		return err
	}
	repo, _ := repoDirOf(chart)
	var mainline string
	if name == git.LandStrategyGitlab {
		mainline, err = fetchMainline(repo)
	} else if name == git.LandStrategyPush { // the remote's truth, helper-free
		mainline, err = fetchPush(repo)
	} else {
		mainline, err = probeBase(repo)
	}
	if err != nil {
		return err
	}
	branch := chartBranch(chart.ID)
	claim := bd.UnderClaim(chart.ID) // the dispatched Chart's claim serializes every spawn below
	head, err := contexts.Head(chart, "refs/heads/"+branch, branchHead)
	if err != nil {
		return err
	}
	if contexts.AncestorIn(repo, isAncestor)(head, mainline) {
		_, _, err = bd.SpawnChildIfAbsent(chart.ID, bd.Successor{
			Serializer:  claim,
			Kind:        contract.KindLanding,
			Title:       chart.Title,
			Description: git.CommitPin(head),
		})
		return err
	}
	closed, err := bd.ClosedChildrenOfKindBeads(chart.ID, contract.KindApproval)
	if err != nil {
		return err
	}
	if a := contexts.ApprovedAtHead(chart, closed, approvedAtHead, branch); a != nil {
		pin, _ := git.ParseCommit(a.Description)
		_, _, err = bd.SpawnChildIfAbsent(chart.ID, bd.Successor{
			Serializer:  claim,
			Kind:        contract.KindLanding,
			Title:       chart.Title,
			Description: git.CommitPin(pin),
			CausedBy:    a.ID,
		})
		return err
	}
	open, err := bd.OpenChildrenOfKindBeads(chart.ID, contract.KindApproval)
	if err != nil {
		return err
	}
	var atHead *bd.Bead
	for i, a := range open {
		if got, ok := git.ParseCommit(a.Description); !ok || got != head {
			if err := bd.Close(a.ID, bd.ApprovalObsoletedReason); err != nil {
				return err
			}
		} else {
			atHead = &open[i]
		}
	}
	id, err := chartPatchID(repo, mainline, head)
	if err != nil {
		return err
	}
	if id == "" { // commits that cancel out: the net diff is empty, so nothing lands to approve
		_, _, err = bd.SpawnChildIfAbsent(chart.ID, bd.Successor{
			Serializer:  claim,
			Kind:        contract.KindLanding,
			Title:       chart.Title,
			Description: git.CommitPin(head),
		})
		return err
	}
	body := chartApprovalBody(head, id)
	if atHead != nil && bd.IsCarriedApproval(atHead.Description) { // a carry whose close a crash cut short: finish it
		return bd.Close(atHead.ID, bd.ApprovedReason)
	}
	// An Approval session already open at the head means the check ran for this head.
	if old, ok := bd.NewestApproved(closed); ok && atHead == nil {
		carried, note, err := carryRenumber(repo, mainline, head, id, old)
		if err != nil {
			return err
		}
		if carried != "" {
			newID, _, err := bd.SpawnChildIfAbsent(chart.ID, bd.Successor{
				Serializer: claim,
				Kind:       contract.KindApproval, Title: chart.Title, Description: carried, CausedBy: old.ID,
			})
			if err != nil {
				return err
			}
			return bd.Close(newID, bd.ApprovedReason)
		}
		body += "\n\n" + note
	}
	_, _, err = bd.SpawnChildIfAbsent(chart.ID, bd.Successor{
		Serializer:  claim,
		Kind:        contract.KindApproval,
		Title:       chart.Title,
		Description: body,
	})
	return err
}

// carryRenumber asks the renumber-only verifier (ADR 0397) whether head is old's pinned
// squash replayed modulo a renumber. An accept returns the carried Approval's body; a
// reject returns "" and the one-line not-carried note for the fallback Approval (ADR
// 0398 §5). A git error, or an old Approval with no readable pin, is an error: nothing is
// spawned and the next tick retries.
func carryRenumber(repo git.Repo, mainline, head, patchID string, old bd.Bead) (body, note string, err error) {
	pin, ok := git.ParseCommit(old.Description)
	if !ok {
		return "", "", fmt.Errorf("approved Approval %s has no readable Commit: pin", old.ID)
	}
	rules, err := sequenceRules(repo)
	if err != nil {
		return "", "", err
	}
	v, err := verifyRenumber(repo, rules, pin, head, mainline)
	if err != nil {
		return "", "", err
	}
	if !v.Accept {
		return "", bd.NotCarriedNote(v.Point, v.File), nil
	}
	renames := make([]bd.Rename, len(v.Renames))
	for i, r := range v.Renames {
		renames[i] = bd.Rename{Path: r.Path, Old: r.Old, New: r.New}
	}
	return bd.CarriedApprovalBody(old.Title, head, patchID, pin, renames), "", nil
}

// mintRenumber files the renumber Checkpoint when the landed Chart is the later side
// of an ADR-number clash (ADR 0225); before the Landings close and the Spec spawns,
// so an error leaves the Chart open and the re-run files no duplicate. Nami only
// calls the mint: the Checkpoint routes to Jinbe from then on.
func mintRenumber(chart bd.Bead, sha string) error {
	claim := bd.UnderClaim(chart.ID)
	merge, err := mergeBehindEmptyLand(chart, sha)
	if err != nil {
		return err
	}
	clashes, err := postLandClashes(sha, merge)
	if err != nil {
		return err
	}
	_, err = MintRenumber(chart, sha, clashes, RenumberSeams{
		SpawnSuccessor: UnderClaim(claim, bd.SpawnSuccessorIfAbsent),
		CutBranch:      cutBranch, BuildChildren: bd.BuildChildren,
		SpawnBuild:   UnderClaim(claim, bd.SpawnChildIfAbsent),
		InitiativeOf: bd.InitiativeOf, SubtreeIDs: bd.SubtreeIDs, CausedBy: bd.CausedBy,
	})
	return err
}

// UnderClaim wraps a successor spawn so every spawn it makes is serialized by claim;
// Jinbe binds the renumber seams through it so the container's claim serializes them too.
func UnderClaim(claim bd.Serializer, spawn func(string, bd.Successor) (string, bool, error)) func(string, bd.Successor) (string, bool, error) {
	return func(id string, s bd.Successor) (string, bool, error) {
		s.Serializer = claim
		return spawn(id, s)
	}
}

// mergeBehindEmptyLand is the MR merge sha post-land clash detection diffs when sha, the
// landed commit, is an empty trailer commit (a human stamped the trailer the merge
// dropped), else "". When the empty land has no recorded merge sha it logs one warning
// and returns "": detection runs as for any land and never holds the Chart open.
func mergeBehindEmptyLand(chart bd.Bead, sha string) (string, error) {
	empty, err := commitEmpty(sha)
	if err != nil || !empty {
		return "", err
	}
	merge, why, err := bd.MergeShaOf(chart.ID)
	if err != nil {
		return "", err
	}
	if merge == "" {
		slog.Warn("land.merge_sha_missing", append(eventlog.BeadAttrs(chart), "sha", sha, "why", why)...)
	}
	return merge, nil
}

// The chart-conflict variants name which leg the resolve session runs (ADR 0030
// §3): a textual rebase conflict, or an added numbered file whose number mainline
// already holds in its own sequence (ADR 0219).
const (
	ConflictRebase      = "rebase-conflict"
	ConflictNumberClash = "number-clash"
	// ConflictRequested is a human-filed rebase onto the pinned base (ADR 0262): no
	// failed land stands behind it, and a clean rebase is a complete result.
	ConflictRequested = "requested"
	// ConflictReplay is a respin's conflicting seed replay (Spec mc-d8xi1 D6): Base: is
	// the mainline the respin was cut at, Tip: the stranded branch's old head, and
	// Replay-from: the range start. It rebases nothing; Franky (a Checkpoint's, a
	// conflict) or Nami (a Chart's, a chart-conflict) three-way merges the range and
	// integrates the result as the respin's seed commit.
	ConflictReplay = "replay"
	// ConflictSweep is a respin Chart's last member after a Renumber Checkpoint landed
	// moves (ADR 0408 §4): no rebase and no history rewrite, a sweep of the references
	// to the moved numbers that the Chart's own files and beads still carry.
	ConflictSweep = bd.ConflictSweepVariant
	// ConflictGateFailed is a Chart Landing's failed land gate (ADR 0443): the composed
	// commit failed the Workspace's gate, so the land was refused. Base: and Tip: pin the
	// attempt; Nami resolves it by editing docs until the gate passes.
	ConflictGateFailed = "gate-failed"
)

// GateFailedChartConflictTitle is the title of a Chart's gate-failed chart-conflict.
func GateFailedChartConflictTitle(chartTitle string) string {
	return chartTitle + " fails the land gate"
}

// GateFailedChartConflictBody is the body of a Chart Landing's gate-failed chart-conflict
// (ADR 0443 (mugicrew-a-chart-s-local-land-is-gated…)): the branch, the Base: and Tip: pins
// the gate saw, variant: gate-failed and the gate's rendered evidence (Exit:/Drv:, log, Repro:), in the line format the pin
// parsers and BodyVariant read. Pure.
func GateFailedChartConflictBody(chartID, base, tip, evidence string) string {
	return `Chart-land gate failure (ADR 0443 (mugicrew-a-chart-s-local-land-is-gated…)). The composed squash of this Chart failed the land gate, so it did not land. It is resolved AFK by editing docs only until the gate passes; closing it re-drains the Chart and reconcileChart re-lands it.

branch: ` + chartBranch(chartID) + "\n" + git.BasePin(base) + "\n" + git.TipPin(tip) + "\nvariant: " + ConflictGateFailed + "\n" + evidence
}

// ChartConflictBody is the payload the chart-conflict bead carries for its
// resolve session (ADR 0011 §1, ADR 0030 §3): the branch, the mainline base SHA
// (git.BasePin), the Chart tip the failed land saw (git.TipPin), the variant, and
// (number-clash) the colliding numbered files, each with its template. Pure, so the payload is checkable
// without git or bd. Exported: Jinbe's Chart-parent Landing files the same bead.
func ChartConflictBody(chartID, base, tip, variant string, clashes []string) string {
	intro := "Chart-land conflict"
	if len(clashes) > 0 {
		intro = "Chart-land numbered-file clash"
	}
	intro += ` (ADR 0011 (mugicrew-chart-conflict-policy), ADR 0219 (mugicrew-the-adr…)). It is resolved AFK; closing it
re-drains the Chart and reconcileChart re-lands it.`
	if variant == ConflictRequested {
		intro = "Requested rebase (ADR 0262 (mugicrew-a-requested-rebase-is-a-human-filed-conflict-variant…)): a human asked for this Chart to be rebased onto mainline;\nit is not a land conflict. It is resolved AFK; closing it re-drains the Chart."
	}
	body := fmt.Sprintf(`%s

branch: %s
%s
%s
variant: %s`, intro, chartBranch(chartID), git.BasePin(base), git.TipPin(tip), variant)
	if len(clashes) > 0 {
		body += "\nclashes:\n- " + strings.Join(clashes, "\n- ")
	}
	return body
}

// RequestedChartTitle and RequestedCheckpointTitle are the titles of a requested
// rebase's bead (ADR 0262).
func RequestedChartTitle(chartTitle string) string { return chartTitle + " rebases onto main" }
func RequestedCheckpointTitle(cpID string) string  { return "Checkpoint " + cpID + " rebases onto main" }

// RequestedCheckpointBody is the body of a Checkpoint's requested-rebase Conflict:
// the same Base:/Tip: pins as a land conflict, variant: requested. Pure.
func RequestedCheckpointBody(cpID, base, tip string) string {
	return "requested rebase: Franky rebases checkpoint/" + cpID + " onto the pinned base, then this bead closes\n" +
		git.BasePin(base) + "\n" + git.TipPin(tip) + "\nvariant: " + ConflictRequested
}

// ReplayConflictTitle is the title of a respin's replay Conflict.
func ReplayConflictTitle(landedTitle string) string {
	return "Replay of stranded work of " + landedTitle
}

// ReplayRange is what a respin replays and where onto: the stranded range Tip..Head
// (the landed squash's Tip: and the old branch head) onto Mainline.
type ReplayRange struct{ Mainline, Tip, Head string }

// ReplayConflictBody is the body of a Checkpoint respin's replay Conflict: the pins
// (Base: mainline, Tip: old head), the Replay-from: range start, and the seed
// commit's subject and trailers Franky stamps on its one commit. Pure.
func ReplayConflictBody(remnantID, landedTitle string, r ReplayRange) string {
	return replayBody("Franky", remnantID, landedTitle, r)
}

// ReplayChartConflictBody is the body of a Chart respin's replay chart-conflict: the
// same body worded for Nami, with the respin Chart's branch: line. Pure.
func ReplayChartConflictBody(remnantID, landedTitle, respinID string, r ReplayRange) string {
	return "branch: " + chartBranch(respinID) + "\n" + replayBody("Nami", remnantID, landedTitle, r)
}

// SweepChartConflictTitle is the title of a respin Chart's sweep chart-conflict.
func SweepChartConflictTitle(moves []string) string {
	return "Sweep references to renumbered " + strings.Join(moves, ", ")
}

// SweepChartConflictBody is the body of a respin Chart's sweep chart-conflict: the
// pins (Base: the cut mainline, Tip: the Chart's head when filed), crew doc
// sequence-renumber.md step 5 over each move, scoped to the respin Chart's branch and
// its own beads. Pure.
func SweepChartConflictBody(chartID, base, tip string, moves []string) string {
	var b strings.Builder
	b.WriteString("variant: " + ConflictSweep + "\n")
	b.WriteString("branch: " + chartBranch(chartID) + "\n" + git.BasePin(base) + "\n" + git.TipPin(tip) + "\n")
	b.WriteString("A Renumber Checkpoint landed these moves on mainline, and the respin Chart's replayed and new work may still cite the old numbers. " +
		"Read crew doc sequence-renumber.md and do step 5 (sweep stale references to each moved number) for each move:\n\n")
	for _, m := range moves {
		b.WriteString("Move: " + m + "\n")
	}
	b.WriteString("\nFile sweep: the files this branch changed (git diff --name-only <base> HEAD).\n")
	b.WriteString("Bead sweep: Chart " + chartID + ", its defog beads and its member beads (bd children " + chartID + "); no other bead.\n")
	return b.String()
}

func replayBody(resolver, remnantID, landedTitle string, r ReplayRange) string {
	return "variant: " + ConflictReplay + "\n" +
		"replay conflict: stranded work of " + landedTitle + " did not replay cleanly onto mainline; " + resolver + " resolves it into the respin's seed commit\n" +
		git.BasePin(r.Mainline) + "\n" + git.TipPin(r.Head) + "\nReplay-from: " + r.Tip + "\n" +
		"Seed-subject: " + ReplaySeedSubject(landedTitle) + "\n" +
		seedTrailerLines(r, remnantID)
}

func seedTrailerLines(r ReplayRange, remnantID string) string {
	var lines []string
	for _, t := range ReplaySeedTrailers(r, remnantID) {
		lines = append(lines, "Seed-trailer: "+t)
	}
	return strings.Join(lines, "\n")
}

// ReplaySeedTrailers are the trailers of a respin's seed commit, clean or resolved:
// the replayed range and the Remnant. The Remnant: key marks the seed (SeedTrailerKey);
// Replayed: is also stamped on effort commits by Integrate's replay.
func ReplaySeedTrailers(r ReplayRange, remnantID string) []string {
	return []string{"Replayed: " + r.Tip + ".." + r.Head, SeedTrailerKey + ": " + remnantID}
}

// SeedTrailerKey is the trailer key only a respin's seed commit carries.
const SeedTrailerKey = "Remnant"

// ReplaySeedSubject is the subject of a respin's seed commit, clean or resolved.
func ReplaySeedSubject(landedTitle string) string { return "replay: stranded work of " + landedTitle }

// BodyVariant reads a conflict body's "variant:" line; a body without one (a
// Checkpoint land conflict) is "".
func BodyVariant(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "variant:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// chartConflictPins reads a chart-conflict body's base and tip pins for the AFK
// arm (Spec FR 36–38, D4). Base comes from git.ParseBase, falling back to the
// lowercase "base:" line beads filed before the Tip: change carry; no readable
// base is an error, never a guess. No Tip: (a legacy bead) is an empty tip and a
// logged warning: the post-resolve check skips its check 3.
func chartConflictPins(b bd.Bead) (base, tip string, err error) {
	base, _ = git.ParseBase(b.Description)
	if base == "" {
		base = legacyBase(b.Description)
	}
	if base == "" {
		return "", "", fmt.Errorf("chart-conflict %s: body has no readable base pin", b.ID)
	}
	if tip, _ = git.ParseTip(b.Description); tip == "" {
		slog.Warn("chart_conflict.no_tip", append(eventlog.BeadAttrs(b), "skip", "post-resolve check 3")...)
	}
	return base, tip, nil
}

// checkChartConflict is the post-resolve check of a chart-conflict. A replay one first
// needs the seed's Remnant: trailer on a commit past Base: (an empty cut, or an agent
// that committed nothing, is not a resolve) and anchors the stray-path check on the
// stranded range Replay-from..Tip.
func checkChartConflict(repo git.Repo, b bd.Bead, base, tip, start string) error {
	switch BodyVariant(b.Description) {
	case ConflictSweep:
		// the Chart's head has moved since the pin as its members integrated: the sweep
		// may edit any path the Chart held when this session began
		return checkResolved(repo, base, start)
	case ConflictGateFailed:
		return checkGateFailedResolved(repo, base, tip)
	case ConflictReplay:
	default:
		return checkResolved(repo, base, tip)
	}
	seed, err := seedCommit(repo, base+"..HEAD", SeedTrailerKey)
	if err != nil {
		return err
	}
	if seed == "" {
		return &git.ResolveCheckFailed{Assertion: 1, Reason: "no seed commit carrying the " + SeedTrailerKey + ": trailer on top of " + base}
	}
	from := ""
	for _, line := range strings.Split(b.Description, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "Replay-from:"); ok {
			from = strings.TrimSpace(v)
		}
	}
	if from == "" {
		return fmt.Errorf("chart-conflict %s: replay body has no Replay-from: line", b.ID)
	}
	return checkReplayResolved(repo, base, tip, from)
}

// legacyBase greps the pre-Tip: body's lowercase "base: <sha>" line.
func legacyBase(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "base:"); ok {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// The Forge 429 dedup marker: a body line of the bead the event names, so "logged once"
// holds across ticks' fresh processes (ADR 0185 §8, graph state per ADR 0033).
const (
	rateLimitedPrefix = "Rate limited: "
	rateLimitedLine   = "Rate limited: logged"
)

// holdRateLimited returns err unless it is a Forge 429, which it logs once per bead and
// swallows so the bead stays open and the next tick retries. The first 429 sets the
// bead's Rate limited: line; the first outcome that isn't one drops it. Jinbe's twin
// cannot be shared (Jinbe imports Nami).
func holdRateLimited(b bd.Bead, err error, nested []any) error {
	logged := bd.HasBodyLine(b.Description, rateLimitedLine)
	if !errors.Is(err, forge.ErrRateLimited) {
		if logged {
			writeMarker(b, func(body string) string { return bd.RemoveBodyLine(body, rateLimitedPrefix) })
		}
		return err
	}
	if logged {
		return nil
	}
	attrs := append(eventlog.BeadAttrs(b), "mr", git.RecordedMR(b.Description))
	slog.Warn("land.rate_limited", append(attrs, nested...)...)
	writeMarker(b, func(body string) string { return bd.SetBodyLine(body, rateLimitedPrefix, rateLimitedLine) })
	return nil
}

// writeMarker applies edit to b's current body, not the tick-start copy, under the land
// lock: b is the Landing or the Chart, whose body is a multi-writer container body because
// Jinbe's Landing writes its Anchor: pin, so the Chart's claim does not serialize it. The
// lock is taken here, after the git and forge work has returned, and nami wraps it itself
// since it cannot import Jinbe (ADR 0429 (mugicrew-a-guard-or-body-two-held-claims-write-
// takes-the-land-lock) §2). A failed lock, read or write only warns: the next tick logs
// again and retries.
func writeMarker(b bd.Bead, edit func(body string) string) {
	err := bd.WithLandLock(func(land bd.Serializer) error {
		return bd.EditBodyUnder(b.ID, edit, land)
	})
	if err != nil {
		slog.Warn("land.dedup_write_failed", append(eventlog.BeadAttrs(b), "err", err)...)
	}
}

// closeLandedMR closes whatever MR is still open on a landed Chart's branch (the fetch/push
// race's orphan, ADR 0185 §6), on the Chart's own Forge project; the event rides the Landing
// when there is one. Jinbe does the same for a Checkpoint.
func closeLandedMR(evBead bd.Bead, chartID string, r git.Repo, nested []any) error {
	proj, err := forgeProject(r)
	if err != nil {
		return err
	}
	iid, err := forge.CloseOpenMR(proj, chartBranch(chartID), forgeFindOpenMR, forgeCloseMR)
	if err != nil || iid == 0 {
		return err
	}
	eventlog.RecordLandMRClosed(evBead, iid, "container landed", nested...)
	return nil
}

// fileChartRemnant is the late re-run of Jinbe's Remnant filer for a Workspace Chart the
// reconcile finds landed at an earlier pin with no open Landing to file it: one Remnant
// collecting what is left, and nothing when Jinbe already filed (a repeat call is idempotent).
func fileChartRemnant(chart bd.Bead, sha string, landing bd.Bead, hasLanding bool) error {
	return strand.File(chart, chartBranch(chart.ID), sha, landing, hasLanding, bd.UnderClaim(chart.ID), strand.FileSeams{
		LandedTip:  func(sha string) (string, bool) { return contexts.LandedTip(chart, sha, landedTip) },
		Head:       func(ref string) (string, error) { return contexts.Head(chart, ref, branchHead) },
		IsAncestor: contexts.AncestorIn(contexts.RepoOf(chart), isAncestor),
		Kept:       strand.KeptLiner(func(ref string) (string, error) { return branchHead(ref) }),
		IsHold:     func(string) bool { return false }, // a Chart writes no Errand: line
	})
}

// StalePinTitle is the title of the stranded-commits Signal FlagStalePin files for cp.
func StalePinTitle(cp bd.Bead) string {
	return cp.Title + ": commits after the landed Tip: are not on mainline"
}

// FlagStalePin files the offshoot Signal (discovered-from the Landing) for a landed
// squash whose Tip: is not the container branch's head (a stale pin merged after the
// branch advanced): the commits after the pin would otherwise be lost (Spec FR 20,
// ADR 0185 §6). A squash without a Tip: line, or a branch already gone, files nothing;
// any other head-read error is returned so the Landing stays open and retries. A
// landed Tip: that is not an ancestor of the head means the branch was rewritten after
// the pin, so tip..head would list every rebased commit as lost: the body points at
// git range-diff instead (Spec FR 39). Only a nested Chart or Checkpoint reaches it now: a
// Workspace Chart's strand is the Remnant's (ADR 0434).
func FlagStalePin(l, cp bd.Bead, branch, sha string, landedTip func(string) (string, bool),
	head func(string) (string, error), isAncestor func(a, b string) bool, signal func(origin, title, body string) (string, bool, error)) error {
	if cp.Kind == contract.KindChart { // a Chart with a Remnant, in any status, never earns this Signal (ADR 0434)
		if _, ok, err := bd.RemnantOf(cp.ID); err != nil || ok {
			return err
		}
	}
	tip, ok := landedTip(sha)
	if !ok {
		return nil
	}
	h, err := head("refs/heads/" + branch)
	if git.MissingRef(err) || (err == nil && h == tip) {
		return nil
	}
	if err != nil {
		return err
	}
	var body string
	if isAncestor(tip, h) {
		body = fmt.Sprintf("%s landed with Tip: %s, but branch %s has advanced to %s.\nLanded Tip: %s\nHead: %s\nRange: %s..%s\n"+
			"Fix: the commits in that range are not on mainline. Land them as new work.\n", cp.ID, tip, branch, h, tip, h, tip, h)
	} else {
		body = fmt.Sprintf("%s landed with Tip: %s, but branch %s was rewritten after the landed pin and is now at %s.\nLanded Tip: %s\nHead: %s\n"+
			"Fix: the commits not on mainline are those `git range-diff %s...%s` shows as new or changed. Land them as new work.\n", cp.ID, tip, branch, h, tip, h, tip, h)
	}
	_, _, err = signal(l.ID, StalePinTitle(cp), body)
	return err
}

// openChildren counts the Chart's open children with an explicit effort-ref set,
// so bd never falls back to its own live git read.
func openChildren(id string) (int, error) {
	efforts, err := effortRefs()
	if err != nil {
		return 0, err
	}
	return bd.OpenChildren(id, efforts)
}
