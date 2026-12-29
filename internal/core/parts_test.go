package core

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// partsHarness lists a server with a required component and four optional
// ones: art (big, on by default) and d2gl conflict, sound is on by default,
// and maphack is off by default.
func partsHarness(t *testing.T) *harness {
	t.Helper()

	h := newHarness(t)
	s := h.site
	comp := func(id, name, def string, extra map[string]interface{}, size int) map[string]interface{} {
		c := map[string]interface{}{"id": id, "name": name, "versions": []interface{}{
			map[string]interface{}{"id": "2", "manifest": s.manifest("/"+id+"2.json", s.file(id+"2", id+".dat", strings.Repeat("x", size)))},
			map[string]interface{}{"id": "1", "manifest": s.manifest("/"+id+"1.json", s.file(id+"1", id+".dat", strings.Repeat("x", size+1)))},
		}}
		if def != "" {
			c["default"] = def
		}
		for k, v := range extra {
			c[k] = v
		}
		return c
	}
	h.profile["channels"].([]interface{})[0].(map[string]interface{})["manifest"] = s.manifest("/live.json",
		s.file("live", "Game.exe", strings.Repeat("g", 100)),
		s.file("live", "glide3x.dll", strings.Repeat("g", 10)))
	h.profile["components"] = []interface{}{
		comp("core", "Core", "2", map[string]interface{}{"required": true}, 1000),
		comp("art", "HD art", "2", map[string]interface{}{"conflicts": []string{"d2gl"}}, 5000),
		comp("sound", "HD sound", "2", nil, 300),
		comp("maphack", "Maphack", "", nil, 20),
		map[string]interface{}{"id": "d2gl", "name": "D2GL", "kind": "d2gl", "versions": []interface{}{
			map[string]interface{}{"id": "1.3.3", "manifest": s.manifest("/gl.json", s.file("gl", "glide3x.dll", strings.Repeat("d", 40)))}}},
	}
	h.profile["settings"] = []interface{}{}
	h.list(t)

	return h
}

// ticked lists the optional parts that are on.
func ticked(p Parts) string {
	var on []string
	for _, part := range p.Optional {
		if part.On {
			on = append(on, part.ID)
		}
	}
	return strings.Join(on, " ")
}

func chosen(t *testing.T, h *harness) map[string]string {
	t.Helper()
	c, err := h.m.Choices(context.Background(), "slash")
	if err != nil {
		t.Fatal(err)
	}
	return c.Components
}

