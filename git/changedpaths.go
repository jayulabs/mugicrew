package git

import (
	"slices"
	"strings"
	"sync"
)

type pinChangedKey struct{ root, pin string }

// pinChangedPaths memoises PinChangedPaths per (repo root, pin) for the process's life: for a
// fixed pin the set is a pure function of it. Only successes are stored.
var pinChangedPaths sync.Map

// PinChangedPaths is every repo-root-relative path changed between merge-base(local
// mainline tip, pin) and pin: adds, modifies, deletes, and both sides of a rename
// (diff --name-status -M). The mainline tip is the local ref, as the land probe reads
// it: no fetch, no write. root "" is the cwd's repo. A result is cached per (root, pin)
// and never expires; an error is returned uncached, so the next call retries. The
// returned slice is sorted and shared: callers must not modify it.
func PinChangedPaths(root, pin string) ([]string, error) {
	key := pinChangedKey{root, pin}
	if v, ok := pinChangedPaths.Load(key); ok {
		return v.([]string), nil
	}
	r := Repo(root)
	base, err := r.MergeBase(r.mainline(), pin)
	if err != nil {
		return nil, err
	}
	out, err := r.run("diff", "--name-status", "-M", "-z", base, pin)
	if err != nil {
		return nil, err
	}
	// -z: status NUL path NUL, a rename or copy carrying two paths after its status
	f := strings.Split(out, "\x00")
	set := map[string]bool{}
	for i := 0; i < len(f); {
		s := f[i]
		if s == "" {
			i++
			continue
		}
		n := 1
		if s[0] == 'R' || s[0] == 'C' {
			n = 2
		}
		for _, p := range f[min(i+1, len(f)):min(i+1+n, len(f))] {
			set[p] = true
		}
		i += 1 + n
	}
	paths := make([]string, 0, len(set))
	for p := range set {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	v, _ := pinChangedPaths.LoadOrStore(key, paths)
	return v.([]string), nil
}
