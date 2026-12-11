package tui

// X on a Build: the drop form and its plan preview (Spec mc-3cnhf.86 FR 27–29, 26). The
// form carries the CLI's inputs: a multi-select of the Spec's FRs (already-dropped ones
// not selectable), a "none, redundant Build" option exclusive with any FR, and a required
// why line. Enter plans the withdraw and opens the preview: the Builds closing, the
// Amendments, the Critiques closing and the released Builds, each of which toggles into
// the drop. Confirming runs the verb; refusals and the discard path are the withdraw
// dialog's.

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/withdraw"
)

var (
	keyToggle     = key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "toggle"))
	keyPlanBuild  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "plan"))
	keyBackToForm = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"))
	keyDropYes    = key.NewBinding(key.WithKeys("y", "enter"), key.WithHelp("y/enter", "withdraw"))
)

// buildForm is what the form reads of the Build's Checkpoint: the Spec's numbered FRs and
// which are already dropped (FR number to the dropping Build). No Spec (a Rollback
// successor, Renumber or Surgery Checkpoint) leaves FRs nil and SpecLess set.
type buildForm struct {
	FRs      []bd.FRItem
	Dropped  map[int]string
	SpecLess bool
}

// buildInput is the verb's inputs for one Build withdraw.
type buildInput struct {
	FRs  []int
	NoFR bool
	Why  string
	Also []string
}

// loadBuildForm reads the Spec of a Build's Checkpoint: its numbered FRs and the drops
// already on it. A Checkpoint with no Spec reads as SpecLess.
func loadBuildForm(checkpoint string) (buildForm, error) {
	spec, ok, err := bd.SlicedSpecOf(checkpoint)
	if err != nil || !ok {
		return buildForm{SpecLess: true}, err
	}
	sb, err := bd.Show(spec)
	if err != nil {
		return buildForm{}, err
	}
	cs, err := bd.Comments(spec)
	if err != nil {
		return buildForm{}, err
	}
	return buildForm{FRs: bd.SpecFRItems(sb.Description), Dropped: bd.DroppedFRs(cs)}, nil
}

// readBuildForm, planBuildWithdraw and runBuildWithdraw are the Build door's reads and
// act, vars so the tests stub them. The in-flight test is the CLI's.
var (
	readBuildForm     = loadBuildForm
	planBuildWithdraw = func(id string, in buildInput) (withdraw.Plan, error) {
		o, err := withdraw.LiveOpts(readSessions)
		if err != nil {
			return withdraw.Plan{}, err
		}
		o.FRs, o.NoFR, o.Why, o.Also = in.FRs, in.NoFR, in.Why, in.Also
		return withdraw.PlanOf(id, o)
	}
	runBuildWithdraw = func(id string, in buildInput, discard bool) (withdraw.Result, error) {
		o, err := withdraw.LiveOpts(readSessions)
		if err != nil {
			return withdraw.Result{}, err
		}
		o.FRs, o.NoFR, o.Why, o.Also, o.Discard = in.FRs, in.NoFR, in.Why, in.Also, discard
		return withdraw.Withdraw(id, o)
	}
)

// buildState is the Build dialog's own state. Its form page rows are the "none" option
// (row 0) then each FR; its preview page rows are the Builds toggled into the drop then the
// released Builds.
type buildState struct {
	form    buildForm
	picked  map[int]bool // FR numbers chosen
	none    bool         // the "none, redundant Build" option
	why     line
	whyOn   bool
	flash   string
	preview bool
	also    []string // released Builds toggled into the drop, in toggle order
	cur     int      // the preview's row cursor (the form's is the dialog's cur)
}

// input is the verb's inputs the form builds.
func (bs *buildState) input() buildInput {
	in := buildInput{NoFR: bs.none, Why: strings.TrimSpace(bs.why.text), Also: slices.Clone(bs.also)}
	for _, f := range bs.form.FRs {
		if bs.picked[f.N] {
			in.FRs = append(in.FRs, f.N)
		}
	}
	return in
}

// selectable is whether FR n may be picked: not dropped, unless by build itself (a re-run).
func (bs *buildState) selectable(build string, n int) bool {
	by := bs.form.Dropped[n]
	return by == "" || by == build
}

// clone is a copy safe to edit while the old one stays in the modal stack.
func (bs buildState) clone() *buildState {
	bs.picked = maps.Clone(bs.picked)
	bs.also = slices.Clone(bs.also)
	return &bs
}

