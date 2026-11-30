package luffy

import (
	"fmt"
	"strings"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/git"
	"jayulabs.org/mugicrew/nami"
)

// The git read a respin's Packet inputs make, a seam so the render tests stay off git.
var (
	seedOf = func(container string) (string, error) {
		return git.Repo("").NewestByTrailerKey(git.BranchName(string(contract.KindCheckpoint), container), nami.SeedTrailerKey)
	}
	// chartSeedOf reads the seed off chart/<id>: a respin Chart has no checkpoint/ branch.
	chartSeedOf = func(chart string) (string, error) {
		return git.Repo("").NewestByTrailerKey(git.BranchName(string(contract.KindChart), chart), nami.SeedTrailerKey)
	}
)

// respinSection is the Packet inputs of a respin Checkpoint (ADR 0407 §5): its
// Landed-tip:, the seed commit and the re-filed members, with the instruction to apply
// approval-body.md's "A respin's Packet". "" for any other Checkpoint.
func respinSection(cp bd.Bead) (string, error) {
	// D10's edge: the Checkpoint is caused-by a kind:remnant.
	remID, ok, err := bd.CausedBy(cp.ID, contract.KindRemnant)
	if err != nil || !ok {
		return "", err
	}
	if cp.Kind == contract.KindChart {
		return respinChartSection(cp, remID)
	}
	tip := bd.ParseRemnantBody(cp.Description).LandedTip()
	if tip == "" {
		tip = "unknown"
	}
	seed, err := seedOf(cp.ID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(seed) == "" {
		seed = "none (no seed: nothing was replayed, or the replay conflicted; read the replay Conflict member's close if one exists)"
	}
	kids, err := bd.ListChildren(cp.ID)
	if err != nil {
		return "", err
	}
	var members []string
	for _, k := range kids {
		if k.Kind == contract.KindBuild || k.Kind == contract.KindCritique {
			members = append(members, fmt.Sprintf("  - %s (%s)", k.Title, k.Kind))
		}
	}
	return fmt.Sprintf("\n\nThis Checkpoint is a respin: its body starts \"Respin of\". Apply the \"A respin's Packet\" paragraph of crew doc approval-body.md to every section it names. Its inputs:\n\n- Landed-tip: %s\n- seed commit (tag its diff rows replayed): %s\n- re-filed members (tag their rows respin):\n%s", strings.TrimSpace(tip), strings.TrimSpace(seed), strings.Join(members, "\n")), nil
}

// withRespin appends the parent Checkpoint's respin section to the prompt.
func withRespin(prompt string, parent bd.Bead) (string, error) {
	sec, err := respinSection(parent)
	return prompt + sec, err
}

// respinChartSection is the Packet inputs of a respin Chart (ADR 0434 point 10): the
// landed Chart, sha and Landed-tip read off its Remnant, the seed read off chart/<id>,
// and the re-filed members, with the instruction to apply approval-body.md's "A respin
// Chart's Packet".
func respinChartSection(chart bd.Bead, remID string) (string, error) {
	rem, err := bd.Show(remID)
	if err != nil {
		return "", err
	}
	body := bd.ParseRemnantBody(rem.Description)
	landedTitle := body.LandedID()
	if landedTitle != "" {
		if l, err := bd.Show(landedTitle); err == nil && l.Title != "" {
			landedTitle = l.Title
		}
	}
	if landedTitle == "" {
		landedTitle = "unknown"
	}
	sha, tip := body.LandedSHA(), body.LandedTip()
	if sha == "" {
		sha = "unknown"
	}
	if tip == "" {
		tip = "unknown"
	}
	seed, err := chartSeedOf(chart.ID)
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(seed) == "" {
		seed = "none (no seed: nothing was replayed, or the replay conflicted; read the replay chart-conflict member's close if one exists)"
	}
	kids, err := bd.ListChildren(chart.ID)
	if err != nil {
		return "", err
	}
	var members, conflicts []string
	for _, k := range kids {
		switch k.Kind {
		case contract.KindGrilling, contract.KindResearch, contract.KindPrototype:
			members = append(members, fmt.Sprintf("  - %s (%s)", k.Title, k.Kind))
		case contract.KindChartConflict:
			conflicts = append(conflicts, fmt.Sprintf("  - %s (%s)", k.Title, k.Kind))
		}
	}
	return fmt.Sprintf("\n\nThis Chart is a respin Chart: its body's Notes line starts \"Respin of\". Apply the \"A respin Chart's Packet\" paragraph of crew doc approval-body.md to every section it names, on top of the Chart Packet. Its inputs:\n\n- landed Chart: %s\n- landed at: %s\n- Landed-tip: %s\n- Remnant: %s\n- seed commit on chart/%s (tag its rows and Decisions-so-far entries replayed): %s\n- re-filed members (tag their rows and entries respin):\n%s\n- chart-conflicts (replay and sweep; report their outcome):\n%s\n- Decisions-so-far entries on the landed Chart's own earlier Approvals are landed.",
		landedTitle, sha, tip, rem.Title, chart.ID, strings.TrimSpace(seed), strings.Join(members, "\n"), strings.Join(conflicts, "\n")), nil
}
