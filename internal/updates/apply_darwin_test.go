package updates

import (
	"os"
	"path/filepath"
	"testing"
)

// TestSwapInRelease runs the macOS swap on real, signed release files:
//
//	LAUNCHER_TEST_APP=<a copy of an installed release .app, which it replaces>
//	LAUNCHER_TEST_DMG=<a newer release's .dmg> go test ./internal/updates -run SwapIn
//
// Skipped without them: CI builds aren't signed until they're released.
func TestSwapInRelease(t *testing.T) {
	app, dmg := os.Getenv("LAUNCHER_TEST_APP"), os.Getenv("LAUNCHER_TEST_DMG")
	if app == "" || dmg == "" {
		t.Skip("LAUNCHER_TEST_APP and LAUNCHER_TEST_DMG not set")
	}
	team := teamID(app)
	if team == "" {
		t.Fatalf("%s isn't signed by a team", app)
	}
	target, old, err := swapIn(app, dmg)
	if err != nil {
		t.Fatal(err)
	}
	if teamID(target) != team {
		t.Errorf("new app at %s isn't signed by %s", target, team)
	}
	if _, err := os.Stat(filepath.Join(target, "Contents", "MacOS", "launcher")); err != nil {
		t.Errorf("new app has no launcher binary: %v", err)
	}
	if _, err := os.Stat(app); target != app && err == nil {
		t.Errorf("the old bundle is still at %s", app)
	}
	os.RemoveAll(old)
	t.Logf("swapped in %s (old bundle was moved to %s and removed)", target, old)
}