// previewRows are the preview's toggleable Builds: those toggled into the drop, then the
// plan's released Builds.
func (bs *buildState) previewRows(p withdraw.Plan) []string {
	if len(p.Refusals) > 0 { // a barred plan: only the toggled Builds can come back out
		return slices.Clone(bs.also)
	}
	return append(slices.Clone(bs.also), p.BuildReleases...)
}

// isBuildTarget is X's drop form target: an unclosed, published Build.
func (g graphData) isBuildTarget(b *bd.Bead) bool {
	return b != nil && b.Kind == contract.KindBuild && bd.IsWithdrawable(*b, g.beads)
}

// buildOpen is X on a Build: read the Spec's FRs off the event loop and open the form.
func (m Model) buildOpen(b bd.Bead) (tea.Model, tea.Cmd) {
	id, cp := b.ID, b.Parent
	return m.startRead(id, "planning withdraw of", func() writeDoneMsg {
		f, err := readBuildForm(cp)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			switch {
			case err != nil:
				m.setStatus("withdraw: " + err.Error())
			case len(m.modals) > 0: // never stack on a dialog the human opened meanwhile
				m.setStatus(id + ": withdraw form ready; press X again")
			default:
				return m.push(m.buildDialog(id, newBuildState(f), withdraw.Plan{}, false, "")), nil
			}
			return m, nil
		}}
	})
}

func newBuildState(f buildForm) *buildState {
	return &buildState{form: f, picked: map[int]bool{}, none: f.SpecLess}
}

func (m Model) buildDialog(id string, bs *buildState, p withdraw.Plan, barred bool, warn string) dialog {
	d := m.xDialog(id, p, barred, warn)
	d.xs.build = bs
	return d
}

// buildRows is the form's row count: the none option and each FR.
func (bs *buildState) buildRows() int { return 1 + len(bs.form.FRs) }

// buildBindings are the hints: only the keys the dialog's state honours.
func (d dialog) buildBindings() []key.Binding {
	bs := d.xs.build
	switch {
	case !bs.preview && bs.whyOn:
		return []key.Binding{keyListFocus, keyCloseDialog}
	case !bs.preview:
		return []key.Binding{keyPlanBuild, keyToggle, keyWhyFocus, keyDown, keyUp, keyCloseDialog}
	case d.xs.barred:
		if len(bs.also) > 0 {
			return []key.Binding{keyBlocker, keyToggle, keyDown, keyUp, keyBackToForm}
		}
		return []key.Binding{keyBlocker, keyBackToForm}
	case d.xs.plan.Inventory.Loses():
		return []key.Binding{keyDiscardWork, keyToggle, keyDown, keyUp, keyBackToForm}
	}
	return []key.Binding{keyDropYes, keyToggle, keyDown, keyUp, keyBackToForm}
}

// buildKey is the Build dialog's keys.
func (m Model) buildKey(d dialog, k tea.KeyMsg) (tea.Model, tea.Cmd) {
	bs := d.xs.build.clone()
	d.xs.build = bs
	var cmd tea.Cmd
	if bs.preview {
		var done bool
		if m, d, cmd, done = m.buildPreviewKey(d, bs, k); done {
			return m, cmd
		}
	} else {
		var done bool
		if m, d, cmd, done = m.buildFormKey(d, bs, k); done {
			return m, cmd
		}
	}
	m.modals = slices.Clone(m.modals)
	m.modals[len(m.modals)-1] = d
	return m, cmd
}

