package core

import (
	"context"
	"testing"

	"github.com/diablo2org/launcher/internal/launch"
)

func TestNeedsRedist(t *testing.T) {
	missing := true
	old := redistMissing
	redistMissing = func() bool { return missing }
	t.Cleanup(func() { redistMissing = old })

	h := newHarness(t)
	ctx := context.Background()
	h.m.Servers(ctx)
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}

	play := func(startErr error) {
		t.Helper()
		h.startErr = startErr
		if err := h.m.Play(ctx, "slash"); (err != nil) != (startErr != nil) {
			t.Fatalf("play: %v", err)
		}
	}

	if h.m.NeedsRedist("slash") {
		t.Error("offered before the game was started")
	}
	play(&launch.StartupError{Code: 0xC0000135})
	if !h.m.NeedsRedist("slash") {
		t.Error("not offered after a missing DLL")
	}
	if h.m.NeedsRedist("other") {
		t.Error("offered for another server")
	}
	missing = false
	if h.m.NeedsRedist("slash") {
		t.Error("offered though it's installed")
	}
	missing = true

	// A crash isn't a missing DLL, Wine brings its own runtime, and a start
	// that works clears it.
	for _, err := range []error{&launch.StartupError{Code: 0xC0000005}, &launch.StartupError{Code: 0xC0000135, Wine: true}, nil} {
		play(&launch.StartupError{Code: 0xC0000135})
		play(err)
		if h.m.NeedsRedist("slash") {
			t.Errorf("still offered after %v", err)
		}
	}
}
