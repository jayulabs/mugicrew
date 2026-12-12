//go:build linux

package reap

import (
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

// TestDieWithParentHelper is the re-exec'd parent: it starts a long-lived child
// with the helper, prints its pid, then waits to be killed.
func TestDieWithParentHelper(t *testing.T) {
	if os.Getenv("REAP_DIE_PARENT") == "" {
		t.Skip("re-exec target only")
	}
	cmd := exec.Command("sleep", "300")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} // an existing field survives
	DieWithParent(cmd)
	if !cmd.SysProcAttr.Setpgid || cmd.SysProcAttr.Pdeathsig != syscall.SIGKILL {
		os.Stdout.WriteString("bad attr\n")
		os.Exit(3)
	}
	if err := cmd.Start(); err != nil {
		os.Stdout.WriteString("start: " + err.Error() + "\n")
		os.Exit(3)
	}
	os.Stdout.WriteString(strconv.Itoa(cmd.Process.Pid) + "\n")
	time.Sleep(time.Hour)
}

func TestDieWithParentKillsTheChildWhenTheParentIsKilled(t *testing.T) {
	parent := exec.Command(os.Args[0], "-test.run=^TestDieWithParentHelper$")
	parent.Env = append(os.Environ(), "REAP_DIE_PARENT=1")
	out, err := parent.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { parent.Process.Kill(); parent.Wait() }()
	buf := make([]byte, 64)
	n, _ := out.Read(buf)
	pid, err := strconv.Atoi(string(buf[:n-1]))
	if err != nil {
		t.Fatalf("parent said %q", buf[:n])
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	if syscall.Kill(pid, 0) != nil {
		t.Fatalf("child %d not alive before the kill", pid)
	}
	parent.Process.Kill()
	parent.Wait()
	for i := 0; i < 50; i++ {
		// a killed child is a zombie until init reaps it; /proc state Z counts as gone
		b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
		if err != nil || zombie(string(b)) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("child %d outlived its killed parent", pid)
}

func zombie(stat string) bool {
	for i := len(stat) - 1; i >= 0; i-- {
		if stat[i] == ')' {
			return len(stat) > i+2 && stat[i+2] == 'Z'
		}
	}
	return false
}
