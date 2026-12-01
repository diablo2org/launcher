package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/diablo2org/launcher/internal/compat"
)

// recommend lists the server again with a recommendation.
func (h *harness) recommend(t *testing.T, r map[string]interface{}) {
	t.Helper()

	h.profile["recommended"] = r
	h.list(t)
	infos, err := h.m.Servers(context.Background())
	if err != nil || len(infos) != 1 || infos[0].Error != "" {
		t.Fatalf("Servers = %+v, %v", infos, err)
	}
}

func everything() map[string]interface{} {
	return map[string]interface{}{
		"components": map[string]string{"maphack": "2", "d2gl": "1.3.3"},
		"settings":   map[string]interface{}{"windowed": true, "reveal": true, "cursor": true},
		"instances":  2,
	}
}

func (h *harness) apply(t *testing.T) Recommended {
	t.Helper()

	r, err := h.m.ApplyRecommended(context.Background(), "slash")
	if err != nil {
		t.Fatal(err)
	}
	if !r.InUse {
		t.Errorf("not in use after applying: %+v", r)
	}
	return r
}

func (h *harness) due() map[string]interface{} {
	h.m.mu.Lock()
	defer h.m.mu.Unlock()
	return h.m.state.Server("slash").Due
}

func (h *harness) update(t *testing.T) {
	t.Helper()

	if err := h.m.Update(context.Background(), "slash", false, nil); err != nil {
		t.Fatal(err)
	}
}

func TestRecommendedNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()

	if _, err := h.m.Recommended(ctx, "slash"); err == nil {
		t.Error("a server that recommends nothing reported a recommendation")
	}
	if _, err := h.m.ApplyRecommended(ctx, "slash"); err == nil {
		t.Error("a server that recommends nothing was set up")
	}
}

// On a server that isn't installed, choices are made at once and file
// settings are written by the first update, across a restart.
func TestApplyRecommendedFresh(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, everything())
	h.m.SetD2GLResolutions("slash", "1920x1080", "800x600")
	h.m.SetInstances(ctx, "slash", 1, true)

	if r, err := h.m.Recommended(ctx, "slash"); err != nil || r.InUse {
		t.Fatalf("before: %+v, %v", r, err)
	}

	r := h.apply(t)
	if want := []string{"Reveal map", "Unlock cursor"}; !reflect.DeepEqual(r.Due, want) {
		t.Errorf("due = %v, want %v", r.Due, want)
	}
	if h.exists("d2gl.ini") {
		t.Error("d2gl.ini created before d2gl was installed")
	}

	c, _ := h.m.Choices(ctx, "slash")
	if c.Components["maphack"] != "2" || c.Components["d2gl"] != "1.3.3" || c.Instances != 2 {
		t.Errorf("choices = %+v", c)
	}
	if !c.SplitD2GL || c.D2GLMainResolution != "1920x1080" || c.D2GLLoaderResolution != "800x600" || c.Channel != "live" {
		t.Errorf("choices it doesn't name changed: %+v", c)
	}
	if !contains(h.m.state.Server("slash").Flags, "-w") {
		t.Error("Windowed not set")
	}

	// What is due is on disk, so it survives a restart.
	st, err := h.store.Load()
	if err != nil {
		t.Fatal(err)
	}
	h.m.mu.Lock()
	h.m.state = st
	h.m.mu.Unlock()

	h.update(t)
	if got := h.read(t, "BH_settings.cfg"); !strings.HasPrefix(got, "Reveal Map: True") {
		t.Errorf("BH_settings.cfg = %q", got)
	}
	if got := h.read(t, "d2gl.ini"); !strings.Contains(got, "unlock_cursor=true") {
		t.Errorf("d2gl.ini = %q", got)
	}
	if len(h.due()) != 0 {
		t.Errorf("still due after the update: %v", h.due())
	}
	if r, _ := h.m.Recommended(ctx, "slash"); !r.InUse || len(r.Due) != 0 {
		t.Errorf("after the update: %+v", r)
	}

	// It's done once: a later change stays through later updates.
	h.write(t, "BH_settings.cfg", "Reveal Map: False\r\n")
	h.update(t)
	if got := h.read(t, "BH_settings.cfg"); got != "Reveal Map: False\r\n" {
		t.Errorf("a later update set it again: %q", got)
	}
}

