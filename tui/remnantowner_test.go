package tui

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
	"jayulabs.org/mugicrew/contract"
	"jayulabs.org/mugicrew/launch"
)

type namedCrew struct {
	fakeCrew
	name string
	ran  *string
}

func (c namedCrew) Launch(contract.Ctx, contract.Bead) (contract.LaunchCommand, error) {
	*c.ran = c.name
	return contract.AgentCommand{Argv: []string{c.name}}, nil
}

// A Remnant's owner follows its landed container: a Chart's is Nami's session, a
// Checkpoint's stays Zoro's (ADR 0434 point 2).
func TestLaunchForRemnantResolvesTheOwnerByLandedKind(t *testing.T) {
	bdtest.New(t,
		bd.Bead{ID: "ws-ch", Kind: contract.KindChart, Status: "open", Container: true},
		bd.Bead{ID: "ws-cp", Kind: contract.KindCheckpoint, Status: "closed", Container: true},
		bd.Bead{ID: "ws-rch", Kind: contract.KindRemnant, Status: "open", Parent: "ws-ch"},
		bd.Bead{ID: "ws-rcp", Kind: contract.KindRemnant, Status: "open", Related: []string{"ws-cp"}},
	)
	var ran string
	crew := map[string]contract.Crewmate{"nami": namedCrew{name: "nami", ran: &ran}, "zoro": namedCrew{name: "zoro", ran: &ran}}
	for id, want := range map[string]string{"ws-rch": "nami", "ws-rcp": "zoro"} {
		ran = ""
		if _, err := launch.CommandFor(launch.IO{}, nil, crew, bd.Bead{ID: id, Kind: contract.KindRemnant}); err != nil || ran != want {
			t.Errorf("%s ran %q (err %v), want %s", id, ran, err, want)
		}
	}
}
