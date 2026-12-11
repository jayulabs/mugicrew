package tui

import (
	"strings"
	"testing"
	"time"

	"jayulabs.org/mugicrew/bd"
	"jayulabs.org/mugicrew/git/gittest"
	"jayulabs.org/mugicrew/launchlock"
	"jayulabs.org/mugicrew/session"
)

func TestLaunchUnderLockReattachesWhatTheHolderStarted(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(5 * time.Second)()
	old := readSessions
	defer func() { readSessions = old }()
	readSessions = func() (map[string]session.Info, error) { return nil, nil }
	b := bd.Bead{ID: "b1"}
	held, release := make(chan struct{}), make(chan struct{})
	go launchlock.With("b1", func() error { close(held); <-release; return nil })
	<-held
	out := make(chan launchDoneMsg, 1)
	ran := false
	go func() { out <- underLaunchLock(b, false, func() launchDoneMsg { ran = true; return launchDoneMsg{b: b} }) }()
	time.Sleep(100 * time.Millisecond)
	readSessions = func() (map[string]session.Info, error) {
		return map[string]session.Info{"b1": {State: session.Alive}}, nil
	}
	close(release)
	msg := <-out
	if ran || msg.err != nil || msg.refused {
		t.Fatalf("ran=%v msg=%+v: want the holder's session reattached", ran, msg)
	}
}

func TestLaunchPastTheWaitIsRefusedNamingTheLockFile(t *testing.T) {
	gittest.InScratchRepo(t)
	defer launchlock.SetWait(150 * time.Millisecond)()
	b := bd.Bead{ID: "b1"}
	held, release := make(chan struct{}), make(chan struct{})
	go launchlock.With("b1", func() error { close(held); <-release; return nil })
	<-held
	defer close(release)
	msg := underLaunchLock(b, false, func() launchDoneMsg { t.Fatal("ran"); return launchDoneMsg{} })
	if !msg.refused || msg.err == nil || !strings.Contains(msg.err.Error(), "launch-b1.lock") {
		t.Fatalf("msg = %+v", msg)
	}
}
