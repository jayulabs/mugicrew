// Package browser launches a URL in the user's browser. The TUI's w key and
// mugicrew report file share it; the URL is an argument, never shell-parsed.
package browser

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
)

// ErrNone is Open's error when no launch candidate exists on this machine.
var ErrNone = errors.New("no browser candidate")

// Cmds are the launch candidates for url, tried in order: each $BROWSER entry run
// through sh (url as $1, never parsed by the shell), else xdg-open on a linux with a
// display, else open on darwin.
func Cmds(url string) []*exec.Cmd {
	var out []*exec.Cmd
	if env := os.Getenv("BROWSER"); env != "" {
		for _, e := range strings.Split(env, ":") {
			if e = strings.TrimSpace(e); e == "" {
				continue
			}
			if strings.Contains(e, "%s") {
				e = strings.ReplaceAll(e, "%s", `"$1"`)
			} else {
				e += ` "$1"`
			}
			out = append(out, exec.Command("sh", "-c", e, "sh", url))
		}
		return out
	}
	switch runtime.GOOS {
	case "linux":
		if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" { // as xdg-open's own has_display: no tab on a far screen over SSH
			out = append(out, exec.Command("xdg-open", url))
		}
	case "darwin":
		out = append(out, exec.Command("open", url))
	}
	return out
}

// RunDetached runs c to completion without touching the terminal: stdio is /dev/null and
// it leads its own session. Run, not Start, so no zombie is left and the exit status is kept.
func RunDetached(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return c.Run()
}

// Open runs the candidates for url until one succeeds. It returns ErrNone when there
// were none, else the last failure.
func Open(url string) error {
	err := ErrNone
	for _, c := range Cmds(url) {
		if err = RunDetached(c); err == nil {
			return nil
		}
	}
	return err
}