// buildFormKey handles the form page. done means the key already moved the modal stack.
func (m Model) buildFormKey(d dialog, bs *buildState, k tea.KeyMsg) (Model, dialog, tea.Cmd, bool) {
	n := bs.buildRows()
	switch {
	case key.Matches(k, keyCancel):
		return m.pop(), d, nil, true
	case bs.whyOn:
		if key.Matches(k, keyListFocus) {
			bs.whyOn = false
		} else {
			bs.why, bs.flash = bs.why.apply(k), ""
		}
	case key.Matches(k, keyDown):
		d.cur, bs.flash = (d.cur+1)%n, ""
	case key.Matches(k, keyUp):
		d.cur, bs.flash = (d.cur+n-1)%n, ""
	case key.Matches(k, keyToggle):
		bs.flash = ""
		if d.cur == 0 {
			bs.none = !bs.none || bs.form.SpecLess
			if bs.none {
				clear(bs.picked)
			}
			break
		}
		f := bs.form.FRs[d.cur-1]
		switch {
		case !bs.selectable(d.id, f.N):
			bs.flash = fmt.Sprintf("FR %d is already dropped by %s.", f.N, m.titleOf(bs.form.Dropped[f.N]))
		default:
			bs.picked[f.N], bs.none = !bs.picked[f.N], false
		}
	case key.Matches(k, keyWhyFocus):
		bs.whyOn, bs.flash = true, ""
	case key.Matches(k, keyPlanBuild):
		in := bs.input()
		switch {
		case strings.TrimSpace(bs.why.text) == "":
			bs.flash = "Withdraw needs a why: press tab and say why the Build is dropped."
		case !bs.none && len(in.FRs) == 0:
			bs.flash = "Pick the FRs this Build drops, or none for a redundant Build."
		default:
			bs.flash = ""
			m.modals = slices.Clone(m.modals)
			m.modals[len(m.modals)-1] = d
			next, cmd := m.buildPlan(d.id, in, nil)
			return next.(Model), d, cmd, true
		}
	default:
		return m, d, nil, true
	}
	return m, d, nil, false
}

// buildPreviewKey handles the preview page.
func (m Model) buildPreviewKey(d dialog, bs *buildState, k tea.KeyMsg) (Model, dialog, tea.Cmd, bool) {
	rows := bs.previewRows(d.xs.plan)
	n := len(rows)
	loses := d.xs.plan.Inventory.Loses()
	switch {
	case key.Matches(k, keyCancel):
		bs.preview, bs.also, bs.flash = false, nil, ""
		d.xs.barred, d.xs.warn, d.xs.plan = false, "", withdraw.Plan{}
	case key.Matches(k, keyDown) && n > 0:
		bs.cur = (bs.cur + 1) % n
	case key.Matches(k, keyUp) && n > 0:
		bs.cur = (bs.cur + n - 1) % n
	case d.xs.barred && !(key.Matches(k, keyToggle) && n > 0):
		if key.Matches(k, keyBlocker) {
			if r := d.xs.plan.Refusals; len(r) > 0 && len(r[0].Beads) > 0 {
				next, cmd := m.pop().recentsJump(r[0].Beads[0])
				return next, d, cmd, true
			}
		}
		return m, d, nil, true
	case key.Matches(k, keyToggle) && n > 0:
		id := rows[bs.cur]
		also := slices.Clone(bs.also)
		if i := slices.Index(also, id); i >= 0 {
			also = slices.Delete(also, i, i+1)
		} else {
			also = append(also, id)
		}
		m.modals = slices.Clone(m.modals)
		m.modals[len(m.modals)-1] = d
		next, cmd := m.buildPlan(d.id, withAlso(bs.input(), also), also)
		return next.(Model), d, cmd, true
	case key.Matches(k, keyDropYes):
		if loses {
			d.xs.warn = "This discards work. Press D to discard it and withdraw."
			break
		}
		next, cmd := m.pop().confirmBuild(d.id, bs, false)
		return next, d, cmd, true
	case key.Matches(k, keyDiscardWork):
		if !loses {
			return m, d, nil, true
		}
		next, cmd := m.pop().confirmBuild(d.id, bs, true)
		return next, d, cmd, true
	default:
		return m, d, nil, true
	}
	return m, d, nil, false
}

func withAlso(in buildInput, also []string) buildInput {
	in.Also = also
	return in
}

// buildPlan plans the withdraw with in off the event loop and shows the preview on the
// open Build dialog. also is the Also set the plan was asked for. A plain error flashes
// on the dialog; the dialog stays where it was.
func (m Model) buildPlan(id string, in buildInput, also []string) (tea.Model, tea.Cmd) {
	return m.startRead(id, "planning withdraw of", func() writeDoneMsg {
		p, err := planBuildWithdraw(id, in)
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			top := len(m.modals) - 1
			if top < 0 || m.modals[top].id != id || m.modals[top].xs.build == nil {
				m.setStatus(id + ": withdraw plan ready; press X again")
				return m, nil
			}
			d := m.modals[top]
			bs := d.xs.build.clone()
			d.xs.build = bs
			if err != nil {
				bs.flash = err.Error()
			} else {
				bs.preview, bs.flash, bs.also = true, "", slices.Clone(also)
				bs.cur = min(bs.cur, max(len(bs.previewRows(p))-1, 0))
				d.xs.plan, d.xs.barred, d.xs.warn = p, len(p.Refusals) > 0, ""
			}
			m.modals = slices.Clone(m.modals)
			m.modals[top] = d
			return m, nil
		}}
	})
}

