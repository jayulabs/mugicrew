package bd

// Reader is the read-only seam every polling read goes through (Spec mc-f1ym4 D4): the TUI's
// refresh tiers and the loop's tick. It is narrower than Core: no write, no read a poll never
// makes. bd-backed it is today's Core calls, unchanged in rows, order and cadence; a direct
// implementation slots in beside it.
type Reader interface {
	OpenSet() ([]Bead, error)
	OpenList() ([]Bead, error)
	InProgress() ([]Bead, error)
	PausedList() ([]Bead, error)
	Ready() ([]Bead, error)
	// ListAll is every bead, closed included: the slow tier's wholesale read (s any / s closed).
	ListAll() ([]Bead, error)
	// Skeleton is the id-and-edge skeleton DefaultIDs derives the closed set from.
	Skeleton() (Skeleton, error)
	// ListByID hydrates ids in the list row shape; an id the graph lacks is absent.
	ListByID(ids []string) ([]Bead, error)
}

// BdReader is the bd-backed Reader: each method is the package function of the same name, so
// it follows whichever Core is installed.
func BdReader() Reader { return bdReader{} }

type bdReader struct{}

func (bdReader) OpenSet() ([]Bead, error)              { return OpenSet() }
func (bdReader) OpenList() ([]Bead, error)             { return OpenList() }
func (bdReader) InProgress() ([]Bead, error)           { return InProgress() }
func (bdReader) PausedList() ([]Bead, error)           { return PausedList() }
func (bdReader) Ready() ([]Bead, error)                { return Ready() }
func (bdReader) ListAll() ([]Bead, error)              { return ListAll() }
func (bdReader) Skeleton() (Skeleton, error)           { return core.Skeleton() }
func (bdReader) ListByID(ids []string) ([]Bead, error) { return ListByID(ids) }

// ParseListJSON maps a bd list-shaped JSON array to Beads, exactly as the bd-backed reads do:
// a direct read that builds the same JSON gets the same Bead shape, derived fields included.
func ParseListJSON(listJSON []byte) ([]Bead, error) { return parseBeads(listJSON) }

// VersionOutput is `bd version`'s output, for the direct path's pin check.
func VersionOutput() (string, error) { return runOnce("", "version") }
