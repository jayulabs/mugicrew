package main

import (
	"testing"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/bd/bdtest"
)

// graphCore is the sealed floor with GraphDir under the test's control: it answers resolve for
// every root and records the roots it was asked about. It installs itself until the test ends.
type graphCore struct {
	bd.Core
	resolve func(root string) (string, error)
	asked   *[]string
}

func (g graphCore) GraphDir(root string) (string, error) {
	if g.asked != nil {
		*g.asked = append(*g.asked, root)
	}
	return g.resolve(root)
}

func useGraph(t *testing.T, asked *[]string, resolve func(root string) (string, error)) {
	t.Helper()
	t.Cleanup(bd.Use(graphCore{Core: bdtest.Floor(), resolve: resolve, asked: asked}))
}
