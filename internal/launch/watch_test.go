package launch

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWatchStart(t *testing.T) {
	exited := func(code uint32) chan uint32 {
		c := make(chan uint32, 1)
		c <- code
		return c
	}

	var se *StartupError
	if err := WatchStart(exited(0xC0000135), false); !errors.As(err, &se) || !strings.Contains(err.Error(), "missing") {
		t.Errorf("missing DLL: %v", err)
	}
	if err := WatchStart(exited(0xC0000005), false); err == nil || !strings.Contains(err.Error(), "DEP") {
		t.Errorf("crash: %v", err)
	}
	if err := WatchStart(exited(53), true); err == nil || !strings.Contains(err.Error(), "Wine") {
		t.Errorf("wine: %v", err)
	}
	if err := WatchStart(exited(0xFFFFFFFF), true); err == nil || !strings.Contains(err.Error(), "stopped") {
		t.Errorf("signal: %v", err)
	}
	if err := WatchStart(exited(0), false); err != nil {
		t.Errorf("clean exit: %v", err)
	}

	old := StartWatch
	StartWatch = 10 * time.Millisecond
	defer func() { StartWatch = old }()
	if err := WatchStart(make(chan uint32), false); err != nil {
		t.Errorf("still running: %v", err)
	}
}
