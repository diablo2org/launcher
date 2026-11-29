package core

import "testing"

// Every kind Asset serves needs a size limit; a missing one is 0 and turns
// every image of that kind away.
func TestAssetLimits(t *testing.T) {
	for _, kind := range []string{"logo", "icon", "background"} {
		if assetLimits[kind] <= 0 {
			t.Errorf("no size limit for %s", kind)
		}
	}
}