// confirmBuild runs the verb off the event loop. The verb re-reads the graph under its
// fence, so a refusal now reopens the preview barred with the fresh refusals.
func (m Model) confirmBuild(id string, bs *buildState, discard bool) (Model, tea.Cmd) {
	in := bs.input()
	return into(m.startAct(id, "withdrawing", func() writeDoneMsg {
		res, err := runBuildWithdraw(id, in, discard)
		var p withdraw.Plan
		var perr error
		if replans(err) {
			p, perr = planBuildWithdraw(id, in)
		}
		return writeDoneMsg{id, func(m Model) (tea.Model, tea.Cmd) {
			open := func(id string, p withdraw.Plan, barred bool, warn string) dialog {
				return m.buildDialog(id, bs, p, barred, warn)
			}
			return m.verbDone(withdraw.KindWithdraw, id, err, p, perr, m.buildSummary(id, res), open)
		}}
	}))
}

// buildSummary is the Result on the status line: the Builds closed, the Amendments,
// the Critiques and the released Builds, then the cleanup's outcome.
func (m Model) buildSummary(id string, res withdraw.Result) string {
	lead := "withdrawn " + id
	if n := len(res.Closed); n > 1 {
		lead += " · " + pluralN(n, "Build") + " closed"
	}
	if len(res.DroppedFRs) > 0 {
		var fs []string
		for _, n := range res.DroppedFRs {
			fs = append(fs, fmt.Sprint(n))
		}
		lead += " · " + pluralN(len(res.Amendments), "Amendment") + " (FR " + strings.Join(fs, ", ") + ")"
	}
	if len(res.Critiques) > 0 {
		lead += " · " + pluralN(len(res.Critiques), "Critique") + " closed: " + m.titles(res.Critiques)
	}
	if len(res.BuildReleases) > 0 {
		lead += " · released: " + m.titles(res.BuildReleases)
	}
	if len(res.ErrandReleases) > 0 {
		lead += " · released Errands (work dropped, left open): " + m.titles(res.ErrandReleases)
	}
	return resultSummary(lead, res)
}

// buildBox draws the form page or the preview page.
func (m Model) buildBox(d dialog) (string, []formField) {
	styleW := m.xWidth() - 2
	inner := styleW - 2
	bs, p := d.xs.build, d.xs.plan
	head := []string{brand.Render(d.title), ""}
	var body, tail []string
	hint, _ := hintLine(d.buildBindings(), styleW-2)
	if bs.preview {
		body = m.buildPreview(d, inner)
	} else {
		head = append(head, wrapLines("Pick the FRs this Build drops, or none if its FRs are covered elsewhere.", inner)...)
		head = append(head, "", m.buildWhyLine(bs, inner), "")
	}
	if d.xs.barred {
		head = append(head, m.refusedHead(p, withdraw.KindWithdraw, inner)...)
	}
	if bs.preview && !d.xs.barred && d.xs.warn != "" {
		for _, l := range wrapLines(d.xs.warn, inner) {
			tail = append(tail, warnSt.Render(l))
		}
	}
	if bs.flash != "" {
		for _, l := range wrapLines(bs.flash, inner) {
			tail = append(tail, warnSt.Render(l))
		}
	}
	tail = append(tail, "", hint)
	if !bs.preview {
		budget := max(m.h-2-len(head)-len(tail), 1)
		body = m.buildFormRows(d, inner, budget)
	}
	ls := append(append(head, body...), tail...)
	return refBox.Width(styleW).Render(lipgloss.JoinVertical(lipgloss.Left, ls...)), nil
}

func (m Model) buildWhyLine(bs *buildState, inner int) string {
	const label = "Why: "
	if !bs.whyOn {
		if bs.why.text == "" {
			return label + dimSt.Render("(tab to say why)")
		}
		return ansi.Truncate(label+bs.why.text, inner, "…")
	}
	return label + bs.why.render(max(inner-len(label), 3))
}

