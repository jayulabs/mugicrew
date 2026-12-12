package reap

import "os/exec"

// DieWithParent makes cmd's process die with SIGKILL when the test binary that
// starts it dies, so a -timeout kill or Ctrl-C (where t.Cleanup never runs)
// leaves no direct child behind. Call it before cmd.Start. It keeps any
// SysProcAttr fields already set. On non-Linux it does nothing.
func DieWithParent(cmd *exec.Cmd) {
	dieWithParent(cmd)
}
