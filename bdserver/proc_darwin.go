package bdserver

import "golang.org/x/sys/unix"

// RewriteSupported is false on darwin: lsof can't derive the lock owner as
// unambiguously as /proc/locks, so a darwin verdict is detection only (Spec D6).
const RewriteSupported = false

func lockOwners(lock string) ([]int, error) { return lsofLockOwners(lock) }
func listeners(pid int) ([]Listener, error) { return lsofListeners(pid) }
func procCwd(pid int) (string, error)       { return lsofCwd(pid) }

func procArgv(pid int) []string {
	raw, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil {
		return nil
	}
	return parseProcArgs(raw)
}

func pidAlive(pid int) bool {
	err := unix.Kill(pid, 0)
	return err == nil || err == unix.EPERM
}