func TestParts(t *testing.T) {
	h := partsHarness(t)
	ctx := context.Background()

	parts := func(picks ...Pick) Parts {
		t.Helper()
		p, err := h.m.Parts(ctx, "slash", PartsRequest{Picks: picks})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	p := parts()
	if p.Installed || p.Unknown || ticked(p) != "art sound" || p.Bytes != 100+10+1000+5000+300 {
		t.Errorf("at first: %+v", p)
	}
	if st := h.m.Status(ctx, "slash"); st.UpdateBytes != p.Bytes {
		t.Errorf("total %d, the launch page says %d", p.Bytes, st.UpdateBytes)
	}
	// The required part isn't a choice. Each other shows its size, on or off.
	want := []Part{
		{ID: "art", Name: "HD art", On: true, Version: "2", Bytes: 5000, Conflicts: []string{"D2GL"}},
		{ID: "sound", Name: "HD sound", On: true, Version: "2", Bytes: 300, Conflicts: []string{}},
		{ID: "maphack", Name: "Maphack", Version: "2", Bytes: 20, Conflicts: []string{}},
		{ID: "d2gl", Name: "D2GL", Kind: "d2gl", Version: "1.3.3", Bytes: 40, Conflicts: []string{"HD art"}},
	}
	if !reflect.DeepEqual(p.Optional, want) {
		t.Errorf("parts = %+v", p.Optional)
	}

	// Unticked, the total drops; ticking what it conflicts with turns it off
	// too, and a file both layers have counts once.
	if p := parts(Pick{"art", ""}); ticked(p) != "sound" || p.Bytes != 1410 {
		t.Errorf("without art: %+v", p)
	}
	if p := parts(Pick{"d2gl", "1.3.3"}); ticked(p) != "sound d2gl" || p.Bytes != 100+40+1000+300 {
		t.Errorf("with d2gl: %+v", p)
	}
	if p := parts(Pick{"d2gl", "1.3.3"}, Pick{"art", "2"}); ticked(p) != "art sound" {
		t.Errorf("art again: %+v", p)
	}
	if _, err := h.m.Parts(ctx, "slash", PartsRequest{Picks: []Pick{{"core", ""}}}); err == nil {
		t.Error("a required part was turned off")
	}
	// Looking saves nothing.
	if c := h.m.state.Server("slash").Components; len(c) != 0 {
		t.Errorf("saved %v", c)
	}

	// Installed, there is nothing left to download, except into a new folder.
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	if p := parts(); !p.Installed || p.Bytes != 0 {
		t.Errorf("installed: %+v", p)
	}
	p, err := h.m.Parts(ctx, "slash", PartsRequest{NewFolder: true})
	if err != nil || !p.Installed || p.Bytes != 6410 {
		t.Errorf("new folder: %+v, %v", p, err)
	}
}

// A new player has no Diablo II folder yet; the sizes are known all the same.
func TestPartsBeforeDiablo(t *testing.T) {
	h := partsHarness(t)
	h.m.state.BasePath = ""

	p, err := h.m.Parts(context.Background(), "slash", PartsRequest{NewFolder: true})
	if err != nil || p.Installed || p.Unknown || p.Bytes != 6410 || ticked(p) != "art sound" {
		t.Errorf("Parts = %+v, %v", p, err)
	}
	if err := h.m.SetParts(context.Background(), "slash", []Pick{{"art", ""}}); err != nil {
		t.Error(err)
	}
}

// What an interrupted install already has isn't counted again.
func TestPartsAfterInterruptedInstall(t *testing.T) {
	h := partsHarness(t)
	dir := filepath.Join(h.base, "slash")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "art.dat"), []byte(strings.Repeat("x", 5000)), 0o644)

	p, err := h.m.Parts(context.Background(), "slash", PartsRequest{})
	if err != nil || p.Installed || p.Bytes != 1410 || p.Optional[0].Bytes != 0 {
		t.Errorf("Parts = %+v, %v", p, err)
	}
}

