package core

import "testing"

func TestJobHappyPath(t *testing.T) {
	j := &Job{State: StateWanted}
	for _, s := range []JobState{StateSearching, StateGrabbed, StateDownloading, StateDownloaded,
		StateVerifying, StateUnpacking, StateImporting, StateImported} {
		if err := j.Move(s); err != nil {
			t.Fatal(err)
		}
	}
}

func TestJobFailAndRetry(t *testing.T) {
	j := &Job{State: StateDownloading}
	if err := j.Move(StateFailed); err != nil {
		t.Fatal(err)
	}
	if err := j.Move(StateWanted); err != nil {
		t.Fatal(err)
	}
	if err := j.Move(StateImported); err == nil {
		t.Fatal("wanted → imported debería fallar")
	}
}

func TestImportedIsFinal(t *testing.T) {
	if CanTransition(StateImported, StateFailed) {
		t.Fatal("imported es final")
	}
}
