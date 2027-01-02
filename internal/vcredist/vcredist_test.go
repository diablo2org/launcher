package vcredist

import (
	"errors"
	"testing"
)

func TestExitError(t *testing.T) {
	for _, code := range []uint32{0, 1638, 1641, 3010} {
		if err := exitError(code); err != nil {
			t.Errorf("code %d: %v", code, err)
		}
	}
	for _, code := range []uint32{1223, 1602} {
		if err := exitError(code); !errors.Is(err, ErrCancelled) {
			t.Errorf("code %d: %v", code, err)
		}
	}
	for _, code := range []uint32{1603, 1618} {
		if err := exitError(code); err == nil || errors.Is(err, ErrCancelled) {
			t.Errorf("code %d: %v", code, err)
		}
	}
}