func TestApplyRecommendedInstalled(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, map[string]interface{}{
		"components": map[string]string{"maphack": "1", "d2gl": ""},
		"settings":   map[string]interface{}{"reveal": true, "windowed": false},
	})
	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	h.m.SetSetting(ctx, "slash", "windowed", true)
	h.update(t)

	// Everything is installed, so the setting is written at once; d2gl goes
	// off on the next update.
	if r := h.apply(t); len(r.Due) != 0 {
		t.Errorf("due = %v", r.Due)
	}
	if got := h.read(t, "BH_settings.cfg"); !strings.HasPrefix(got, "Reveal Map: True") {
		t.Errorf("BH_settings.cfg = %q", got)
	}
	if contains(h.m.state.Server("slash").Flags, "-w") {
		t.Error("Windowed still on")
	}
	// Already at the default, so it isn't pinned to that version.
	if _, set := h.m.state.Server("slash").Components["maphack"]; set {
		t.Error("a component that already matched was touched")
	}
	h.update(t)
	if got := h.read(t, "glide3x.dll"); got != "base glide" {
		t.Errorf("glide3x.dll = %q", got)
	}

	// A second run changes nothing.
	before, _ := os.ReadFile(filepath.Join(h.store.Dir(), "state.json"))
	if r, _ := h.m.Recommended(ctx, "slash"); !r.InUse {
		t.Errorf("already applied shows as not in use: %+v", r)
	}
	h.apply(t)
	after, _ := os.ReadFile(filepath.Join(h.store.Dir(), "state.json"))
	if string(before) != string(after) {
		t.Errorf("a second run changed the state:\n%s\n%s", before, after)
	}
}

func TestApplyRecommendedTwiceBeforeUpdate(t *testing.T) {
	h := newHarness(t)
	h.recommend(t, everything())

	first := h.apply(t)
	second := h.apply(t)
	if !reflect.DeepEqual(first, second) || len(h.due()) != 2 {
		t.Errorf("first %+v, second %+v, due %v", first, second, h.due())
	}
}

func TestApplyRecommendedCustom(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, everything())
	h.update(t)
	h.m.SetComponent(ctx, "slash", "maphack", CustomVersion)

	r := h.apply(t)
	if want := []string{"Maphack (your own files)"}; !reflect.DeepEqual(r.LeftAlone, want) {
		t.Errorf("left alone = %v, want %v", r.LeftAlone, want)
	}
	c, _ := h.m.Choices(ctx, "slash")
	if c.Components["maphack"] != CustomVersion || c.Components["d2gl"] != "1.3.3" {
		t.Errorf("choices = %+v", c.Components)
	}
}

// A component that can't be on beside a recommended one goes off, by name;
// a custom one stays.
func TestApplyRecommendedConflict(t *testing.T) {
	for _, custom := range []bool{false, true} {
		h := newHarness(t)
		ctx := context.Background()
		h.profile["components"].([]interface{})[1].(map[string]interface{})["conflicts"] = []string{"maphack"}
		h.recommend(t, map[string]interface{}{"components": map[string]string{"d2gl": "1.3.3"}})
		if custom {
			h.m.SetComponent(ctx, "slash", "maphack", CustomVersion)
		}

		r := h.apply(t)
		c, _ := h.m.Choices(ctx, "slash")
		if custom {
			if len(r.TurnedOff) != 0 || c.Components["maphack"] != CustomVersion {
				t.Errorf("custom: %+v, %+v", r, c.Components)
			}
			continue
		}
		if !reflect.DeepEqual(r.TurnedOff, []string{"Maphack"}) || c.Components["maphack"] != "" {
			t.Errorf("%+v, %+v", r, c.Components)
		}
	}
}

// A setting of a component the player has off, and the server doesn't turn
// on, is left alone.
func TestApplyRecommendedComponentOff(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, map[string]interface{}{"settings": map[string]interface{}{"reveal": true}})
	h.m.SetComponent(ctx, "slash", "maphack", "")

	r := h.apply(t)
	if want := []string{"Reveal map (Maphack is off)"}; !reflect.DeepEqual(r.LeftAlone, want) || len(h.due()) != 0 {
		t.Errorf("left alone = %v, due %v", r.LeftAlone, h.due())
	}
}

// A version switch can bring a new copy of the file, so a setting written
// before it is written again after.
func TestApplyRecommendedVersionSwitch(t *testing.T) {
	h := newHarness(t)
	s := h.site
	s.manifest("/mh1.json", s.file("mh1", "BH.dll", "bh one"), s.file("mh1", "BH_settings.cfg", "Reveal Map: False\r\n"))
	s.manifest("/mh2.json", s.file("mh2", "BH2.dll", "bh two"), s.file("mh2", "BH_settings.cfg", "Reveal Map: False\r\nNew: True\r\n"))
	h.recommend(t, map[string]interface{}{
		"components": map[string]string{"maphack": "2"},
		"settings":   map[string]interface{}{"reveal": true},
	})
	h.update(t)

	h.apply(t)
	if got := h.read(t, "BH_settings.cfg"); got != "Reveal Map: True\r\n" {
		t.Errorf("not written at once: %q", got)
	}
	h.update(t)
	if got := h.read(t, "BH_settings.cfg"); got != "Reveal Map: True\r\nNew: True\r\n" {
		t.Errorf("after the switch: %q", got)
	}
}

