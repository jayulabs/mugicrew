package bdtest

import (
	"os"
	"path/filepath"
	"testing"

	"jayulabs.org/mugicrew/bd"
)

// TestFakeContract runs the contract suite against the fake; its leg always runs.
func TestFakeContract(t *testing.T) {
	var f *Fake
	Contract(t, func(t *testing.T) bd.Core { f = New(t); return f },
		func(t *testing.T, id, status, assignee string) {
			f.Mutate(id, func(b *bd.Bead) { b.Status, b.Assignee = status, assignee })
		},
		func(t *testing.T) (string, string, string) {
			root, outside := t.TempDir(), t.TempDir()
			graph := filepath.Join(root, ".beads")
			if err := os.Mkdir(graph, 0o755); err != nil {
				t.Fatal(err)
			}
			f.SetGraphDir(graph)
			return root, outside, graph
		})
}
