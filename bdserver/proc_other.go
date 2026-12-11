//go:build !linux && !darwin

package bdserver

func lockOwners(string) ([]int, error)  { return nil, ErrUnsupported }
func listeners(int) ([]Listener, error) { return nil, ErrUnsupported }
func procCwd(int) (string, error)       { return "", ErrUnsupported }
func procArgv(int) []string             { return nil }
func pidAlive(int) bool                 { return false }

// RewriteSupported is false off Linux: no verdict is Safe.
const RewriteSupported = false