func TestRecommendedHandChangeWins(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, everything())
	h.update(t)

	h.apply(t)
	if err := h.m.SetSetting(ctx, "slash", "reveal", false); err != nil {
		t.Fatal(err)
	}
	if _, due := h.due()["reveal"]; due {
		t.Error("still due after the player changed it")
	}
	h.update(t)
	if got := h.read(t, "BH_settings.cfg"); !strings.HasPrefix(got, "Reveal Map: False") {
		t.Errorf("the player's choice was overwritten: %q", got)
	}
	if got := h.read(t, "d2gl.ini"); !strings.Contains(got, "unlock_cursor=true") {
		t.Errorf("the other due setting wasn't applied: %q", got)
	}
}

// Turning a component off drops what is due for it, even if it's turned on
// again before the update.
func TestRecommendedDueDroppedWithComponent(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, everything())

	h.apply(t)
	h.m.SetComponent(ctx, "slash", "d2gl", "")
	h.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	h.update(t)
	if got := h.read(t, "d2gl.ini"); strings.Contains(got, "unlock_cursor=true") {
		t.Errorf("d2gl.ini = %q", got)
	}
	if got := h.read(t, "BH_settings.cfg"); !strings.HasPrefix(got, "Reveal Map: True") {
		t.Errorf("BH_settings.cfg = %q", got)
	}
}

// A failed update keeps what is due, and a file the game writes itself on
// its first start is set before the next one.
func TestRecommendedDueUntilFileExists(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.site.manifest("/live.json", h.site.file("live", "Game.exe", "game 1.13c"))
	h.recommend(t, map[string]interface{}{"settings": map[string]interface{}{"reveal": true}})

	h.apply(t)
	h.site.mu.Lock()
	delete(h.site.files, "/files/live/Game.exe")
	h.site.mu.Unlock()
	if err := h.m.Update(ctx, "slash", false, nil); err == nil {
		t.Fatal("the update should fail")
	}
	if len(h.due()) != 1 {
		t.Errorf("due after a failed update: %v", h.due())
	}

	h.site.file("live", "Game.exe", "game 1.13c")
	h.update(t)
	if len(h.due()) != 1 {
		t.Errorf("due with the file still missing: %v", h.due())
	}

	h.write(t, "BH_settings.cfg", "Reveal Map: False\r\n")
	if err := h.m.Play(ctx, "slash"); err != nil {
		t.Fatal(err)
	}
	if got := h.read(t, "BH_settings.cfg"); got != "Reveal Map: True\r\n" || len(h.due()) != 0 {
		t.Errorf("BH_settings.cfg = %q, due %v", got, h.due())
	}
}

// Anything that can't be read stops it before it changes anything.
func TestApplyRecommendedChecksFirst(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	h.recommend(t, everything())
	if err := os.MkdirAll(filepath.Join(h.base, "slash", "BH_settings.cfg"), 0o755); err != nil {
		t.Fatal(err)
	}

	if _, err := h.m.ApplyRecommended(ctx, "slash"); err == nil {
		t.Fatal("expected an error")
	}
	c, _ := h.m.Choices(ctx, "slash")
	if c.Components["maphack"] != "1" || c.Components["d2gl"] != "" || c.Instances != 1 {
		t.Errorf("half applied: %+v", c)
	}
}

func TestApplyRecommendedWhileUpdating(t *testing.T) {
	h := newHarness(t)
	h.recommend(t, everything())
	h.m.busy["slash"] = true

	if _, err := h.m.ApplyRecommended(context.Background(), "slash"); err == nil {
		t.Error("applied during an update")
	}
}

// DEP is skipped without a word where there is nothing to turn off.
func TestApplyRecommendedDEPUnsupported(t *testing.T) {
	if compat.Supported {
		t.Skip("would change this account's registry")
	}
	h := newHarness(t)
	h.recommend(t, map[string]interface{}{"dep": true, "settings": map[string]interface{}{"windowed": true}})

	h.apply(t)
	if !contains(h.m.state.Server("slash").Flags, "-w") {
		t.Error("the rest wasn't applied")
	}
}
