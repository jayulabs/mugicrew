package bdtest

import (
	"fmt"

	"jayulabs.org/mugicrew/bd"
)

// FloorName is how the floor's write errors name the rig.
const FloorName = "bdtest floor"

// Floor is a Core that is not a graph: its reads answer empty and each write returns an
// error naming the rig. A package's TestMain installs it with bd.Use, so a test that seeds
// no graph never reaches the live Bead Graph and a write by a test that never asked for its
// graph fails that test. It takes no testing.TB and holds no state between tests.
func Floor() bd.Core { return floor{} }

// FloorAt is the floor answering GraphDir with the seeded graph dir for any root, so a test
// that wants the unseeded Floor's *NoGraphError and one that wants a graph dir share the rig.
func FloorAt(graphDir string) bd.Core { return floor{graphDir: graphDir} }

type floor struct{ graphDir string }

// GraphDir answers the seeded directory, or a *bd.NoGraphError when none was seeded.
func (f floor) GraphDir(root string) (string, error) {
	if f.graphDir == "" {
		return "", &bd.NoGraphError{Dir: root}
	}
	return f.graphDir, nil
}

func refuse(verb string) error {
	return fmt.Errorf("%s: %s refused: this test seeded no graph (bdtest.New)", FloorName, verb)
}

func (floor) Show(id string) (bd.Bead, error)                    { return bd.Bead{}, notFound(id) }
func (floor) List(bd.Query) ([]bd.Bead, error)                   { return nil, nil }
func (floor) Ready() ([]bd.Bead, error)                          { return nil, nil }
func (floor) Edges(string, bd.Dir, string) ([]bd.EdgeRow, error) { return nil, nil }
func (floor) Comments(string) ([]bd.Comment, error)              { return nil, nil }
func (floor) Skeleton() (bd.Skeleton, error)                     { return bd.Skeleton{}, nil }
func (floor) SearchClosed(string) ([]bd.Bead, error)             { return nil, nil }

func (floor) AddEdge(string, string, string) error                   { return refuse("AddEdge") }
func (floor) RemoveEdge(string, string) error                        { return refuse("RemoveEdge") }
func (floor) Supersede(string, string) error                         { return refuse("Supersede") }
func (floor) Create(bd.CreateSpec) (string, error)                   { return "", refuse("Create") }
func (floor) AddLabels(string, ...string) error                      { return refuse("AddLabels") }
func (floor) RemoveLabel([]string, string) error                     { return refuse("RemoveLabel") }
func (floor) Claim(string, bd.IfStatus) error                        { return refuse("Claim") }
func (floor) Unclaim(string, bd.IfAssignee) error                    { return refuse("Unclaim") }
func (floor) Reassign(string, bd.IfAssignee, bd.IfStatus) error      { return refuse("Reassign") }
func (floor) Close([]string, string, bool) error                     { return refuse("Close") }
func (floor) Undefer([]string) error                                 { return refuse("Undefer") }
func (floor) Reopen(string, bd.Serializer) error                     { return refuse("Reopen") }
func (floor) Delete([]string, bd.Serializer) error                   { return refuse("Delete") }
func (floor) AddComment(string, string) error                        { return refuse("AddComment") }
func (floor) AppendNotes(string, string) error                       { return refuse("AppendNotes") }
func (floor) SetField(string, bd.Field, string, bd.Serializer) error { return refuse("SetField") }
func (floor) SetFields(string, []bd.FieldValue, bd.Serializer) error { return refuse("SetFields") }
func (floor) UnsetMetadata(string, string, bd.Serializer) error      { return refuse("UnsetMetadata") }
func (floor) Batch([]bd.Op) error                                    { return refuse("Batch") }
