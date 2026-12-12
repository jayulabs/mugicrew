//go:build !linux

package reap

import "os/exec"

func dieWithParent(*exec.Cmd) {}