// buildFormRows draws the none option and the FRs, windowed to budget lines with a k/N counter.
func (m Model) buildFormRows(d dialog, inner, budget int) []string {
	bs := d.xs.build
	mark := func(on bool) string {
		if on {
			return "[x] "
		}
		return "[ ] "
	}
	rows := []string{mark(bs.none) + "none, redundant Build"}
	for _, f := range bs.form.FRs {
		label := fmt.Sprintf("FR %d  %s", f.N, f.Text)
		if by := bs.form.Dropped[f.N]; by != "" && !bs.selectable(d.id, f.N) {
			rows = append(rows, dimSt.Render(ansi.Truncate("    "+label+" (dropped by "+m.titleOf(by)+")", inner, "…")))
			continue
		}
		rows = append(rows, ansi.Truncate(mark(bs.picked[f.N])+label, inner, "…"))
	}
	if bs.form.SpecLess {
		rows = append(rows, dimSt.Render("This Checkpoint has no Spec to amend."))
	}
	shade := func(i int) {
		if !bs.whyOn && i == d.cur {
			rows[i] = shadeRow(ansi.Strip(rows[i]), inner, pickRow)
		}
	}
	if len(rows) <= budget {
		shade(min(d.cur, len(rows)-1))
		return rows
	}
	shade(d.cur)
	n := min(budget-1, len(rows))
	lo := followOffset(len(rows), max(n, 1), d.cur)
	out := slices.Clone(rows[lo:min(lo+max(n, 1), len(rows))])
	return append(out, dimSt.Render(fmt.Sprintf("%d/%d", d.cur+1, bs.buildRows())))
}

// buildPreview is page two: what the withdraw closes, writes and releases.
func (m Model) buildPreview(d dialog, inner int) []string {
	bs, p := d.xs.build, d.xs.plan
	dim := func(s string) string { return ifBarred(d.xs.barred, s) }
	var out []string
	out = append(out, wrapLines("Why: "+strings.TrimSpace(bs.why.text), inner)...)
	out = append(out, "")
	closing := p.Set
	out = append(out, dim(fmt.Sprintf("Closes %s as withdrawn:", pluralN(len(closing), "Build"))))
	for _, b := range closing {
		out = append(out, m.previewRow(d, ansi.Truncate("  "+kindTag(&b)+" "+b.Title, inner, "…"), slices.Index(bs.also, b.ID), inner))
	}
	out = append(out, "")
	if len(p.Amendments) == 0 {
		out = append(out, dim("Drops no FR: the Spec is not amended."))
	} else {
		out = append(out, dim(fmt.Sprintf("Writes %s to the Spec:", pluralN(len(p.Amendments), "Amendment"))))
		for _, a := range p.Amendments {
			for _, l := range wrapLines("  "+a, inner) {
				out = append(out, dim(l))
			}
		}
	}
	if len(p.Critiques) > 0 {
		out = append(out, "", dim(fmt.Sprintf("Closes %s as withdrawn:", pluralN(len(p.Critiques), "Critique"))))
		for _, id := range p.Critiques {
			out = append(out, dim(ansi.Truncate("  "+m.titleOf(id), inner, "…")))
		}
	}
	out = append(out, "", dim(fmt.Sprintf("Releases %s (space drops one too):", pluralN(len(p.BuildReleases), "Build"))))
	for i, id := range p.BuildReleases {
		out = append(out, m.previewRow(d, ansi.Truncate("  ⚑ "+m.titleOf(id), inner, "…"), len(bs.also)+i, inner))
	}
	if len(p.ErrandReleases) > 0 { // not toggleable: an Errand is withdrawn with its own withdraw
		out = append(out, "", dim(fmt.Sprintf("Releases %s, left open:", pluralN(len(p.ErrandReleases), "Errand"))))
		for _, id := range p.ErrandReleases {
			out = append(out, dim(ansi.Truncate("  ✎ "+m.titleOf(id), inner, "…")))
			out = append(out, dim("    its work is dropped: withdraw it too?"))
		}
	}
	if !d.xs.barred {
		out = append(out, "")
		out = append(out, wrapLines(xSummary(p.Inventory, p.Set), inner)...)
	}
	return out
}

// previewRow shades the row at the cursor; i < 0 is a row that is not toggleable (the
// target Build).
func (m Model) previewRow(d dialog, line string, i, inner int) string {
	switch {
	case i >= 0 && i == d.xs.build.cur && (!d.xs.barred || i < len(d.xs.build.also)):
		return shadeRow(ansi.Strip(line), inner, pickRow)
	case d.xs.barred:
		return dimSt.Render(ansi.Strip(line))
	}
	return line
}
