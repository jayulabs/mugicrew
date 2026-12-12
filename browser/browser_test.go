package browser

import (
	"runtime"
	"slices"
	"testing"
)

func TestCmdsBROWSERSubstitutesURLAsPositionalArg(t *testing.T) {
	t.Setenv("BROWSER", "firefox %s:lynx")
	cs := Cmds("https://x/?a=1&b=2")
	if len(cs) != 2 {
		t.Fatalf("got %d candidates, want 2", len(cs))
	}
	want := []string{"sh", "-c", `firefox "$1"`, "sh", "https://x/?a=1&b=2"}
	if !slices.Equal(cs[0].Args, want) {
		t.Errorf("argv %q, want %q", cs[0].Args, want)
	}
	if got := cs[1].Args[2]; got != `lynx "$1"` {
		t.Errorf("no-%%s entry became %q", got)
	}
}

func TestCmdsSkipsBlankBROWSEREntries(t *testing.T) {
	t.Setenv("BROWSER", " : ")
	if cs := Cmds("u"); len(cs) != 0 {
		t.Errorf("got %d candidates, want 0", len(cs))
	}
}

func TestCmdsLinuxWithoutDisplayHasNoCandidate(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	t.Setenv("BROWSER", "")
	t.Setenv("DISPLAY", "")
	t.Setenv("WAYLAND_DISPLAY", "")
	if cs := Cmds("u"); len(cs) != 0 {
		t.Errorf("got %d candidates, want 0", len(cs))
	}
	if err := Open("u"); err != ErrNone {
		t.Errorf("Open = %v, want ErrNone", err)
	}
	t.Setenv("DISPLAY", ":0")
	if cs := Cmds("u"); len(cs) != 1 || cs[0].Args[0] != "xdg-open" {
		t.Errorf("with a display want xdg-open, got %v", cs)
	}
}
