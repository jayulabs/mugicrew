package launchlock

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/git/gittest"
)

func TestSecondLauncherWaitsThenRuns(t *testing.T) {
	gittest.InScratchRepo(t)
	defer SetWait(5 * time.Second)()
	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- With("b1", func() error { close(held); <-release; return nil }) }()
	<-held
	if !Held("b1") {
		t.Fatal("Held false while a launch holds the lock")
	}
	ran := make(chan error, 1)
	go func() { ran <- With("b1", func() error { return nil }) }()
	select {
	case <-ran:
		t.Fatal("second launcher ran while the first held the lock")
	case <-time.After(150 * time.Millisecond):
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := <-ran; err != nil {
		t.Fatal(err)
	}
	if Held("b1") {
		t.Fatal("Held true after release")
	}
}

func TestLauncherPastTheWaitRefusesNamingTheLockFile(t *testing.T) {
	gittest.InScratchRepo(t)
	defer SetWait(200 * time.Millisecond)()
	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() { done <- With("b1", func() error { close(held); <-release; return nil }) }()
	<-held
	ran := false
	err := With("b1", func() error { ran = true; return nil })
	close(release)
	<-done
	if !errors.Is(err, ErrBusy) || ran || !strings.Contains(err.Error(), "launch-b1.lock") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("err = %v, ran = %v", err, ran)
	}
}

func TestOtherBeadsDoNotBlock(t *testing.T) {
	gittest.InScratchRepo(t)
	defer SetWait(100 * time.Millisecond)()
	err := With("a", func() error { return With("b", func() error { return nil }) })
	if err != nil {
		t.Fatal(err)
	}
	if Held("a") || Held("b") {
		t.Fatal("held after release")
	}
}

func TestSessionLockHeldAcrossAStubbedExecAndIndependentOfTheLaunchLock(t *testing.T) {
	gittest.InScratchRepo(t)
	defer SetWait(200 * time.Millisecond)()
	var release func()
	err := With("b1", func() error {
		var err error
		release, err = Hold("b1")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if Held("b1") {
		t.Fatal("launch lock held after With returned")
	}
	if !SessionHeld("b1") {
		t.Fatal("SessionHeld false while held")
	}
	// A second launch is not blocked by the session lock, and cannot Hold.
	if err := With("b1", func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := Hold("b1"); !errors.Is(err, ErrSessionHeld) {
		t.Fatalf("second Hold err = %v", err)
	}
	if SessionHeld("b2") {
		t.Fatal("other bead reads held")
	}
	release()
	if SessionHeld("b1") {
		t.Fatal("SessionHeld true after release")
	}
	r2, err := Hold("b1")
	if err != nil {
		t.Fatal(err)
	}
	r2()
}

// TestHolderDyingReleasesTheLock holds the lock in a child process and kills it: the
// kernel drops the flock, so the next launcher gets it without waiting.
func TestHolderDyingReleasesTheLock(t *testing.T) {
	if os.Getenv("LAUNCHLOCK_HOLD") != "" {
		if _, err := Lock("b1"); err != nil {
			os.Exit(3)
		}
		os.Stdout.WriteString("held\n")
		time.Sleep(time.Minute)
	}
	gittest.InScratchRepo(t)
	defer SetWait(200 * time.Millisecond)()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHolderDyingReleasesTheLock$")
	cmd.Dir, _ = os.Getwd() // the scratch repo, so both share one lock file
	cmd.Env = append(os.Environ(), "LAUNCHLOCK_HOLD=1")
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 5)
	if _, err := pipe.Read(buf); err != nil || string(buf) != "held\n" {
		t.Fatalf("child did not take the lock: %q %v", buf, err)
	}
	if err := With("b1", func() error { return nil }); !errors.Is(err, ErrBusy) {
		t.Fatalf("lock free while its holder lives: %v", err)
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if err := With("b1", func() error { return nil }); err != nil {
		t.Fatalf("lock still held after its holder died: %v", err)
	}
}

func TestProbeReadsHeldWithoutCreatingOrHolding(t *testing.T) {
	gittest.InScratchRepo(t)
	if held, err := Probe("b1"); err != nil || held {
		t.Fatalf("missing file: held=%v err=%v, want not held", held, err)
	}
	p, err := path("b1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); !os.IsNotExist(err) {
		t.Fatalf("Probe created the lock file: %v", err)
	}
	release, err := Lock("b1")
	if err != nil {
		t.Fatal(err)
	}
	if held, err := Probe("b1"); err != nil || !held {
		t.Fatalf("held lock: held=%v err=%v, want held", held, err)
	}
	release()
	if held, err := Probe("b1"); err != nil || held {
		t.Fatalf("unheld file: held=%v err=%v, want not held", held, err)
	}
	// Probe left the lock free: a launcher still takes it at once.
	defer SetWait(0)()
	r2, err := Lock("b1")
	if err != nil {
		t.Fatalf("Lock after Probe: %v", err)
	}
	r2()
}

func TestProbeReturnsOtherErrors(t *testing.T) {
	gittest.InScratchRepo(t)
	p, _ := path("b1")
	if err := os.MkdirAll(p, 0o755); err != nil { // a directory where the file should be: flock/open fails
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err == nil {
		f.Close()
	}
	if _, err := Probe("b1"); err == nil {
		t.Fatal("Probe on an unprobeable path returned no error")
	}
}