func TestPartsOffline(t *testing.T) {
	h := partsHarness(t)
	ctx := context.Background()
	get := func(req PartsRequest) Parts {
		t.Helper()
		p, err := h.m.Parts(ctx, "slash", req)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Never seen: the parts can still be picked, without sizes.
	h.site.down = true
	if p := get(PartsRequest{Refresh: true}); !p.Unknown || p.Bytes != 0 || len(p.Optional) != 4 || !p.Optional[0].Unknown {
		t.Errorf("offline: %+v", p)
	}

	// Back online, a refresh finds them.
	h.site.down = false
	if p := get(PartsRequest{}); !p.Unknown {
		t.Errorf("without a refresh: %+v", p)
	}
	if p := get(PartsRequest{Refresh: true}); p.Unknown || p.Bytes != 6410 {
		t.Errorf("online again: %+v", p)
	}

	// A tick needs no network, and offline again the cached manifests do.
	h.site.down = true
	if p := get(PartsRequest{Picks: []Pick{{"art", ""}}}); p.Unknown || p.Bytes != 1410 {
		t.Errorf("tick offline: %+v", p)
	}
	if p := get(PartsRequest{Refresh: true}); p.Unknown || p.Bytes != 6410 {
		t.Errorf("cached: %+v", p)
	}

	// Only a part that is on makes the total unknown.
	h = partsHarness(t)
	delete(h.site.files, "/art2.json")
	if p := get(PartsRequest{Refresh: true}); !p.Unknown || p.Bytes != 1410 || !p.Optional[0].Unknown {
		t.Errorf("one missing: %+v", p)
	}
	if p := get(PartsRequest{Picks: []Pick{{"art", ""}}}); p.Unknown || p.Bytes != 1410 {
		t.Errorf("one missing, off: %+v", p)
	}
}

func TestSetParts(t *testing.T) {
	h := partsHarness(t)
	ctx := context.Background()
	set := func(picks ...Pick) {
		t.Helper()
		if err := h.m.SetParts(ctx, "slash", picks); err != nil {
			t.Fatal(err)
		}
	}

	// Nothing changed in the end: nothing is saved, so every part goes on
	// following the server's default.
	set()
	set(Pick{"art", ""}, Pick{"art", "2"})
	set(Pick{"d2gl", "1.3.3"}, Pick{"art", "2"})
	if c := h.m.state.Server("slash").Components; len(c) != 0 {
		t.Errorf("saved %v", c)
	}

	set(Pick{"art", ""})
	if c := h.m.state.Server("slash").Components; !reflect.DeepEqual(c, map[string]string{"art": ""}) {
		t.Errorf("saved %v", c)
	}
	if err := h.m.Update(ctx, "slash", false, nil); err != nil {
		t.Fatal(err)
	}
	if h.exists("art.dat") || !h.exists("sound.dat") || !h.exists("core.dat") {
		t.Error("the install doesn't follow the picks")
	}
	if st := h.m.Status(ctx, "slash"); !st.UpToDate {
		t.Errorf("a later check wants it back: %+v", st)
	}

	// The same end as making the change in settings.
	set(Pick{"art", "1"}, Pick{"d2gl", "1.3.3"})
	got := chosen(t, h)
	h2 := partsHarness(t)
	h2.m.SetComponent(ctx, "slash", "art", "1")
	h2.m.SetComponent(ctx, "slash", "d2gl", "1.3.3")
	if want := chosen(t, h2); !reflect.DeepEqual(got, want) {
		t.Errorf("chosen %v, settings give %v", got, want)
	}

	if err := h.m.SetParts(ctx, "slash", []Pick{{"sound", ""}, {"sound", "9"}}); err == nil {
		t.Error("an unknown version was saved")
	}
	if chosen(t, h)["sound"] != "2" {
		t.Error("a refused list was saved in part")
	}
}

// The parts start from the player's own choices, a custom one included.
func TestPartsSavedChoices(t *testing.T) {
	h := partsHarness(t)
	ctx := context.Background()
	h.m.SetComponent(ctx, "slash", "sound", CustomVersion)
	h.m.SetComponent(ctx, "slash", "maphack", "1")

	p, _ := h.m.Parts(ctx, "slash", PartsRequest{})
	if ticked(p) != "art sound maphack" || p.Optional[1].Version != CustomVersion || p.Optional[1].Bytes != 0 || p.Bytes != 6110+21 {
		t.Errorf("Parts = %+v", p)
	}
	// Unticked, a part still offers the version it had.
	p, _ = h.m.Parts(ctx, "slash", PartsRequest{Picks: []Pick{{"maphack", ""}, {"sound", ""}}})
	if ticked(p) != "art" || p.Optional[1].Version != CustomVersion || p.Optional[2].Version != "1" {
		t.Errorf("unticked: %+v", p)
	}
}

// Under Wine a d2gl component is on where the player hasn't chosen, and keeps
// what it conflicts with off. Every way of ticking must save as shown.
func TestPartsUnderWine(t *testing.T) {
	ctx := context.Background()
	h := partsHarness(t)
	h.m.preferD2GL = true
	if p, _ := h.m.Parts(ctx, "slash", PartsRequest{}); ticked(p) != "sound d2gl" {
		t.Fatalf("Parts = %+v", p)
	}

	for _, picks := range [][]Pick{
		{{"d2gl", ""}}, // the art's default comes back on, as in settings
		{{"d2gl", ""}, {"art", ""}},
		{{"art", "2"}},
		{{"art", "2"}, {"art", ""}},
		{{"art", "2"}, {"d2gl", "1.3.3"}},
		{{"d2gl", ""}, {"d2gl", "1.3.3"}, {"sound", ""}},
	} {
		h := partsHarness(t)
		h.m.preferD2GL = true
		shown, err := h.m.Parts(ctx, "slash", PartsRequest{Picks: picks})
		if err != nil {
			t.Fatal(err)
		}
		if err := h.m.SetParts(ctx, "slash", picks); err != nil {
			t.Fatal(err)
		}
		saved, _ := h.m.Parts(ctx, "slash", PartsRequest{})
		if ticked(saved) != ticked(shown) {
			t.Errorf("%v: shown %q, saved %q", picks, ticked(shown), ticked(saved))
		}
	}
}
