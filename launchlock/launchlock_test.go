package launchlock

import (
	"errors"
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
